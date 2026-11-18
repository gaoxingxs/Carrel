package desktop

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/remote"
)

// A timed-out paste stays pending: retry submits the existing text, instead
// of inserting it twice. Any other input invalidates ownership of the editor.
type chatPaste struct {
	text, before string
	live         *liveSession
	gen          int
	detected     agentproc.Agent
	input        time.Time
	// Records appended after the first paste attempt can confirm the send.
	receipt agents.ChatReceipt
	marked  bool
}

var pastedContent = regexp.MustCompile(`\[Pasted (?:Content|content|text) (\d+) (?:chars|characters)\]`)

func chatPasteEcho(screen, before, text string) bool {
	if screen == before {
		return false
	}
	// Do not scan megabytes of scrollback to acknowledge an input editor.
	screen = screen[max(0, len(screen)-(128<<10)):]
	beforeTail := before[max(0, len(before)-(128<<10)):]
	want := questionEcho(text)
	if want != "" && strings.Count(questionEcho(screen), want) > strings.Count(questionEcho(beforeTail), want) {
		return true
	}
	// Codex folds long pastes into a counted placeholder.
	for _, m := range pastedContent.FindAllStringSubmatch(screen, -1) {
		n, _ := strconv.Atoi(m[1])
		if n == utf8.RuneCountInString(text) && !strings.Contains(before, m[0]) {
			return true
		}
	}
	return false
}

// chatMenu reports a CLI menu or questionnaire on screen. A numbered list in
// the pasted message, shown in the CLI's input box, is not a menu.
func chatMenu(screen, text string) bool {
	if remote.ParseQuestion(screen) != nil {
		return true
	}
	p := remote.ParsePrompt(screen)
	if p == nil {
		return false
	}
	own := questionEcho(text)
	for _, o := range p.Options {
		if !strings.Contains(own, questionEcho(strings.TrimSuffix(o.Label, "…"))) {
			return true
		}
	}
	return false
}

