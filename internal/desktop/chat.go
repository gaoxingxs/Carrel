package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

type chatBody struct {
	text string
	err  bool
	used uint64
}
type chatRead struct {
	ref        agents.ChatRef
	generation uint64
}
type chatView struct {
	agent, path, cwd, session    string
	terminal                     bool
	refs                         []agents.ChatRef
	ids                          map[string]int
	users                        []int
	results                      map[string]agents.ChatRef
	calls                        map[string]bool
	list, anchors                ui.ListState
	md                           markdown.Options
	draft, err, inputErr         string
	status                       agents.ChatStatus
	attachments                  []string
	pasting                      int
	inputPending                 bool
	loading, sending, active     bool
	outline                      bool
	query, filteredQuery         string
	filtered                     []int
	filteredCount                int
	highlight                    string
	open                         map[string]bool
	bodies                       map[string]chatBody
	pending                      map[string]bool
	cacheBytes                   int
	clock, generation            uint64
	cancel                       context.CancelFunc
	reads                        chan chatRead
	activity                     chan bool
	lastUsed                     time.Time
	detailOpen                   bool
	detail                       *editor.State
	question                     *remote.Question
	questionReading              bool
	questionAfter, questionUntil time.Time
	questionSent, questionErr    string
	questionNavigationState      string
	questionDrafts               map[string]*chatQuestionDraft
}

func (a *App) chatSource(id string) *workspace.Session {
	if l := a.live[id]; l != nil && l.SessionID != "" {
		if s := a.state.Session(l.SessionID); s != nil {
			return s
		}
	}
	if s := a.state.Session(id); s != nil {
		return s
	}
	return a.terminalInfo(id)
}

func (a *App) chatFor(id string) *chatView {
	s := a.chatSource(id)
	if s == nil || !agents.HasConversation(s.Agent) {
		return nil
	}
	if a.chats == nil {
		a.chats = map[string]*chatView{}
	}
	v := a.chats[id]
	if v != nil && v.agent == s.Agent && v.path == s.SourcePath && v.session == s.ID {
		return v
	}
	prev := v
	v = &chatView{agent: s.Agent, path: s.SourcePath, cwd: s.Cwd, session: s.ID, terminal: s.SourcePath == "", loading: s.SourcePath != "", filteredCount: -1,
		ids: map[string]int{}, results: map[string]agents.ChatRef{}, calls: map[string]bool{}, open: map[string]bool{}, bodies: map[string]chatBody{}, pending: map[string]bool{}, reads: make(chan chatRead, 64), activity: make(chan bool, 1)}
	if prev != nil {
		if prev.cancel != nil {
			prev.cancel()
		}
		// A transcript can attach or change mid-send (first message, /clear).
		// Input state continues here; workers resolve the current view by id.
		v.draft, v.terminal, v.attachments = prev.draft, prev.terminal, prev.attachments
		v.inputErr, v.pasting, v.sending, v.inputPending = prev.inputErr, prev.pasting, prev.sending, prev.inputPending
	}
	if v.cwd == "" {
		if p := a.state.Project(s.ProjectID); p != nil {
			v.cwd = p.Root
		}
	}
	v.list.Key = func(i int) any { return v.refs[i].ID }
	v.list.FollowEnd, v.list.FollowAnimation = true, &ui.Smooth
	v.md.OnLink = func(url string) {
		a.followLink(&document{Path: filepath.Join(v.cwd, "conversation.md"), md: &v.md}, url)
	}
	v.md.LoadImage = markdown.FileImages(v.cwd)
	a.chats[id] = v
	v.active = !v.terminal
	v.activity <- v.active
	v.lastUsed = time.Now()
	if v.path != "" {
		ctx, cancel := context.WithCancel(a.ctx)
		v.cancel = cancel
		go a.readChat(ctx, id, v)
	}
	return v
}

// Only panes being read poll. Hidden sessions retain their draft and list
// position, but release message bodies. Closed panes release the reader too.
func (a *App) syncChatViews() {
	for id, v := range a.chats {
		s := a.chatSource(id)
		if s == nil || !agents.HasConversation(s.Agent) {
			if v.cancel != nil {
				v.cancel()
			}
			delete(a.chats, id)
			continue
		}
		shown := !a.usage.Open && !a.tasks.Open && !a.overview && a.preview == nil && (id == a.state.ActiveSession || id == a.splitID)
		active := shown && !v.terminal
		if active != v.active {
			v.active = active
			select {
			case <-v.activity:
			default:
			}
			v.activity <- active
			if !active {
				v.bodies = map[string]chatBody{}
				v.cacheBytes = 0
			}
		}
		if shown {
			v.lastUsed = time.Now()
		}
		if active {
			a.syncChatQuestion(id, v)
		}
		if !shown && !v.sending && v.pasting == 0 && len(v.attachments) == 0 && (a.live[id] == nil || v.draft == "" && len(a.chats) > 4 && time.Since(v.lastUsed) > time.Minute) {
			if v.cancel != nil {
				v.cancel()
			}
			delete(a.chats, id)
		}
	}
}

