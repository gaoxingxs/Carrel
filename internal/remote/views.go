package remote

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"carrel/internal/agents"
)

// Host is what phones reach of the app beyond the board. Its methods are
// called on the server's goroutines, never the window's.
type Host interface {
	// Transcript is the transcript of the agent at id: its kind and path,
	// "" when none is known.
	Transcript(id string) (agent, path string)
	// Type sends data to the agent's terminal as if typed.
	Type(id string, data []byte) error
	// Paste pastes text into the agent's terminal: bracketed when its
	// program asks, so a line break in it does not send it.
	Paste(id, text string) error
	// Watch follows a herdr-core terminal from its screen on; nil without
	// an error for a terminal this app runs, whose Screen is read instead.
	Watch(id string) (Watcher, error)
	// Screen is the text at the end of a terminal this app runs.
	Screen(id string) (string, error)
	// Launch starts a terminal in a project, with agent in it, or a shell
	// for "": the id of the terminal, which the board then lists.
	Launch(project, agent string) (string, error)
}

// Watcher is a terminal's output as it comes, at the terminal's own size.
type Watcher interface {
	Size() (cols, rows int)
	// Next returns output, or the size the terminal took (cols > 0).
	Next() (data []byte, cols, rows int, err error)
	Close() error
}

// SizeHost lends a terminal's size to an interactive phone. Closing the
// lease restores the previous viewer, or the desktop's latest size.
type SizeHost interface {
	TerminalSize(id string) (SizeLease, error)
}

// SeenHost acknowledges a status displayed by a visible phone detail. Viewing
// is allowed for watch-only devices too; it never answers an agent's prompt.
type SeenHost interface {
	Seen(id, statusID string)
}

// DiagnosticHost reads only the currently viewed terminal. The host owns
// process/input identity so stale screen errors disappear on new input.
type DiagnosticHost interface{ Diagnostic(id string) string }

type SizeLease interface {
	Resize(cols, rows int) error
	Close() error
}

type terminalSize struct{ cols, rows int }

func validTerminalSize(cols, rows int) bool {
	return cols >= 2 && cols <= 500 && rows >= 1 && rows <= 200
}

type terminalInput struct {
	request request
	done    chan error
}

// SetHost connects the server to the app.
func (s *Server) SetHost(h Host) {
	s.mu.Lock()
	s.host = h
	s.mu.Unlock()
}

func (s *Server) theHost() Host {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host
}

const (
	chatTail    = 2 << 20 // bytes of a transcript read when it opens
	chatEntries = 300     // entries sent when it opens
	chatPoll    = time.Second
	screenPoll  = 2 * time.Second
	// screenFast is how often the screen is read for screenBurst after the
	// phone types, while the program answers.
	screenFast  = 250 * time.Millisecond
	screenBurst = 3 * time.Second
	screenLines = 60
	outBatch    = 30 * time.Millisecond
	outMax      = 48 << 10
)

// A phone looks at one agent at a time: its conversation, and its terminal
// while that shows. Each runs on a goroutine of its own until replaced,
// closed, or the connection ends.
type views struct {
	chat, term context.CancelFunc
	chatID     string
	termID     string
	sizes      chan terminalSize
	inputs     chan terminalInput
	termCtx    context.Context
	// typed wakes the screen of a local terminal, which the input changed.
	typed chan struct{}
}

func (p *peer) stopChat() {
	if p.views.chat != nil {
		p.views.chat()
		p.views.chat = nil
	}
	p.views.chatID = ""
}

func (p *peer) stopTerm() {
	if p.views.term != nil {
		p.views.term()
		p.views.term = nil
	}
	p.views.termID, p.views.sizes, p.views.inputs, p.views.termCtx = "", nil, nil, nil
}

// deliver queues msg, waiting while the queue is full: a terminal's output
// waits for the phone rather than dropping it, and the core waits too.
func (p *peer) deliver(ctx context.Context, msg any) bool {
	data, err := json.Marshal(msg)
	if err != nil {
		return false
	}
	select {
	case p.out <- data:
		return true
	case <-ctx.Done():
		return false
	case <-p.ctx.Done():
		return false
	}
}

