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
	"carrel/internal/agentregistry"
	"carrel/internal/agents"
	"carrel/internal/remote"
	"carrel/internal/workspace"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type chatBody struct {
	text  string
	err   bool
	used  uint64
	diffs []chatFileDiff
	pics  []chatPic
	// json is a call's input or output read as JSON, made with the body.
	json *chatJSON
	size int
}

// chatSpan is a row of the list: refs first to last.
type chatSpan struct{ first, last int }

type chatRead struct {
	ref        agents.ChatRef
	generation uint64
}

type chatView struct {
	find                      chatFind
	revision                  uint64
	agent, path, cwd, session string
	terminal                  bool
	refs                      []agents.ChatRef
	ids                       map[string]int
	// rows are what the list shows: a message, or a run of tool calls;
	// rowOf is each ref's row, and users the rows of the person's messages.
	rows                         []chatSpan
	rowOf                        []int
	users                        []int
	results                      map[string]agents.ChatRef
	calls                        map[string]bool
	list                         listView
	md                           markdown.Options
	draft, err, inputErr         string
	cliError                     chatErrorState
	history                      chatHistory
	composerFocused, escaping    bool
	status                       agents.ChatStatus
	attachments                  []string
	pasting                      int
	outbox                       []*chatOutgoing
	complete                     chatComplete
	branches                     chatBranches
	commandWaiting               bool
	outKey                       int
	loading, sending, active     bool
	outline                      bool
	query                        string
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
	detail                       *chatDetailView
	question                     *remote.Question
	questionReading              bool
	questionAfter, questionUntil time.Time
	questionSent, questionErr    string
	questionSentAt               time.Time
	questionNavigationState      string
	questionDrafts               map[string]*chatQuestionDraft
	paste                        *chatPaste
	// mode is the floating switch's choice: 0 Terminal, 1 Chat.
	mode int
	// pickerTerminal: the terminal is in front for a screen of the CLI's
	// that a command opened (followCommand), and the chat comes back once
	// the CLI leaves it.
	pickerTerminal bool
	// unshown counts reads in a row that found a screen of the CLI's the
	// chat cannot answer; unshownBack: the person came back to the chat
	// while it stayed, so it does not take them away again.
	unshown     int
	unshownBack bool
	thumbs      map[string]*chatThumb
	// working: the agent is at work, since workingSince, which the
	// transcript's last line says.
	working      bool
	workingSince time.Time
	// Provider-native children are read-only views owned by this Chat. They
	// never enter workspace sessions and never acquire a PTY/input composer.
	native       []agents.Subagent
	nativeByCall map[string][]agents.Subagent
	nativeList   listView
	nativeOpen   bool
	childView    *chatView
	child        *agents.Subagent
	rootPath     string
	owner        string
	// listShown stays false until the initial index reaches its end, so
	// historical batches never appear as a stream of new messages.
	listShown bool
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
	v = &chatView{agent: s.Agent, path: s.SourcePath, cwd: s.Cwd, session: s.ID, terminal: s.SourcePath == "", loading: s.SourcePath != "",
		ids: map[string]int{}, results: map[string]agents.ChatRef{}, calls: map[string]bool{}, open: map[string]bool{}, bodies: map[string]chatBody{}, pending: map[string]bool{}, reads: make(chan chatRead, 64), activity: make(chan bool, 1)}
	if prev != nil {
		prev.find.search.stop()
		if prev.cancel != nil {
			prev.cancel()
		}
		prev.closeNativeChat()
		// A transcript can attach or change mid-send (first message, /clear).
		// Input state continues here; workers resolve the current view by id.
		v.draft, v.terminal, v.attachments = prev.draft, prev.terminal, prev.attachments
		v.pickerTerminal = prev.pickerTerminal
		v.commandWaiting = prev.commandWaiting
		v.inputErr, v.pasting, v.sending, v.paste = prev.inputErr, prev.pasting, prev.sending, prev.paste
		v.outbox, v.outKey = prev.outbox, prev.outKey
		v.history.sent = prev.history.sent
		v.escaping = prev.escaping
		// The new transcript counts the person's messages afresh.
		for i, o := range v.outbox {
			if o.want > 0 {
				o.want = i + 1
			}
		}
	}
	if v.cwd == "" {
		if p := a.sessionProject(s.ProjectID); p != nil {
			v.cwd = p.Root
		}
	}
	v.list.Key = v.rowKey
	v.owner = id
	v.list.FollowEnd = true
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
		go a.readChat(ctx, id, v, a.chatBases(s))
	}
	return v
}