func (a *App) readChat(ctx context.Context, id string, v *chatView) {
	reader := agents.ChatIndex{Agent: v.agent, Path: v.path}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	tick.Stop()
	active, generation, lastError := false, uint64(0), ""
	first := true
	var lastStatus agents.ChatStatus
	// One batch in flight bounds memory and main-thread work while opening
	// large histories. A hidden window cannot accumulate unbounded closures.
	deliver := func(fn func()) bool {
		done := make(chan struct{})
		a.post(func() {
			defer close(done)
			if a.chats[id] == v {
				fn()
			}
		})
		select {
		case <-done:
			return true
		case <-ctx.Done():
			return false
		}
	}
	read := func(req chatRead) bool {
		if req.generation != generation {
			return true
		}
		m, err := reader.Read(req.ref)
		text := m.Text
		if err != nil {
			text = T("This message changed. Reopen the conversation.")
		}
		return deliver(func() {
			if v.generation != req.generation {
				return
			}
			delete(v.pending, req.ref.ID)
			if i, ok := v.ids[req.ref.ID]; ok && v.refs[i] != req.ref {
				return
			}
			if r, ok := v.results[req.ref.CallID]; req.ref.Kind == "result" && ok && r != req.ref {
				return
			}
			if v.active {
				v.cache(req.ref.ID, text, err != nil)
			}
		})
	}
	scan := func() bool {
		for {
			refs, reset, more, err := reader.Scan(ctx)
			if ctx.Err() != nil {
				return false
			}
			msg := ""
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				msg = err.Error()
			}
			if reset {
				generation++
			}
			status := reader.Status
			if len(refs) > 0 || reset || msg != lastError || first || status != lastStatus {
				g := generation
				if !deliver(func() {
					v.err = msg
					if reset {
						v.reset(g)
					}
					v.append(refs)
					v.status = status
					v.loading = false
				}) {
					return false
				}
			}
			lastError = msg
			lastStatus = status
			first = false
			if !more {
				return true
			}
			// Let visible messages load before indexing the rest of a long file.
			for n := 0; n < 16; n++ {
				select {
				case req := <-v.reads:
					if !read(req) {
						return false
					}
				default:
					n = 16
				}
			}
			// Honor a hidden pane between batches.
			select {
			case active = <-v.activity:
				if !active {
					tick.Stop()
					return true
				}
			default:
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case active = <-v.activity:
			if active {
				tick.Reset(250 * time.Millisecond)
				if !scan() {
					return
				}
			} else {
				tick.Stop()
			}
		case <-tick.C:
			if active && !scan() {
				return
			}
		case req := <-v.reads:
			if !read(req) {
				return
			}
		}
	}
}

func (v *chatView) reset(g uint64) {
	v.refs = nil
	v.users = nil
	v.ids = map[string]int{}
	v.results = map[string]agents.ChatRef{}
	v.calls = map[string]bool{}
	v.bodies = map[string]chatBody{}
	v.pending = map[string]bool{}
	v.cacheBytes = 0
	v.generation = g
	v.filteredCount = -1
	v.list = ui.ListState{Key: func(i int) any { return v.refs[i].ID }, FollowEnd: true, FollowAnimation: &ui.Smooth}
}

func (v *chatView) append(refs []agents.ChatRef) {
	if len(refs) > 0 {
		v.questionUntil = time.Now().Add(3 * time.Second)
	}
	for _, r := range refs {
		if r.Kind == "result" && r.CallID != "" && v.calls[r.CallID] {
			v.results[r.CallID] = r
			continue
		}
		if i, ok := v.ids[r.ID]; ok {
			v.refs[i] = r
			if b, ok := v.bodies[r.ID]; ok {
				v.cacheBytes -= len(b.text)
				delete(v.bodies, r.ID)
			}
			continue
		}
		i := len(v.refs)
		v.ids[r.ID] = i
		v.refs = append(v.refs, r)
		if r.Kind == "user" {
			v.users = append(v.users, i)
		}
		if r.Kind == "tool" && r.CallID != "" {
			v.calls[r.CallID] = true
		}
	}
}

