package desktop

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agents"
	"carrel/internal/hc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// An agent's status is its own report (OSC 7501, through herdr-core), an
// observed question, or,
// in a local terminal, that its program rang the bell or sent a desktop
// notification (stateAttention): local terminals cannot answer the 7501
// query, so agents there do not report states. An agent that reports none
// is at work while it turns a spinner before its title (titleStatus).
const stateAttention = "attention"

// spinnerTitle: a title starts with a spinner's frame, a braille pattern,
// as CodeBuddy Code's does while a turn runs (waiting for approval too),
// where it shows ✳ between turns.
func spinnerTitle(title string) bool {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(title))
	return r >= 0x2801 && r <= 0x28ff
}

// CodeBuddy briefly animates the title for RUN_PREPARING -> RUN_SKIPPED
// after AGENT_ENDED. The observed sequence can span over three seconds.
const codeBuddySettle = 4 * time.Second

// Follow spinner starts and stops for programs without status reports.
// During CodeBuddy's post-turn cleanup, keep the first completion until
// a submission, the transcript or sustained activity confirms another turn.
func (a *App) titleStatus(id string, l *liveSession) {
	busy := spinnerTitle(l.title)
	changed := busy != l.titleBusy
	l.titleBusy = busy
	if l.reported || !l.Running {
		l.titleRestart = false
		return
	}
	if !changed && !l.titleRestart {
		return
	}
	recentDone := l.titled && l.Status.State == "done" && !l.lastSubmit.After(l.Status.Since) &&
		!l.DetectedAt.After(l.Status.Since) && time.Since(l.Status.Since) < codeBuddySettle
	if l.titleRestart {
		if recentDone {
			if !busy {
				l.titleRestart = false
				a.checkCodeBuddyFollowup(id, l)
			}
			return
		}
		l.titleRestart = false
		if l.Status.State == "done" {
			a.setStatus(id, l, agentStatus{State: "working"})
		}
		if busy {
			return
		}
	} else if busy && recentDone {
		agent := l.Detected.Name
		if agent == "" {
			if s := a.chatSource(id); s != nil {
				agent = s.Agent
			}
		}
		if agent == "CodeBuddy Code" {
			l.titleRestart = true
			return
		}
	}
	if busy {
		a.setStatus(id, l, agentStatus{State: "working"})
	} else {
		a.setStatus(id, l, agentStatus{State: "done"})
	}
	l.titled = true
}

// A short turn submitted outside Carrel has no local input timestamp. Check
// the bound transcript once when its spinner stops. Metadata such as a
// summary or a skipped command cannot establish a new user turn.
func (a *App) checkCodeBuddyFollowup(id string, l *liveSession) {
	if a.watching(id) {
		return
	}
	s := a.chatSource(id)
	if s == nil || s.Agent != "CodeBuddy Code" || s.SourcePath == "" {
		return
	}
	path, session, gen, detected := s.SourcePath, l.SessionID, l.gen, l.Detected
	finished, stopped := l.Status.Since, time.Now()
	go func() {
		entries, _, err := agents.ReadConversation("CodeBuddy Code", path, -(256 << 10))
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.Kind != "user" || entry.At <= finished.UnixMilli() || entry.At > stopped.UnixMilli() {
				continue
			}
			a.post(func() {
				if a.live[id] != l || !l.Running || l.Lost || l.reported || l.gen != gen || l.titleBusy ||
					l.Detected != detected || l.SessionID != session || l.Status.State != "done" || l.Status.Since != finished {
					return
				}
				if current := a.chatSource(id); current == nil || current.SourcePath != path {
					return
				}
				a.setStatus(id, l, agentStatus{State: "working"})
				a.setStatus(id, l, agentStatus{State: "done"})
			})
			return
		}
	}()
}

// restingStatus is what a terminal shows once the person has seen what it
// asked: at work again while its spinner turns, else nothing.
func (l *liveSession) restingStatus() agentStatus {
	if l.titleBusy && !l.reported {
		return agentStatus{State: "working", Since: time.Now(), Seen: true}
	}
	return agentStatus{}
}

type agentStatus struct {
	State string // idle, working, done, blocked, error, attention; "" none
	Kind  string // permission, question or auth, when blocked
	Msg   string
	Since time.Time
	// Seen: the person looked at the terminal since the status changed.
	Seen bool
}