// Only panes being read poll. Hidden sessions retain their draft and list
// position, but release message bodies. Closed panes release the reader too.
func (a *App) syncChatViews() {
	// Process discovery can turn a mounted shell into an agent before its first
	// transcript exists. Acquire visible readers on that event too; retained
	// terminal panes will not rerun chatFor just because the model changed.
	if a.devices.selected == "" && !a.usage.Open && !a.tasks.Open && !a.overview && !a.newChat.Open && a.preview == nil {
		for _, id := range []string{a.state.ActiveSession, a.splitID} {
			if id != "" {
				a.chatFor(id)
			}
		}
	}
	for id, v := range a.chats {
		s := a.chatSource(id)
		if s == nil || !agents.HasConversation(s.Agent) {
			v.closeNativeChat()
			v.find.search.stop()
			if v.cancel != nil {
				v.cancel()
			}
			delete(a.chats, id)
			continue
		}
		if s != nil && (s.SourcePath != v.path || s.Agent != v.agent || s.ID != v.session) {
			v = a.chatFor(id)
		}
		shown := a.devices.selected == "" && !a.usage.Open && !a.tasks.Open && !a.overview && !a.newChat.Open && a.preview == nil && (id == a.state.ActiveSession || id == a.splitID)
		active := shown && !v.terminal
		if active != v.active {
			v.active = active
			// Returning to a pane restores its place without animating the
			// backlog or the bodies reloaded after its cache was released.
			v.list.FollowAnimation = nil
			select {
			case <-v.activity:
			default:
			}
			v.activity <- active
			if !active {
				v.closeNativeChat()
				v.bodies = map[string]chatBody{}
				v.cacheBytes = 0
				v.thumbs = nil
			}
		}
		if shown {
			v.lastUsed = time.Now()
		}
		if active {
			a.syncChatQuestion(id, v)
			if l := a.live[id]; l != nil {
				v.working = l.Running && !l.History && l.Status.State == "working" && len(v.rows) > 0 && v.refs[len(v.refs)-1].Kind != "error" && a.chatLiveError(id, v) == ""
				v.workingSince = l.Status.Since
				v.settleOutbox()
				a.pumpChat(id, v)
			}
		}
		if !shown && !v.sending && v.pasting == 0 && len(v.outbox) == 0 && len(v.attachments) == 0 && (a.live[id] == nil || v.draft == "" && len(a.chats) > 4 && time.Since(v.lastUsed) > time.Minute) {
			v.closeNativeChat()
			v.find.search.stop()
			if v.cancel != nil {
				v.cancel()
			}
			delete(a.chats, id)
		}
	}
}

// chatBases are where the files a conversation names are: its folder, then
// its project's.
func (a *App) chatBases(s *workspace.Session) []string {
	bases := []string{s.Cwd}
	if p := a.sessionProject(s.ProjectID); p != nil {
		bases = append(bases, p.Roots()...)
	}
	return bases
}