func (a *App) startChatPaste(id string, v *chatView, text, draft string, attachments []string) bool {
	l := a.live[id]
	p := v.paste
	if p != nil && (p.live != l || p.gen != l.gen || p.detected != l.Detected || p.input != l.lastInput) {
		v.inputErr = T("The terminal input changed. Review it before sending again.")
		v.paste = nil
		return false
	}
	if p != nil && p.text != text {
		v.inputErr = T("The previous message is already pasted. Submit it or clear it in the terminal first.")
		return false
	}
	if p == nil {
		p = &chatPaste{text: text, live: l, gen: l.gen, detected: l.Detected, input: l.lastInput, receipt: agents.ChatReceipt{Agent: v.agent, Path: v.path}}
	}
	resume := v.paste != nil
	term, root := l.Term, l.ShellPID
	v.sending, v.inputErr = true, ""
	wire := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	go func() {
		// The view may be rebuilt for a new transcript path mid-send; chatFor
		// carries input state over, so resolve the current view by id.
		sameProcess := func() bool { return a.live[id] == l && l.gen == p.gen && l.Detected == p.detected }
		guard := func() bool {
			cur := a.chats[id]
			return cur != nil && sameProcess() && l.lastInput == p.input && cur.active && !cur.terminal && a.chatProcessAvailable(id, cur) && cur.question == nil && !l.Status.waits()
		}
		alive := func() bool { ok, ran := onMain(a, guard); return ran && ok }
		entered, confirmed := false, false
		openTerminal := T("Open the terminal to continue this interaction")
		errText := T("Message pasted but not submitted. Retry to submit it, or review the terminal.")
		defer func() {
			a.post(func() {
				cur := a.chats[id]
				if cur == nil {
					return
				}
				cur.sending = false
				if entered {
					// Enter consumed the pasted text; never submit it again.
					cur.paste = nil
				}
				switch {
				case confirmed:
					if strings.TrimRight(cur.draft, " \t\r\n") == draft {
						cur.draft = ""
					}
					if slices.Equal(cur.attachments, attachments) {
						cur.attachments = nil
					}
					cur.list.ScrollToEnd()
				case entered && cur.terminal:
					// The user took over in the terminal; it shows the outcome.
				case entered:
					cur.inputPending = true
					cur.inputErr = T("The CLI did not confirm sending. Your draft is saved; review the terminal before retrying.")
				default:
					cur.inputErr = errText
					cur.questionAfter = time.Time{}
					if errText == openTerminal {
						cur.questionUntil = time.Now().Add(3 * time.Second)
					}
				}
			})
		}()
		if !alive() || !a.checkChatProcess(p.detected, root) {
			errText = openTerminal
			return
		}
		screen := term.Text()
		if chatMenu(screen, wire) {
			errText = openTerminal
			return
		}
		if !p.marked {
			// File work stays off the UI thread. A missing transcript is
			// created by the CLI on the first message.
			if info, err := os.Stat(p.receipt.Path); err == nil {
				p.receipt.Offset = info.Size()
			}
			p.marked = true
		}
		if !resume {
			p.before = screen[max(0, len(screen)-(128<<10)):]
			deadline := time.Now().Add(4 * time.Second)
			ok, ran := onMain(a, func() bool {
				if !guard() || time.Now().After(deadline) {
					return false
				}
				term.Send([]byte("\x1b[200~" + wire + "\x1b[201~"))
				l.lastInput = time.Now()
				p.input = l.lastInput
				if cur := a.chats[id]; cur != nil {
					cur.paste = p
				}
				return true
			})
			if !ran || !ok {
				return
			}
		}
		// An accepted PTY write is not a consumed paste. Wait for its echo
		// and an idle interval longer than Codex's 120 ms Enter suppression.
		deadline, since := time.Now().Add(12*time.Second), time.Time{}
		for time.Now().Before(deadline) {
			select {
			case <-a.ctx.Done():
				return
			case <-time.After(60 * time.Millisecond):
			}
			if !alive() {
				return
			}
			screen = term.Text()
			if chatMenu(screen, wire) {
				return
			}
			if !chatPasteEcho(screen, p.before, wire) {
				since = time.Time{}
				continue
			}
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) < 300*time.Millisecond {
				continue
			}
			if !a.checkChatProcess(p.detected, root) {
				return
			}
			dispatchBy := time.Now().Add(time.Second)
			ok, ran := onMain(a, func() bool {
				if !guard() || time.Now().After(dispatchBy) {
					return false
				}
				term.Send([]byte("\r"))
				l.lastInput = time.Now()
				return true
			})
			entered = ran && ok
			break
		}
		if !entered {
			return
		}
		if p.receipt.Path == "" {
			// No transcript is known yet, so there is no receipt to wait for.
			confirmed = true
			return
		}
		confirmed = a.awaitChatReceipt(id, p, sameProcess, wire)
	}()
	return true
}

// A terminal write is not a receipt. Only the CLI's own record of the message
// confirms it, read by the sender so a hidden pane cannot lose it. A working
// CLI may hold a follow-up until its turn ends. Never retry automatically.
func (a *App) awaitChatReceipt(id string, p *chatPaste, sameProcess func() bool, wire string) bool {
	l := p.live
	sent := time.Now()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	type check struct{ ok, working bool }
	for {
		select {
		case <-a.ctx.Done():
			return false
		case <-tick.C:
		}
		if found, _ := p.receipt.Find(wire); found {
			return true
		}
		c, ran := onMain(a, func() check { return check{sameProcess() && a.chats[id] != nil, l.Status.State == "working"} })
		if !ran || !c.ok {
			return false
		}
		if wait := time.Since(sent); wait > 8*time.Second {
			if !c.working || wait > 10*time.Minute {
				return false
			}
			tick.Reset(500 * time.Millisecond)
		}
	}
}