// phoneID identifies the status a phone actually displayed. Keep nanoseconds
// as a string: JavaScript numbers lose precision, and an older acknowledgement
// must not dismiss a newer status, even in the same millisecond.
func (s agentStatus) phoneID() string {
	if s.State == "" || s.Since.IsZero() {
		return ""
	}
	return strconv.FormatInt(s.Since.UnixNano(), 10)
}

// needsYou is a status the person should act on or look at.
func (s agentStatus) needsYou() bool {
	switch s.State {
	case "blocked":
		return true
	case "done", "error", stateAttention:
		return !s.Seen
	}
	return false
}

func (s agentStatus) color() (style.Color, bool) {
	switch s.State {
	case "working":
		return accent, true
	case "blocked", stateAttention:
		if s.State == stateAttention && s.Seen {
			return style.Color{}, false
		}
		return lamp, true
	case "done":
		if s.Seen {
			return style.Color{}, false
		}
		return green, true
	case "error":
		return red, true
	}
	return style.Color{}, false
}

func (s agentStatus) describe() string {
	if s.Msg != "" {
		return s.Msg
	}
	switch s.State {
	case "working":
		return T("Working")
	case "done":
		return T("Finished")
	case "error":
		return T("Failed")
	case stateAttention:
		return T("Needs your attention")
	case "blocked":
		switch s.Kind {
		case "permission":
			return T("Waiting for your approval")
		case "question":
			return T("Has a question for you")
		case "auth":
			return T("Needs you to sign in")
		}
		return T("Waiting for you")
	}
	return ""
}

// shortStatus is a status that needs the person, in a word or two, for a
// line with no room for describe.
func shortStatus(s agentStatus) string {
	switch s.State {
	case "blocked":
		return T("Waiting")
	case "done":
		return T("Finished")
	case "error":
		return T("Failed")
	}
	return T("Needs you")
}

// setStatus records a terminal's new status and, when it newly needs the
// person while they are not looking at it, tells them.
func (a *App) setStatus(id string, l *liveSession, next agentStatus) {
	a.phoneStatusChanged(id, l, next)
	prev := l.Status
	if prev.State == next.State && prev.Kind == next.Kind && prev.Msg == next.Msg {
		return
	}
	l.screenQuestion, l.screenMisses = false, 0
	next.Since = time.Now()
	next.Seen = a.watching(id)
	l.Status = next
	a.recordTaskTerminal(id, l)
	if v := a.chats[id]; v != nil && (next.needsYou() || next.State == "done") {
		v.questionUntil = time.Now().Add(3 * time.Second)
	}
	if next.needsYou() && !next.Seen && !(prev.needsYou() && prev.State == next.State) {
		a.alertSoon(id)
	}
	a.updateBadge()
}

// A visible, structured question is also an input signal for CLIs that do
// not emit bells or OSC status. Keep authoritative permission/auth reports;
// only undo the status we inferred, never a newer report from the process.
func (a *App) observeQuestion(id string, l *liveSession, present bool) {
	if !present {
		if l.screenQuestion {
			l.screenMisses++
			if l.screenMisses >= 2 {
				a.setStatus(id, l, l.screenResting)
			}
		}
		return
	}
	l.screenMisses = 0
	if l.screenQuestion || l.Status.State == "blocked" || l.Status.State == "error" {
		return
	}
	resting := l.Status
	if resting.State == stateAttention || resting.State == "done" {
		resting = l.restingStatus()
	}
	a.setStatus(id, l, agentStatus{State: "blocked", Kind: "question"})
	l.screenQuestion, l.screenResting = true, resting
}

// coreStatus applies a status event of a core terminal.
func (a *App) coreStatus(address string, st *hc.Status) {
	for id, l := range a.live {
		if l.Address != address || !l.Running {
			continue
		}
		next := agentStatus{}
		if st != nil && st.State != "" {
			l.reported = true
			next = agentStatus{State: st.State, Kind: st.Kind, Msg: st.Msg}
		} else if l.Status.State == stateAttention || l.titled && !l.reported {
			// A program keeps its bell, and the state its title shows.
			continue
		}
		a.setStatus(id, l, next)
	}
}

// ring notes a bell or notification. A program's own 7501 state wins,
// unless it is a finished turn the person has already seen; a state read
// from its title does not, as a bell rung mid-turn asks for the person.
func (a *App) ring(id string, l *liveSession, msg string) {
	if v := a.chats[id]; v != nil {
		v.questionUntil = time.Now().Add(3 * time.Second)
	}
	st := l.Status
	if st.State == stateAttention && msg == "" {
		return // a bell adds nothing to a notification's words
	}
	inferred := !l.reported && st.State == "working"
	if inferred || st.State == "" || st.State == "idle" || st.State == stateAttention || (st.State == "done" && st.Seen) {
		a.setStatus(id, l, agentStatus{State: stateAttention, Msg: msg})
	}
}