func (v *chatView) cache(id, text string, failed bool) {
	if old, ok := v.bodies[id]; ok {
		v.cacheBytes -= len(old.text)
	}
	v.clock++
	v.bodies[id] = chatBody{text, failed, v.clock}
	v.cacheBytes += len(text)
	for (v.cacheBytes > 8<<20 || len(v.bodies) > 80) && len(v.bodies) > 1 {
		oldest := ""
		used := ^uint64(0)
		for k, b := range v.bodies {
			if k != id && b.used < used {
				oldest, used = k, b.used
			}
		}
		if oldest == "" {
			break
		}
		v.cacheBytes -= len(v.bodies[oldest].text)
		delete(v.bodies, oldest)
	}
}

func (v *chatView) body(r agents.ChatRef) (string, bool) {
	if b, ok := v.bodies[r.ID]; ok {
		v.clock++
		b.used = v.clock
		v.bodies[r.ID] = b
		return b.text, true
	}
	if !v.pending[r.ID] {
		select {
		case v.reads <- chatRead{r, v.generation}:
			v.pending[r.ID] = true
		default:
		}
	}
	return r.Preview, false
}

func (a *App) canChatSend(id string, v *chatView) bool {
	l := a.live[id]
	return a.chatProcessAvailable(id, v) && l.Status.State != "blocked" && l.Status.State != stateAttention && v.question == nil && !v.sending && v.pasting == 0 && !v.inputPending
}

// Recheck the detected process off the UI thread immediately before input.
// Sending is serialized and never resumes or launches an agent implicitly.
func (a *App) sendChat(id string, v *chatView, text string) bool {
	text = strings.TrimRight(text, " \t\r\n")
	draft := text
	attachments := slices.Clone(v.attachments)
	for _, path := range attachments {
		if text != "" {
			text += "\n"
		}
		// Use explicit file references, including image-only submissions.
		// A bare image path can be rewritten into a native image placeholder
		// by Codex, which no longer has the same text in its durable receipt.
		text += "Attached file: " + quoteArg(path)
	}
	if text == "" || !a.canChatSend(id, v) {
		return false
	}
	if len(text) > 64<<10 {
		v.inputErr = T("Keep messages under 64 KiB")
		return false
	}
	if strings.ContainsFunc(text, func(r rune) bool { return (r < 32 && r != '\n' && r != '\r' && r != '\t') || r == 127 }) {
		v.inputErr = T("The message contains terminal control characters")
		return false
	}
	l := a.live[id]
	detected, gen, term, root := l.Detected, l.gen, l.Term, l.ShellPID
	input := l.lastInput
	path, agent := v.path, v.agent
	v.sending = true
	v.inputErr = ""
	go func() {
		pasted, confirmed := false, false
		defer func() {
			a.post(func() {
				// The view may have been rebuilt for a new transcript path.
				cur := a.chats[id]
				if cur == nil {
					return
				}
				cur.sending = false
				switch {
				case confirmed:
					if strings.TrimRight(cur.draft, " \t\r\n") == draft {
						cur.draft = ""
					}
					if slices.Equal(cur.attachments, attachments) {
						cur.attachments = nil
					}
					cur.list.ScrollToEnd()
				case cur.terminal:
					// The user took over in the terminal; it shows the outcome.
				case pasted:
					cur.inputPending = true
					cur.inputErr = T("The CLI did not confirm sending. Your draft is saved; review the terminal before retrying.")
				default:
					// Nothing was written: a menu, another input or a process
					// change needs the terminal.
					cur.inputErr = T("Open the terminal to continue this interaction")
					cur.questionUntil = time.Now().Add(3 * time.Second)
				}
			})
		}()
		// Receipts come from this worker's own read of records appended after
		// now, so hiding the pane or rebuilding the view cannot lose them.
		receipt := agents.ChatReceipt{Agent: agent, Path: path}
		if info, err := os.Stat(path); err == nil {
			receipt.Offset = info.Size()
		}
		guard := func() bool {
			cur := a.chats[id]
			return cur != nil && !cur.terminal && a.live[id] == l && l.gen == gen && l.Detected == detected && l.lastInput == input && a.chatProcessAvailable(id, cur)
		}
		// Only the paste checks for a menu: once the message is in the CLI's
		// input box, a numbered list in it would look like one.
		send := func(data string, menu bool) bool {
			if !a.checkChatProcess(detected, root) {
				return false
			}
			if menu {
				screen := term.Text()
				if remote.ParseQuestion(screen) != nil || remote.ParsePrompt(screen) != nil {
					return false
				}
			}
			deadline := time.Now().Add(time.Second)
			ok, ran := onMain(a, func() bool {
				if !guard() || time.Now().After(deadline) {
					return false
				}
				term.Send([]byte(data))
				l.lastInput = time.Now()
				input = l.lastInput
				return true
			})
			return ran && ok
		}
		wireText := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		previous := term.Text()
		if !send("\x1b[200~"+wireText+"\x1b[201~", true) {
			return
		}
		pasted = true
		// Codex turns Enter within 120 ms of a paste burst into a newline.
		// Wait for the paste to render, then for 250 ms of quiet. A working
		// CLI redraws its spinner continuously, so 1 s after the first
		// change is enough for the PTY to have caught up.
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		start := time.Now()
		var changed, quiet time.Time
		for {
			if time.Since(start) > 5*time.Second {
				return
			}
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
			}
			ok, ran := onMain(a, guard)
			if !ran || !ok {
				return
			}
			if screen := term.Text(); screen != previous {
				previous, quiet = screen, time.Now()
				if changed.IsZero() {
					changed = quiet
				}
			}
			if !changed.IsZero() && time.Since(start) >= 250*time.Millisecond && (time.Since(quiet) >= 250*time.Millisecond || time.Since(changed) >= time.Second) {
				break
			}
		}
		if !send("\r", false) {
			return
		}
		if path == "" {
			// No transcript is known yet, so there is no receipt to wait for.
			confirmed = true
			return
		}
		// A terminal write is not a receipt. Only the CLI's own record of the
		// message confirms it; never retry automatically and risk duplication.
		// A working CLI may hold the message until its turn ends.
		sent := time.Now()
		type check struct{ ok, working bool }
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
			}
			if found, _ := receipt.Find(wireText); found {
				confirmed = true
				return
			}
			c, ran := onMain(a, func() check { return check{guard(), l.Status.State == "working"} })
			if !ran || !c.ok {
				return
			}
			if wait := time.Since(sent); wait > 8*time.Second {
				if !c.working || wait > 10*time.Minute {
					return
				}
				tick.Reset(500 * time.Millisecond)
			}
		}
	}()
	return true
}

