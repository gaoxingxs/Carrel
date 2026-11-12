package desktop

import (
	"time"

	"agentdesk/internal/hc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// An agent's status is its own report (OSC 7501, through herdr-core), or,
// in a local terminal, that its program rang the bell or sent a desktop
// notification (stateAttention): local terminals cannot answer the 7501
// query, so agents there do not report states.
const stateAttention = "attention"

type agentStatus struct {
	State string // idle, working, done, blocked, error, attention; "" none
	Kind  string // permission, question or auth, when blocked
	Msg   string
	Since time.Time
	// Seen: the person looked at the terminal since the status changed.
	Seen bool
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

func (s agentStatus) color() (ui.Color, bool) {
	switch s.State {
	case "working":
		return accent, true
	case "blocked", stateAttention:
		if s.State == stateAttention && s.Seen {
			return ui.Color{}, false
		}
		return yellow, true
	case "done":
		if s.Seen {
			return ui.Color{}, false
		}
		return green, true
	case "error":
		return red, true
	}
	return ui.Color{}, false
}

func (s agentStatus) describe() string {
	if s.Msg != "" {
		return s.Msg
	}
	switch s.State {
	case "working":
		return "工作中"
	case "done":
		return "已完成"
	case "error":
		return "出错了"
	case stateAttention:
		return "需要你处理"
	case "blocked":
		switch s.Kind {
		case "permission":
			return "等待你的确认"
		case "question":
			return "有问题要问你"
		case "auth":
			return "需要登录"
		}
		return "等待你处理"
	}
	return ""
}

// setStatus records a terminal's new status and, when it newly needs the
// person while they are not looking at it, tells them.
func (a *App) setStatus(id string, l *liveSession, next agentStatus) {
	prev := l.Status
	if prev.State == next.State && prev.Kind == next.Kind && prev.Msg == next.Msg {
		return
	}
	next.Since = time.Now()
	next.Seen = a.watching(id)
	l.Status = next
	if next.needsYou() && !next.Seen && !(prev.needsYou() && prev.State == next.State) {
		a.alertSoon(id)
	}
	a.updateBadge()
}

// coreStatus applies a status event of a core terminal.
func (a *App) coreStatus(address string, st *hc.Status) {
	for id, l := range a.live {
		if l.Address != address || !l.Running {
			continue
		}
		next := agentStatus{}
		if st != nil && st.State != "" {
			next = agentStatus{State: st.State, Kind: st.Kind, Msg: st.Msg}
		} else if l.Status.State == stateAttention {
			// A program that never reported keeps its bell.
			next = l.Status
		}
		a.setStatus(id, l, next)
	}
}

// ring notes a bell or notification. A program's own 7501 state wins,
// unless it is a finished turn the person has already seen.
func (a *App) ring(id string, l *liveSession, msg string) {
	st := l.Status
	if st.State == stateAttention && msg == "" {
		return // a bell adds nothing to a notification's words
	}
	if st.State == "" || st.State == "idle" || st.State == stateAttention || (st.State == "done" && st.Seen) {
		a.setStatus(id, l, agentStatus{State: stateAttention, Msg: msg})
	}
}

// watching: the terminal is in front of the person now.
func (a *App) watching(id string) bool {
	if !a.focused || a.preview != nil {
		return false
	}
	beside, _ := a.besideTerminal()
	return id == a.state.ActiveSession || id == beside
}

// markSeen runs each frame: a terminal in front of the person has been seen.
func (a *App) markSeen() {
	beside, _ := a.besideTerminal()
	for _, id := range []string{a.state.ActiveSession, beside} {
		a.markSeenOne(id)
	}
}

func (a *App) markSeenOne(id string) {
	l := a.live[id]
	if l == nil || l.Status.Seen || l.Status.State == "" || !a.watching(id) {
		return
	}
	l.Status.Seen = true
	if l.Status.State == stateAttention {
		l.Status = agentStatus{}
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
	title := l.Detected.Name
	if t := a.terminalInfo(id); t != nil && t.Name != "" && t.Agent != "Shell" {
		title = t.Name
	}
	if s := a.state.Session(l.SessionID); s != nil && s.Name != "" {
		title = s.Name
	}
	if title == "" {
		title = "终端"
	}
	if a.alertFn != nil && !a.state.Quiet {
		a.alertFn(id, title, l.Status.describe())
	}
}

// showAlert is alertFn in the running app: a desktop notification, which
// brings the terminal forward when clicked, and the taskbar flashing while
// the window is in the background.
func (a *App) showAlert(id, title, body string) {
	if !a.focused {
		a.win.FlashFrame(true)
	}
	n := mygo.NewNotification(mygo.NotificationOptions{ID: "terminal-" + id, Title: title, Body: body, Group: "agents"})
	go func() { _ = n.Show() }()
}

// reveal brings a terminal forward, from a notification or the attention list.
func (a *App) reveal(id string) {
	t := a.terminalInfo(id)
	if t == nil || a.live[id] == nil {
		return
	}
	if t.ProjectID != a.state.ActiveProject {
		a.selectProject(t.ProjectID)
	}
	if old := a.live[a.state.ActiveSession]; old != nil && !old.History && a.state.ActiveSession != id {
		a.snapshotTerminal(a.state.ActiveSession, old)
	}
	a.state.ActiveSession = id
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

// statusDot shows a status as a small colored dot; nothing for none.
func statusDot(c *ui.Context, st agentStatus, size float32) {
	if col, ok := st.color(); ok {
		d := ui.Box(c).Size(size, size).Radius(size / 2).Background(col).Shrink(0).Tooltip(st.describe())
		if st.State == "working" || st.needsYou() {
			// A halo, still: a pulse would draw frames for as long as an agent works.
			d.Shadow(0, 0, 0, size/2.5, col.Alpha(.24))
		}
	}
}