// watching: the terminal is in front of the person now.
func (a *App) watching(id string) bool {
	if a.devices.selected != "" || !a.focused || a.preview != nil || a.overview || a.tasks.Open || a.usage.Open {
		return false
	}
	beside, _ := a.besideTerminal()
	return id == a.state.ActiveSession || id == beside
}

// markSeen runs each frame: a terminal in front of the person has been seen.
func (a *App) markSeen() {
	if a.devices.selected != "" {
		return
	}
	beside, _ := a.besideTerminal()
	for _, id := range []string{a.state.ActiveSession, beside} {
		a.markSeenOne(id)
	}
}

func (a *App) markSeenOne(id string) {
	if a.watching(id) {
		a.acknowledgeStatus(id)
		a.dismissPhoneAlert(id, a.live[id])
	}
}

// acknowledgeStatus is shared by the desktop and a visible phone detail.
// Blocked remains blocked until the program continues, even after being seen.
func (a *App) acknowledgeStatus(id string) {
	l := a.live[id]
	if l == nil || l.Status.Seen || l.Status.State == "" {
		return
	}
	l.Status.Seen = true
	if l.Status.State == stateAttention {
		l.Status = l.restingStatus()
	}
	if a.win != nil {
		a.win.FlashFrame(false)
	}
	a.updateBadge()
}

func (a *App) attentionCount() int {
	n := 0
	for _, l := range a.live {
		if l.Running && l.Status.needsYou() {
			n++
		}
	}
	return n
}

func (a *App) updateBadge() {
	n := a.attentionCount()
	if n == a.badge {
		return
	}
	a.badge = n
	if a.win != nil {
		mygo.App.SetBadgeCount(n)
	}
}

// alertSoon alerts after a moment, so signals that arrive together (a
// notification and a bell, or a state and its message) make one alert with
// the latest words.
func (a *App) alertSoon(id string) {
	if a.alertDelay == 0 {
		a.alert(id, a.live[id])
		return
	}
	if a.alerting[id] {
		return
	}
	a.alerting[id] = true
	time.AfterFunc(a.alertDelay, func() {
		a.post(func() {
			delete(a.alerting, id)
			if l := a.live[id]; l != nil && l.Running && l.Status.needsYou() && !l.Status.Seen {
				a.alert(id, l)
			}
		})
	})
}

// alert tells the person about a terminal they are not looking at.
func (a *App) alert(id string, l *liveSession) {
	title := a.alertTitle(id, l)
	if a.alertFn != nil && !a.state.Quiet {
		a.alertFn(id, title, l.Status.describe())
	}
}

func (a *App) alertTitle(id string, l *liveSession) string {
	title := l.Detected.Name
	if t := a.terminalInfo(id); t != nil && t.Name != "" && t.Agent != "Shell" {
		title = t.Name
	}
	if s := a.state.Session(l.SessionID); s != nil && s.Name != "" {
		title = s.Name
	}
	if title == "" {
		title = T("Terminal")
	}
	return title
}

// showAlert is alertFn in the running app: a desktop notification, which
// brings the terminal forward when clicked, and the taskbar flashing while
// the window is in the background.
func (a *App) showAlert(id, title, body string) {
	if !a.focused {
		a.win.FlashFrame(true)
	}
	a.desktopNotification("terminal-"+id, title, body)
}

// mygoNotification shows a notification through MyGo.
func (a *App) mygoNotification(id, title, body string) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body, Group: "agents"})
	go func() { _ = n.Show() }()
}

// revealNotification brings forward what a clicked notification is about.
func (a *App) revealNotification(id string) {
	if tid, ok := strings.CutPrefix(id, "terminal-"); ok {
		a.reveal(tid)
	}
}

