package desktop

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agentproc"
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

func (a *App) startChatPaste(id string, v *chatView, text string) bool {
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
		p = &chatPaste{text: text, live: l, gen: l.gen, detected: l.Detected, input: l.lastInput}
	}
	resume := v.paste != nil
	term, root := l.Term, l.ShellPID
	v.sending, v.inputErr = true, ""
	wire := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	go func() {
		guard := func() bool {
			return a.chats[id] == v && a.live[id] == l && l.gen == p.gen && l.Detected == p.detected && l.lastInput == p.input && v.active && !v.terminal && a.chatProcessAvailable(id, v) && v.question == nil && !l.Status.waits()
		}
		alive := func() bool { ok, ran := onMain(a, guard); return ran && ok }
		sent := false
		errText := T("Message pasted but not submitted. Retry to submit it, or review the terminal.")
		defer func() {
			a.post(func() {
				v.sending = false
				if a.chats[id] != v {
					return
				}
				if sent {
					v.paste = nil
					if strings.TrimRight(v.draft, " \t\r\n") == text {
						v.draft = ""
					}
					v.list.ScrollToEnd()
				} else {
					v.inputErr = errText
					v.questionAfter = time.Time{}
				}
			})
		}()
		if !alive() || !a.checkChatProcess(p.detected, root) {
			errText = T("Open the terminal to continue this interaction")
			return
		}
		screen := term.Text()
		if remote.ParseQuestion(screen) != nil || remote.ParsePrompt(screen) != nil {
			errText = T("Open the terminal to continue this interaction")
			return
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
				p.input, v.paste = l.lastInput, p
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
			if remote.ParseQuestion(screen) != nil || remote.ParsePrompt(screen) != nil {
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
			sent = ran && ok
			return
		}
	}()
	return true
}