func (a *App) readChat(ctx context.Context, id string, v *chatView, bases []string) {
	native := agents.SubagentIndex{Agent: v.agent, Path: v.path}
	reader := agents.ChatIndex{Agent: v.agent, Path: v.path, Child: v.child != nil, Native: &native}
	if v.child != nil && v.child.Embedded {
		reader.Embedded = v.child
	}
	var resolveAfter time.Time
	resolvedContext := v.child == nil || v.child.Embedded
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	tick.Stop()
	active, generation, lastError := false, uint64(0), ""
	first := true
	var lastStatus agents.ChatStatus
	var lastNative uint64
	// The final batch may contain only metadata, but must end loading.
	var lastMore bool
	// One batch in flight bounds memory and main-thread work while opening
	// large histories. A hidden window cannot accumulate unbounded closures.
	deliver := func(fn func()) bool {
		done := make(chan struct{})
		a.post(func() {
			defer close(done)
			if a.nativeChatCurrent(id, v) {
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
		var diffs []chatFileDiff
		var pics []chatPic
		var parsed *chatJSON
		if err == nil {
			switch m.Kind {
			case "tool":
				diffs = chatDiffs(m.Tool, text)
				if len(diffs) == 0 {
					parsed = parseChatJSON(text)
				}
			case "result":
				parsed = parseChatJSON(text)
			case "attachment":
				if data, e := m.Image(); e == nil {
					p := chatPic{key: req.ref.ID, data: data}
					p.w, p.h = pictureSize(data, false)
					pics = []chatPic{p}
				}
			case "agent", "user":
				pics = chatPictures(text, bases)
			}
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
				v.cache(req.ref.ID, text, err != nil, diffs...)
				if len(pics) > 0 {
					v.cachePics(req.ref.ID, pics)
				}
				if parsed != nil {
					v.cacheJSON(req.ref.ID, parsed)
				}
			}
		})
	}
	scan := func(catchUp bool) bool {
		if reader.Path == "" && v.child != nil {
			if time.Now().Before(resolveAfter) {
				return true
			}
			resolveAfter = time.Now().Add(2 * time.Second)
			path, err := agents.ResolveSubagent(ctx, v.agent, v.rootPath, *v.child)
			if err != nil {
				return deliver(func() { v.loading = false; v.err = T("The agent has not saved a child conversation yet") })
			}
			reader.Path, native.Path = path, path
		}
		if !resolvedContext {
			cwd, ready := agents.ChildWorkingDirectory(reader.Path)
			if cwd != "" {
				bases = append([]string{cwd}, bases...)
				if !deliver(func() { v.cwd = cwd; v.md.LoadImage = markdown.FileImages(cwd) }) {
					return false
				}
			}
			resolvedContext = ready
		}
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
			native.Discover(ctx, time.Now())
			var children []agents.Subagent
			changedNative := lastNative != native.Revision
			if changedNative {
				children = native.Snapshot()
			}
			status := reader.Status
			if len(refs) > 0 || reset || msg != lastError || first || status != lastStatus || changedNative || more != lastMore {
				g := generation
				if !deliver(func() {
					v.err = msg
					if reset {
						v.reset(g)
						v.loading = true
					}
					if len(refs) > 0 {
						v.list.FollowAnimation = nil
						if v.listShown && !v.loading && !catchUp && !more {
							v.list.FollowAnimation = &ui.Smooth
						}
					}
					v.append(refs)
					if reset || len(refs) > 0 {
						a.contentRevision++
					}
					v.status = status
					if changedNative {
						v.setNativeChildren(children)
						if selected := v.childView; selected != nil {
							for _, child := range children {
								sameCall := selected.child.ID == "" && child.CallID != "" && child.CallID == selected.child.CallID
								if sameCall || child.Key() == selected.child.Key() && child.Embedded && (child.Offset != selected.child.Offset || child.Length != selected.child.Length) {
									a.openNativeChat(id, v, child)
									break
								}
							}
						}
					}
					v.loading = more
				}) {
					return false
				}
			}
			lastError = msg
			lastStatus = status
			lastNative = native.Revision
			lastMore = more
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
				if !scan(true) {
					return
				}
			} else {
				tick.Stop()
			}
		case <-tick.C:
			if active && !scan(false) {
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
	v.closeNativeChat()
	v.history.reset()
	v.revision++
	if v.generation > 0 {
		v.find.focusHit = nil
	}
	v.find.dirty = true
	v.refs = nil
	v.rows, v.rowOf, v.users = nil, nil, nil
	v.ids = map[string]int{}
	v.results = map[string]agents.ChatRef{}
	v.calls = map[string]bool{}
	v.bodies = map[string]chatBody{}
	v.pending = map[string]bool{}
	v.cacheBytes = 0
	v.generation = g
	v.list = listView{Key: v.rowKey, FollowEnd: true}
	v.listShown = false
}

func (v *chatView) append(refs []agents.ChatRef) {
	if len(refs) > 0 {
		v.revision++
		v.questionUntil = time.Now().Add(3 * time.Second)
	}
	for _, r := range refs {
		if !v.loading && (r.Kind == "agent" || r.Kind == "user") {
			v.cliError.dismiss()
		}
		if r.Kind == "result" && r.CallID != "" && v.calls[r.CallID] {
			v.results[r.CallID] = r
			continue
		}
		if i, ok := v.ids[r.ID]; ok {
			v.refs[i] = r
			if b, ok := v.bodies[r.ID]; ok {
				v.cacheBytes -= b.size
				delete(v.bodies, r.ID)
			}
			continue
		}
		i := len(v.refs)
		v.ids[r.ID] = i
		v.refs = append(v.refs, r)
		// A call goes on the run before it; anything else is a row.
		if n := len(v.rows); n > 0 && chatCall(r) && v.rows[n-1].last == i-1 && chatCall(v.refs[v.rows[n-1].first]) {
			v.rows[n-1].last = i
		} else {
			v.rows = append(v.rows, chatSpan{i, i})
		}
		v.rowOf = append(v.rowOf, len(v.rows)-1)
		if r.Kind == "user" {
			v.users = append(v.users, len(v.rows)-1)
		}
		if r.Kind == "tool" && r.CallID != "" {
			v.calls[r.CallID] = true
		}
	}
}

// chatCall: a ref that goes in a run, a call or an output without one.
func chatCall(r agents.ChatRef) bool { return r.Kind == "tool" || r.Kind == "result" }

// rowKey keeps a row's place as it grows: its first ref's ID. The row
// after the last is the line that says the agent works.
func (v *chatView) rowKey(i int) any {
	if i >= len(v.rows) {
		return "chat-working"
	}
	return v.refs[v.rows[i].first].ID
}

// userRef is the person's message n.
func (v *chatView) userRef(n int) agents.ChatRef { return v.refs[v.rows[v.users[n]].first] }

func (v *chatView) cache(id, text string, failed bool, diffs ...chatFileDiff) {
	if old, ok := v.bodies[id]; ok {
		v.cacheBytes -= old.size
	}
	v.clock++
	size := len(text)
	for _, f := range diffs {
		size += f.bytes * 4
	}
	v.bodies[id] = chatBody{text: text, err: failed, used: v.clock, diffs: diffs, size: size}
	v.cacheBytes += size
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
		v.cacheBytes -= v.bodies[oldest].size
		delete(v.bodies, oldest)
	}
}

// cachePics adds the images a cached message shows, which count toward the
// cache as their encoded data does.
func (v *chatView) cachePics(id string, pics []chatPic) {
	b, ok := v.bodies[id]
	if !ok {
		return
	}
	for _, p := range pics {
		b.size += len(p.data)
		v.cacheBytes += len(p.data)
	}
	b.pics = pics
	v.bodies[id] = b
}

// cacheJSON adds a body's JSON, which counts toward the cache by its size.
func (v *chatView) cacheJSON(id string, j *chatJSON) {
	b, ok := v.bodies[id]
	if !ok {
		return
	}
	b.json = j
	b.size += j.size
	v.cacheBytes += j.size
	v.bodies[id] = b
}

// pics are the images of a message already read.
func (v *chatView) pics(r agents.ChatRef) []chatPic {
	return v.bodies[r.ID].pics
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

// canChatSend: the composer can take a message. A bell or a finished turn
// does not stop it; a prompt the CLI is showing does, as it needs an answer
// first. Messages sent while another is on its way wait their turn.
func (a *App) canChatSend(id string, v *chatView) bool {
	return agentregistry.Get(v.agent).Capabilities().Input && v.child == nil && v.active && !v.terminal && !v.commandWaiting && a.gitMutation != "branch" && a.chatProcessAvailable(id, v) && a.live[id].Status.State != "blocked" && v.question == nil && v.pasting == 0
}

// canChatDeliver: a waiting message can go to the CLI now.
func (a *App) canChatDeliver(id string, v *chatView) bool {
	if l := a.live[id]; l != nil && l.phoneQuestion {
		return false
	}
	if l := a.live[id]; l != nil && l.phoneInput != nil {
		p := l.phoneInput
		if p.busy || p.paste.input == l.lastInput && p.paste.gen == l.gen && p.paste.detected == l.Detected {
			return false
		}
	}
	return a.canChatSend(id, v) && !v.sending && !v.escaping
}

// sendChat queues the composer's message and empties the composer. The
// detected process is rechecked off the UI thread immediately before input.
// Sending never resumes or launches an agent implicitly.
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
	v.outKey++
	o := &chatOutgoing{key: v.outKey, text: text, draft: draft, attachments: attachments}
	v.outbox = append(v.outbox, o)
	v.history.remember(o)
	v.draft, v.attachments, v.inputErr = "", nil, ""
	v.complete = chatComplete{}
	v.list.ScrollToEnd()
	a.pumpChat(id, v)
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
	v.highlight = v.userRef(n).ID
	v.list.ScrollTo(v.users[n], style.Start)
}

func (v *chatView) showAnchors() {
	v.outline = true
	v.find.focus, v.find.dirty = true, true
}

func (v *chatView) currentUser() int {
	if v.list.AtEnd() {
		return max(0, len(v.users)-1)
	}
	first, last := v.list.Visible()
	if i, ok := v.ids[v.highlight]; ok && v.rowOf[i] >= first && v.rowOf[i] <= last {
		row := v.rowOf[i]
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

func chatAnchorLabel(v *chatView, n int) string {
	return fmt.Sprintf("%d  %s", n+1, v.userRef(n).Preview)
}