// reveal brings a terminal forward, from a notification or the attention list.
func (a *App) reveal(id string) {
	a.hideUsage()
	a.tasks.Open = false
	t := a.terminalInfo(id)
	if t == nil || a.live[id] == nil {
		return
	}
	a.followWorktree(t.ProjectID, t.Cwd)
	if old := a.live[a.state.ActiveSession]; old != nil && !old.History && a.state.ActiveSession != id {
		a.snapshotTerminal(a.state.ActiveSession, old)
	}
	a.state.ActiveSession = id
	a.newChat.Open = false
	a.overview = false
	a.preview = nil
	a.previewRequest++
	a.focusMode = false
	a.releaseHistories()
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

// nextAttention reveals the terminal that has needed the person longest,
// after the one in front.
func (a *App) nextAttention() {
	best, bestSince := "", time.Time{}
	for id, l := range a.live {
		if !l.Running || !l.Status.needsYou() || id == a.state.ActiveSession {
			continue
		}
		if best == "" || l.Status.Since.Before(bestSince) {
			best, bestSince = id, l.Status.Since
		}
	}
	if best != "" {
		a.reveal(best)
	}
}

// waits: the agent waits on the person, who must act for it to go on.
func (s agentStatus) waits() bool {
	return s.State == "blocked" || s.State == stateAttention && !s.Seen
}

// statusDot shows a status as a mark a dot wide; nothing for none.
func statusDot(st agentStatus, size float32) {
	col, ok := st.color()
	if !ok {
		return
	}
	mark := markStill
	switch {
	case st.State == "working":
		mark = markTurning
	case st.waits():
		mark = markPulsing
	}
	activityMark(mark, col, size).Tooltip(st.describe())
}

// How an activity mark moves.
const (
	markStill   = iota // a dot in a faint halo: done or failed
	markTurning        // an arc turning round its ring: at work
	markPulsing        // a dot whose halo swells and fades: waiting
)

// activityMark draws a mark size wide at the middle of a box twice as wide,
// which holds its halo, so that it is centered wherever the box is. A mark
// that moves paints itself again in steps, about 15 a second, without the
// view being built, and only while it is in view.
func activityMark(mark int, col style.Color, size float32) ui.Element {
	return ui.Box().Style(style.Width(size*2), style.Height(size*2), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, size/2
		dot := func(radius float32, col style.Color) { p.FillPath((&ui.Path{}).Circle(cx, cy, radius), col) }
		switch mark {
		case markTurning:
			at := stepped(p, 1100, 18)
			w := max(1.4, size*.22)
			ring := rad + .5
			p.StrokePath((&ui.Path{}).Circle(cx, cy, ring), w, col.Alpha(.22))
			const sweep, n = 1.9, 12 // radians, and points along the arc
			points := make([][2]float32, n+1)
			for i := range points {
				a := float64(at)*2*math.Pi + sweep*float64(i)/n - math.Pi/2
				points[i] = [2]float32{cx + ring*float32(math.Cos(a)), cy + ring*float32(math.Sin(a))}
			}
			p.StrokePolyline(points, w, col)
		case markPulsing:
			at := stepped(p, 1500, 24)
			dot(rad*(1+at), col.Alpha(.42*(1-at)))
			dot(rad, col)
			if !dark && col == lamp {
				p.StrokePath((&ui.Path{}).Circle(cx, cy, rad-.4), .8, yellow.Alpha(.55))
			}
		default:
			dot(rad*1.6, col.Alpha(.18))
			dot(rad, col)
		}
	})
}

// stepped is how far through a cycle of ms milliseconds the frame is, from
// 0 to 1, in one of steps steps, and asks for the paint of the next.
func stepped(p *ui.Painter, ms, steps int64) float32 {
	now := p.Now().UnixMilli() % ms
	step := ms / steps
	p.RepaintAfter(time.Duration(step-now%step) * time.Millisecond)
	return float32(now/step*step) / float32(ms)
}

// spinner is the app's busy mark, size wide: an arc turning round a faint
// ring, as the mark of an agent at work, in muted ink. A spoked wheel's
// hairline spokes break up at the sizes the app shows it.
func spinner(size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		at := stepped(p, 900, 36)
		w := max(1.5, size*.13)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		ring := min(r.W, r.H)/2 - w/2 - .25
		p.StrokePath((&ui.Path{}).Circle(cx, cy, ring), w, muted.Alpha(.22))
		const sweep, n = 1.8, 14 // radians, and points along the arc
		points := make([][2]float32, n+1)
		for i := range points {
			a := float64(at)*2*math.Pi + sweep*float64(i)/n - math.Pi/2
			points[i] = [2]float32{cx + ring*float32(math.Cos(a)), cy + ring*float32(math.Sin(a))}
		}
		p.StrokePolyline(points, w, muted)
	})
}