func (a *App) chatProcessAvailable(id string, v *chatView) bool {
	l := a.live[id]
	return l != nil && l.Running && !l.History && !l.Lost && l.Term != nil && l.Detected.Name == v.agent && l.Detected.PID > 0
}

func (a *App) checkChatProcess(detected agentproc.Agent, root int) bool {
	if a.chatInputCheck != nil {
		return a.chatInputCheck(detected)
	}
	processes, err := agentproc.Snapshot()
	if err != nil {
		return false
	}
	if root == 0 {
		root = detected.PID
	}
	found := agentproc.DescendantAgents(root, processes, agentproc.CommandLine)
	return len(found) == 1 && found[0].PID == detected.PID && found[0].Name == detected.Name && (detected.Started.IsZero() || agentproc.StartTime(detected.PID).Equal(detected.Started))
}

func (v *chatView) jumpUser(n int) {
	if n < 0 || n >= len(v.users) {
		return
	}
	v.highlight = v.refs[v.users[n]].ID
	v.list.ScrollTo(v.users[n], ui.Start)
}

func (v *chatView) showAnchors() {
	v.outline, v.query = true, ""
	v.filterAnchors()
	v.anchors.ScrollTo(v.currentUser(), ui.Center)
}

func (v *chatView) currentUser() int {
	if v.list.AtEnd() {
		return max(0, len(v.users)-1)
	}
	first, last := v.list.Visible()
	if row, ok := v.ids[v.highlight]; ok && row >= first && row <= last {
		if n, found := slices.BinarySearch(v.users, row); found {
			return n
		}
	}
	i, _ := slices.BinarySearch(v.users, first)
	if i >= len(v.users) || v.users[i] > first {
		i--
	}
	return max(0, i)
}

func (v *chatView) filterAnchors() {
	if v.filteredQuery == v.query && v.filteredCount == len(v.users) {
		return
	}
	v.filtered = nil
	q := strings.ToLower(strings.TrimSpace(v.query))
	for n, i := range v.users {
		if q == "" || strings.Contains(strings.ToLower(v.refs[i].Preview), q) {
			v.filtered = append(v.filtered, n)
		}
	}
	v.filteredQuery, v.filteredCount = v.query, len(v.users)
}

func chatAnchorLabel(v *chatView, n int) string {
	return fmt.Sprintf("%d  %s", n+1, v.refs[v.users[n]].Preview)
}
