package desktop

import (
	"context"
	"errors"
	"strings"
	"time"

	"carrel/internal/agents"
	"carrel/internal/remote"
)

type phoneInput struct {
	paste *chatPaste
	busy  bool
}

func (h phoneHost) MessageRun(ctx context.Context, id, run, text string, allowed func() bool) error {
	type target struct {
		id   string
		live *liveSession
	}
	t, ok := onMain(h.a, func() target { tid, l := h.a.deviceTerminal(id, run); return target{tid, l} })
	if !ok || t.live == nil {
		return ended()
	}
	// Message checks this callback on the UI thread immediately before each
	// write; a resumed process cannot inherit a delayed message.
	return h.Message(ctx, t.id, text, func() bool { _, l := h.a.deviceTerminal(id, run); return allowed() && l == t.live })
}

// Message owns one paste/Enter transaction independently of the desktop pane.
// A cancelled paste remains resumable, but never gets pasted twice. All shared
// terminal identity and input state is inspected on the UI thread.
func (h phoneHost) Message(ctx context.Context, id, text string, allowed func() bool) error {
	a := h.a
	wire := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var l *liveSession
	var p *chatPaste
	var input *phoneInput
	var root int
	resume := false
	review := errors.New(T("The terminal input changed. Review it before sending again."))
	startBy := time.Now().Add(4 * time.Second)
	err, ran := onMain(a, func() error {
		if ctx.Err() != nil || time.Now().After(startBy) || !allowed() {
			return context.Canceled
		}
		l = a.liveTerminal(id)
		if l == nil || l.Lost {
			return ended()
		}
		if l.phoneQuestion {
			return review
		}
		if v := a.chats[id]; v != nil {
			if v.sending {
				return review
			}
			if q := v.paste; q != nil {
				if q.live == l && q.gen == l.gen && q.detected == l.Detected && q.input == l.lastInput {
					return review
				}
				v.paste = nil
			}
		}
		if l.phoneInput != nil && l.phoneInput.busy {
			return errors.New(T("Another message is still in the CLI's input. Submit or clear it in the terminal."))
		}
		if old := l.phoneInput; old != nil {
			q := old.paste
			if q.gen == l.gen && q.detected == l.Detected && q.input == l.lastInput {
				if q.text != wire {
					return review
				}
				p, resume = q, true
			}
		}
		if p == nil {
			p = &chatPaste{text: wire, live: l, gen: l.gen, detected: l.Detected, input: l.lastInput}
			if s := a.state.Session(l.SessionID); s != nil && s.Agent == l.Detected.Name && agents.HasConversation(s.Agent) && !chatCommand(wire) {
				p.receipt = agents.ChatReceipt{Agent: s.Agent, Path: s.SourcePath}
			}
		}
		input = &phoneInput{paste: p, busy: true}
		l.phoneInput = input
		root = l.ShellPID
		return nil
	})
	if !ran {
		return ended()
	}
	if err != nil {
		return err
	}
	entered := false
	defer func() {
		onMain(a, func() bool {
			input.busy = false
			if l.phoneInput == input && (entered || !p.marked) {
				l.phoneInput = nil
			}
			if v := a.chats[id]; v != nil {
				a.pumpChat(id, v)
			}
			return true
		})
	}()
	guard := func() bool {
		return ctx.Err() == nil && allowed() && a.liveTerminal(id) == l && !l.Lost && l.gen == p.gen && l.Detected == p.detected && l.lastInput == p.input && l.Status.State != "blocked"
	}
	alive := func() bool { ok, ran := onMain(a, guard); return ran && ok }
	term := l.Term
	process := func() bool { return p.detected.Name == "" || a.checkChatProcess(p.detected, root) }
	if !alive() || !process() {
		return review
	}
	screen := term.Text()
	if chatMenu(screen, wire) || unshownScreen(screen) {
		return errors.New(T("Open the terminal to continue this interaction"))
	}
	payload := chatPayload(p.detected.Name, wire)
	settle := chatSettle(p.detected.Name, payload)
	if !resume {
		if p.receipt.Path != "" {
			if err := p.receipt.Mark(); err != nil {
				return err
			}
		}
		p.before = screen[max(0, len(screen)-(128<<10)):]
		pasteBy := time.Now().Add(time.Second)
		ok, ran := onMain(a, func() bool {
			if !guard() || time.Now().After(pasteBy) {
				return false
			}
			if p.detected.Name == "" {
				term.Paste(wire)
			} else {
				term.Send([]byte(payload))
			}
			l.lastInput = time.Now()
			p.input, p.marked = l.lastInput, true
			return true
		})
		if !ran || !ok {
			return review
		}
	}
	// A TUI can echo a paste before its burst/newline handling has finished.
	// Respect the adapter's full delay, even when the first paint is immediate.
	const echoHold = 300 * time.Millisecond
	readyAt := p.input.Add(settle)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.ctx.Done():
		return a.ctx.Err()
	case <-time.After(time.Until(readyAt) - echoHold):
	}
	start, echoed := time.Now(), time.Time{}
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for time.Since(start) < 12*time.Second {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-a.ctx.Done():
			return a.ctx.Err()
		case <-tick.C:
		}
		if !alive() {
			return review
		}
		screen = term.Text()
		if chatMenu(screen, wire) {
			return errors.New(T("Open the terminal to continue this interaction"))
		}
		// A shell can echo differently, and an explicit retry after a paste
		// authorizes Enter in the same untouched editor.
		tail := screen[max(0, len(screen)-(128<<10)):]
		if resume || p.detected.Name == "" && tail != p.before || chatPasteEcho(tail, p.before, wire) {
			if echoed.IsZero() {
				echoed = time.Now()
			}
		} else {
			echoed = time.Time{}
		}
		if echoed.IsZero() || time.Since(echoed) < echoHold || time.Now().Before(readyAt) {
			continue
		}
		if !process() {
			return review
		}
		enterBy := time.Now().Add(time.Second)
		ok, ran := onMain(a, func() bool {
			if !guard() || time.Now().After(enterBy) {
				return false
			}
			term.Send([]byte("\r"))
			l.lastInput = time.Now()
			l.lastSubmit = l.lastInput
			return true
		})
		if !ran || !ok {
			return review
		}
		entered = true
		if p.receipt.Path == "" {
			return nil
		}
		return h.confirmMessage(ctx, id, p)
	}
	return errors.New(T("Pasted but not submitted. Retry to submit it, or review the terminal."))
}