type request struct {
	T        string `json:"t"`
	ID       string `json:"id"`
	Data     string `json:"data"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
	StatusID string `json:"statusId"`
	Token    string `json:"token"`
	// An answer: the option's key, for the prompt named FP.
	Key string `json:"key"`
	FP  string `json:"fp"`
	// On: the page is in front (visible).
	On bool `json:"on"`
	// Sub is a push subscription, nil to stop alerts; Hello the first
	// alert, in the page's words, that says they arrive.
	Sub   *PushSub `json:"sub"`
	Hello Alert    `json:"hello"`
	// Project and Agent: what to launch.
	Project string `json:"project"`
	Agent   string `json:"agent"`
}

// handle answers a phone's request beyond a ping.
func (p *peer) handle(r request) {
	host := p.s.theHost()
	if host == nil {
		return
	}
	switch r.T {
	case "open":
		p.stopChat()
		ctx, cancel := context.WithCancel(p.ctx)
		p.views.chat = cancel
		p.views.chatID = r.ID
		go p.followChat(ctx, host, r.ID)
	case "seen":
		if r.ID != "" && r.ID == p.views.chatID && p.visible.Load() && r.StatusID != "" {
			if h, ok := host.(SeenHost); ok {
				h.Seen(r.ID, r.StatusID)
			}
		}
	case "close":
		p.stopChat()
		p.stopTerm()
	case "term":
		p.stopTerm()
		ctx, cancel := context.WithCancel(p.ctx)
		p.views.term = cancel
		p.views.termID = r.ID
		p.views.sizes = make(chan terminalSize, 1)
		p.views.inputs = make(chan terminalInput)
		p.views.termCtx = ctx
		sizes, inputs := p.views.sizes, p.views.inputs
		go func() {
			defer cancel() // wake an input waiting on a view that ended
			p.followTerm(ctx, host, r.ID, sizes, inputs)
		}()
	case "resize":
		if !p.answers() || r.ID != p.views.termID || p.views.sizes == nil || !validTerminalSize(r.Cols, r.Rows) {
			return
		}
		// Coalesce rotation/keyboard animation to the latest size.
		select {
		case <-p.views.sizes:
		default:
		}
		p.views.sizes <- terminalSize{r.Cols, r.Rows}
	case "unterm":
		p.stopTerm()
	case "visible":
		p.visible.Store(r.On)
		if !r.On {
			p.stopTerm()
		}
	case "push":
		if err := p.subscribe(r.Sub, r.Hello); err != nil {
			p.deliver(p.ctx, map[string]string{"t": "error", "error": err.Error()})
		}
	case "prompt":
		go p.sendPrompt(host, r.ID)
	case "launch":
		if !p.answers() {
			p.deliver(p.ctx, map[string]string{"t": "error", "code": "watch_only"})
			return
		}
		go p.launch(host, r)
	case "answer":
		if !p.answers() {
			p.deliver(p.ctx, map[string]string{"t": "error", "id": r.ID, "code": "watch_only"})
			return
		}
		go p.answer(host, r)
	case "submit", "submission":
		p.submit(host, r)
	case "input", "paste":
		if r.Data == "" || len(r.Data) > 64<<10 {
			return
		}
		if !p.answers() {
			p.deliver(p.ctx, map[string]string{"t": "error", "id": r.ID, "code": "watch_only"})
			return
		}
		var err error
		if r.Cols != 0 || r.Rows != 0 {
			// The view serializes size acquisition with input. Merely sending
			// a resize frame first is insufficient: resize runs on another
			// goroutine and could otherwise arrive after the key's redraw.
			if !validTerminalSize(r.Cols, r.Rows) || r.ID != p.views.termID || p.views.inputs == nil {
				return
			}
			input := terminalInput{r, make(chan error, 1)}
			select {
			case p.views.inputs <- input:
				select {
				case err = <-input.done:
				case <-p.views.termCtx.Done():
					return
				}
			case <-p.views.termCtx.Done():
				return
			}
		} else {
			err = typeRequest(host, r)
		}
		if err != nil {
			p.deliver(p.ctx, map[string]string{"t": "error", "id": r.ID, "error": err.Error()})
			return
		}
		select {
		case p.views.typed <- struct{}{}:
		default:
		}
	}
}

func typeRequest(host Host, r request) error {
	if r.T == "paste" {
		return host.Paste(r.ID, r.Data)
	}
	return host.Type(r.ID, []byte(r.Data))
}

// followChat sends the end of the agent's conversation, then what is
// added to it, reading the transcript again as it grows.
func (p *peer) followChat(ctx context.Context, host Host, id string) {
	var reader agents.ConversationReader
	var diagnostic string
	first := true
	tick := time.NewTicker(chatPoll)
	defer tick.Stop()
	for n := 0; ; n++ {
		if n%3 == 0 {
			agent, path := host.Transcript(id)
			if !agents.HasConversation(agent) {
				path = ""
			}
			changed := reader.Agent != agent || reader.Path != path
			if changed {
				reader = agents.ConversationReader{Agent: agent, Path: path}
			}
			if (first || changed) && (path == "" || !first) {
				if !p.deliver(ctx, map[string]any{"t": "chat", "id": id, "none": path == "", "reset": true, "entries": []agents.Entry{}}) {
					return
				}
			}
			first = false
		}
		if reader.Path != "" {
			entries, reset, err := reader.Scan(chatTail)
			if err == nil {
				if reset && len(entries) > chatEntries {
					entries = entries[len(entries)-chatEntries:]
				}
				if (reset || len(entries) > 0) && !p.deliver(ctx, map[string]any{"t": "chat", "id": id, "reset": reset, "agent": reader.Agent, "entries": nonNil(entries)}) {
					return
				}
			}
		}
		if h, ok := host.(DiagnosticHost); ok && p.visible.Load() {
			text := h.Diagnostic(id)
			if text != diagnostic || n == 0 {
				diagnostic = text
				if !p.deliver(ctx, map[string]string{"t": "diagnostic", "id": id, "text": text}) {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func nonNil(e []agents.Entry) []agents.Entry {
	if e == nil {
		return []agents.Entry{}
	}
	return e
}

// followTerm sends a herdr-core terminal's output as it comes, in batches,
// or the text at the end of a local terminal while it changes.
func (p *peer) followTerm(ctx context.Context, host Host, id string, sizes <-chan terminalSize, inputs <-chan terminalInput) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w, err := host.Watch(id)
	if err != nil {
		p.deliver(ctx, map[string]string{"t": "term", "id": id, "error": err.Error()})
		return
	}
	if w == nil {
		// A local terminal exposes text only. Reject a stale/malformed
		// sized input without leaving the peer waiting on an unhandled channel.
		go func() { defer cancel(); p.followScreen(ctx, host, id) }()
		for {
			select {
			case <-ctx.Done():
				return
			case input := <-inputs:
				input.done <- errors.New("terminal does not support resizing")
			}
		}
	}
	defer w.Close()
	sizeHost, resizable := host.(SizeHost)
	var lease SizeLease
	release := func() {
		if lease != nil {
			_ = lease.Close()
			lease = nil
		}
	}
	defer release()
	resize := func(cols, rows int) error {
		if !resizable || !p.answers() || ctx.Err() != nil {
			return errors.New("terminal is not available for input")
		}
		if lease == nil {
			lease, err = sizeHost.TerminalSize(id)
		}
		if ctx.Err() != nil || !p.answers() {
			release()
			return errors.New("terminal is not available for input")
		}
		if err == nil && lease != nil {
			err = lease.Resize(cols, rows)
		}
		if err != nil {
			release()
		}
		return err
	}
	go func() {
		<-ctx.Done()
		_ = w.Close()
	}()
	cols, rows := w.Size()
	if !p.deliver(ctx, map[string]any{"t": "term", "id": id, "cols": cols, "rows": rows, "resizable": resizable}) {
		return
	}
	type piece struct {
		data       []byte
		cols, rows int
		err        error
	}
	pieces := make(chan piece, 64)
	go func() {
		defer close(pieces)
		for {
			data, c, r, err := w.Next()
			select {
			case pieces <- piece{data, c, r, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	var buf []byte
	flush := func() bool {
		if len(buf) == 0 {
			return true
		}
		ok := p.deliver(ctx, map[string]any{"t": "out", "id": id, "data": buf}) // []byte goes as base64
		buf = nil
		return ok
	}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		allowed, roleChanged := p.answerChanges()
		if !allowed {
			release()
		}
		select {
		case <-ctx.Done():
			return
		case <-roleChanged:
		case input := <-inputs:
			// An older coalesced layout request must not override the size
			// carried by the key. The peer waits for this input before it
			// accepts the next request, so no newer size can be lost here.
			select {
			case <-sizes:
			default:
			}
			r := input.request
			err := resize(r.Cols, r.Rows)
			if err == nil && p.answers() && ctx.Err() == nil {
				err = typeRequest(host, r)
			}
			input.done <- err
		case size := <-sizes:
			if !resizable || !p.answers() || ctx.Err() != nil {
				continue
			}
			if err := resize(size.cols, size.rows); err != nil {
				p.deliver(ctx, map[string]string{"t": "error", "id": id, "error": err.Error()})
			}
		case <-timer.C:
			if !flush() {
				return
			}
		case pc, ok := <-pieces:
			if !ok {
				return
			}
			if pc.err != nil {
				flush()
				p.deliver(ctx, map[string]string{"t": "term", "id": id, "ended": "1"})
				return
			}
			if pc.cols > 0 {
				// Output written at the old size goes first.
				if !flush() || !p.deliver(ctx, map[string]any{"t": "size", "id": id, "cols": pc.cols, "rows": pc.rows}) {
					return
				}
				continue
			}
			if len(buf) == 0 {
				timer.Reset(outBatch)
			}
			buf = append(buf, pc.data...)
			if len(buf) >= outMax {
				timer.Stop()
				if !flush() {
					return
				}
			}
		}
	}
}

// followScreen sends the last lines of a local terminal's text, again when
// they change: every few seconds, and often for a moment after the phone
// types, so that what it typed shows as it would in a terminal.
func (p *peer) followScreen(ctx context.Context, host Host, id string) {
	last := ""
	var fast time.Time
	for first := true; ; first = false {
		text, err := host.Screen(id)
		if err == nil && (first || text != last) {
			last = text
			if !p.deliver(ctx, map[string]any{"t": "screen", "id": id, "text": tailLines(text, screenLines)}) {
				return
			}
		}
		wait := screenPoll
		if time.Now().Before(fast) {
			wait = screenFast
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-p.views.typed:
			timer.Stop()
			fast = time.Now().Add(screenBurst)
			// The program answers the keys a moment later.
			select {
			case <-ctx.Done():
				return
			case <-time.After(120 * time.Millisecond):
			}
		}
	}
}

// tailLines is the last n lines of text, without the blank ones at its end.
func tailLines(text string, n int) string {
	end := len(text)
	for end > 0 && (text[end-1] == '\n' || text[end-1] == ' ' || text[end-1] == '\r') {
		end--
	}
	start := end
	for i := 0; i < n && start > 0; i++ {
		start--
		for start > 0 && text[start-1] != '\n' {
			start--
		}
	}
	return text[start:end]
}

// launch starts what the phone asked for and tells it the terminal, which
// it opens; an error says why not.
func (p *peer) launch(host Host, r request) {
	id, err := host.Launch(r.Project, r.Agent)
	if err != nil {
		p.deliver(p.ctx, map[string]string{"t": "error", "error": err.Error()})
		return
	}
	p.deliver(p.ctx, map[string]string{"t": "launched", "id": id, "agent": r.Agent})
}

// sendPrompt tells the phone the menu the agent shows now, if any.
func (p *peer) sendPrompt(host Host, id string) {
	text, err := host.Screen(id)
	var pr *Prompt
	if err == nil {
		pr = ParsePrompt(text)
	}
	p.deliver(p.ctx, map[string]any{"t": "prompt", "id": id, "prompt": pr})
}

// answer chooses an option of the menu the phone saw, only while the agent
// still shows that menu: an answer to an earlier question, or one another
// device gave meanwhile, is not typed into whatever came after.
func (p *peer) answer(host Host, r request) {
	text, err := host.Screen(r.ID)
	var pr *Prompt
	if err == nil {
		pr = ParsePrompt(text)
	}
	if pr == nil || pr.FP != r.FP || !slices.ContainsFunc(pr.Options, func(o Option) bool { return o.Key == r.Key }) {
		p.deliver(p.ctx, map[string]any{"t": "error", "id": r.ID, "code": "changed"})
		p.deliver(p.ctx, map[string]any{"t": "prompt", "id": r.ID, "prompt": pr})
		return
	}
	if err := host.Type(r.ID, []byte(r.Key)); err != nil {
		p.deliver(p.ctx, map[string]string{"t": "error", "id": r.ID, "error": err.Error()})
		return
	}
	p.deliver(p.ctx, map[string]string{"t": "answered", "id": r.ID, "key": r.Key})
}