// Only a new record from this run confirms delivery after Enter. An
// ambiguous result leaves the draft on the phone without another PTY write.
func (h phoneHost) confirmMessage(ctx context.Context, id string, p *chatPaste) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		found, err := p.receipt.Find(p.text)
		if err != nil {
			return remote.ErrSubmissionUnconfirmed
		}
		if found {
			same, ran := onMain(h.a, func() bool {
				l := h.a.liveTerminal(id)
				return l == p.live && l.gen == p.gen && l.Detected == p.detected
			})
			if same && ran {
				return nil
			}
			return remote.ErrSubmissionUnconfirmed
		}
		select {
		case <-ctx.Done():
			return remote.ErrSubmissionUnconfirmed
		case <-h.a.ctx.Done():
			return remote.ErrSubmissionUnconfirmed
		case <-tick.C:
		}
	}
}

func (h phoneHost) Diagnostic(id string) string {
	a := h.a
	var l *liveSession
	var p chatPaste
	ok, ran := onMain(a, func() bool {
		l = a.liveTerminal(id)
		if l == nil || l.Lost {
			return false
		}
		p = chatPaste{gen: l.gen, detected: l.Detected, input: l.lastInput}
		return true
	})
	if !ran || !ok {
		return ""
	}
	diagnostic := parseChatTerminalError(p.detected.Name, l.Term.Text())
	text, _ := onMain(a, func() string {
		if a.liveTerminal(id) != l || l.Lost || l.gen != p.gen || l.Detected != p.detected || l.lastInput != p.input {
			return ""
		}
		l.phoneError.observe(diagnostic, p.input, p.detected, p.gen)
		return l.phoneError.shown.text
	})
	return text
}
