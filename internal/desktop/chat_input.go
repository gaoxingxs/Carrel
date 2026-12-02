package desktop

import (
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"
	"carrel/internal/agents"
	"carrel/internal/remote"

	"github.com/egoist/mygo/plugins/terminal"
)

// chatOutgoing is a message sent from the composer. It shows above the
// composer until the CLI's transcript records it, so the composer is free
// for the next message at once; messages go to the CLI one at a time.
type chatOutgoing struct {
	key         int
	text, draft string
	attachments []string
	state       outState
	err         string
	// at: when Enter was sent. want: how many of the person's messages the
	// conversation has once it holds this one.
	at          time.Time
	want        int
	historyPath string // transcript in which want identifies this submission
}

type outState int

const (
	outWaiting     outState = iota // behind another message, or the CLI is busy with a prompt
	outSending                     // being pasted and entered
	outEntered                     // Enter sent; the CLI has not recorded it yet
	outRecorded                    // recorded, or queued by the CLI behind its turn
	outUnconfirmed                 // entered, but the CLI never recorded it
	outFailed                      // not entered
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

var (
	// Codex folds a long paste into a counted placeholder; Claude Code into
	// a numbered one.
	pastedContent = regexp.MustCompile(`\[Pasted (?:Content|content|text) (\d+) (?:chars|characters)\]`)
	pastedText    = regexp.MustCompile(`\[Pasted text #\d+(?: \+\d+ lines?)?\]`)
)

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
	fresh := func(m string) int { return strings.Count(screen, m) - strings.Count(beforeTail, m) }
	seen := map[string]bool{}
	for _, m := range pastedText.FindAllString(screen, -1) {
		if !seen[m] && fresh(m) > 0 {
			return true
		}
		seen[m] = true
	}
	// Codex on Windows reads a paste as key events and counts two more per
	// line break; a pause in the burst splits it into several placeholders.
	runes, breaks := utf8.RuneCountInString(text), strings.Count(text, "\n")
	total := 0
	for _, m := range pastedContent.FindAllStringSubmatch(screen, -1) {
		if seen[m[0]] {
			continue
		}
		seen[m[0]] = true
		if k := fresh(m[0]); k > 0 {
			n, _ := strconv.Atoi(m[1])
			total += n * k
		}
	}
	return total >= runes && total <= runes+2*breaks+8
}

// chatPayload is a message as the CLI's input reads it: a bracketed paste
// with CR line breaks, as a terminal's own paste sends, since a raw LF can
// submit in a ConPTY TUI. Codex on Windows reads console input records,
// not paste frames, so a break there is Alt+Enter, its newline key.
func chatPayload(agent, wire string) string {
	if a := agentregistry.Get(agent); a != nil && a.Input != nil && a.Input.Payload != nil {
		return a.Input.Payload(runtime.GOOS, wire)
	}
	return format.Paste(runtime.GOOS, wire)
}

// chatSettle is how long a paste takes to reach the CLI before Enter can
// follow it: ConPTY takes in about 64 bytes a millisecond, and a TUI
// reading key events (Codex on Windows) about 3 ms a character.
func chatSettle(agent, payload string) time.Duration {
	if a := agentregistry.Get(agent); a != nil && a.Input != nil && a.Input.Settle != nil {
		return a.Input.Settle(runtime.GOOS, payload)
	}
	return format.Settle(runtime.GOOS, payload)
}

// chatMenu reports a CLI menu or questionnaire on screen. A numbered list in
// the pasted message, shown in the CLI's input box, is not a menu.
func chatMenu(screen, text string) bool {
	if parseChatQuestion(screen) != nil {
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

// pumpChat starts the first waiting message, unless one is on its way or
// an earlier one failed: messages reach the CLI in the order sent.
func (a *App) pumpChat(id string, v *chatView) {
	if v.sending {
		return
	}
	for _, o := range v.outbox {
		switch o.state {
		case outFailed, outSending:
			return
		case outWaiting:
			if a.canChatDeliver(id, v) {
				a.deliverChat(id, v, o)
			}
			return
		}
	}
}

// settleOutbox drops the messages the conversation now shows. A message the
// CLI queued and then merged with another leaves once its turn is over.
func (v *chatView) settleOutbox() {
	v.outbox = slices.DeleteFunc(v.outbox, func(o *chatOutgoing) bool {
		switch o.state {
		case outEntered, outRecorded, outUnconfirmed:
			return len(v.users) >= o.want || o.state == outRecorded && !v.working && time.Since(o.at) > 4*time.Second
		}
		return false
	})
}

// entered marks o as sent to the CLI: the conversation holds it once it has
// one more of the person's messages than now, after those before it.
func (v *chatView) entered(o *chatOutgoing) {
	o.historyPath = v.path
	if chatCommand(o.text) {
		// A command adds none of the person's messages: entered, it is
		// done, and counts for none after it.
		o.state, o.at, o.want = outEntered, time.Now(), 0
		v.commandWaiting = true
		return
	}
	want := len(v.users)
	for _, p := range v.outbox {
		if p == o {
			break
		}
		if p.want > 0 {
			want = max(want, p.want)
		}
	}
	o.state, o.at, o.want = outEntered, time.Now(), want+1
}

func (v *chatView) outgoing(o *chatOutgoing) bool { return slices.Contains(v.outbox, o) }

// retryChat sends a failed message again; editChat returns it to the
// composer.
func (a *App) retryChat(id string, v *chatView, o *chatOutgoing) {
	o.state, o.err = outWaiting, ""
	a.pumpChat(id, v)
}

func (a *App) editChat(v *chatView, o *chatOutgoing) {
	v.outbox = slices.DeleteFunc(v.outbox, func(p *chatOutgoing) bool { return p == o })
	if strings.TrimSpace(v.draft) == "" {
		v.draft = o.draft
	} else if o.draft != "" {
		v.draft = strings.TrimRight(v.draft, " \n") + "\n" + o.draft
	}
	v.attachFiles(o.attachments)
}

func (a *App) deliverChat(id string, v *chatView, o *chatOutgoing) {
	l := a.live[id]
	text := o.text
	p := v.paste
	if p != nil && (p.live != l || p.gen != l.gen || p.detected != l.Detected || p.input != l.lastInput) {
		// The terminal was used since: what its input holds is the person's.
		v.paste, p = nil, nil
	}
	if p != nil && p.text != text {
		o.state, o.err = outFailed, T("Another message is still in the CLI's input. Submit or clear it in the terminal.")
		return
	}
	if p == nil {
		p = &chatPaste{text: text, live: l, gen: l.gen, detected: l.Detected, input: l.lastInput, receipt: agents.ChatReceipt{Agent: v.agent, Path: v.path}}
	}
	resume := v.paste != nil
	term, root := l.Term, l.ShellPID
	v.sending, v.inputErr, o.state, o.err = true, "", outSending, ""
	wire := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	payload := chatPayload(p.detected.Name, wire)
	settle := chatSettle(p.detected.Name, payload)
	go func() {
		// The view may be rebuilt for a new transcript path mid-send; chatFor
		// carries input state over, so resolve the current view by id.
		sameProcess := func() bool { return a.live[id] == l && l.gen == p.gen && l.Detected == p.detected }
		guard := func() bool {
			cur := a.chats[id]
			return cur != nil && sameProcess() && l.lastInput == p.input && cur.active && !cur.terminal && a.chatProcessAvailable(id, cur) && cur.question == nil && l.Status.State != "blocked" && cur.outgoing(o)
		}
		alive := func() bool { ok, ran := onMain(a, guard); return ran && ok }
		entered := false
		openTerminal := T("Open the terminal to continue this interaction")
		errText := T("Pasted but not submitted. Retry to submit it, or review the terminal.")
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
					if cur.outgoing(o) {
						cur.entered(o)
					}
				} else if o.state == outSending {
					if l.lastInput != p.input && errText != openTerminal {
						// Someone typed in the terminal, perhaps sending it
						// there: the next try pastes anew, once reviewed.
						cur.paste = nil
						errText = T("The terminal input changed. Review it before sending again.")
					}
					o.state, o.err = outFailed, errText
					if errText == openTerminal {
						cur.questionAfter, cur.questionUntil = time.Time{}, time.Now().Add(3*time.Second)
					}
				}
				a.pumpChat(id, cur)
			})
			if entered {
				a.confirmChat(id, p, o, sameProcess, wire)
			}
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
			if err := p.receipt.Mark(); err != nil {
				errText = err.Error()
				return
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
				term.Send([]byte(payload))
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
		// An accepted PTY write is not a consumed paste. Enter goes in its own
		// write once the paste shows in the CLI's input for 300 ms, longer
		// than Codex's 120 ms Enter suppression, or, when the CLI shows it in
		// a way not recognized, once the screen changed and the paste had
		// time to land.
		start, echoed := time.Now(), time.Time{}
		changed := resume
		for time.Since(start) < settle+12*time.Second {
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
				errText = openTerminal
				return
			}
			tail := screen[max(0, len(screen)-(128<<10)):]
			changed = changed || tail != p.before
			if chatPasteEcho(screen, p.before, wire) {
				if echoed.IsZero() {
					echoed = time.Now()
				}
			} else {
				echoed = time.Time{}
			}
			ready := !echoed.IsZero() && time.Since(echoed) >= 300*time.Millisecond || changed && time.Since(start) >= settle
			if !ready {
				continue
			}
			if !a.checkChatProcess(p.detected, root) {
				errText = openTerminal
				return
			}
			dispatchBy := time.Now().Add(time.Second)
			ok, ran := onMain(a, func() bool {
				if !guard() || time.Now().After(dispatchBy) {
					return false
				}
				term.Send([]byte("\r"))
				l.lastInput = time.Now()
				l.lastSubmit = l.lastInput
				return true
			})
			entered = ran && ok
			return
		}
	}()
}

// confirmChat waits for the CLI's own record of an entered message and
// marks it recorded, or unconfirmed. It never retries, and never holds the
// composer: the next message can go while this one waits.
func (a *App) confirmChat(id string, p *chatPaste, o *chatOutgoing, sameProcess func() bool, wire string) {
	confirmed := true
	// A command (/compact) is the CLI's, not a message the transcript
	// records as the person's: once entered, it is sent.
	command := chatCommand(wire)
	if p.receipt.Path != "" && !command {
		confirmed = a.awaitChatReceipt(id, p, sameProcess, wire)
	}
	a.post(func() {
		if cur := a.chats[id]; cur != nil && cur.outgoing(o) && o.state == outEntered {
			o.state = outUnconfirmed
			if confirmed {
				o.state = outRecorded
			}
		}
	})
	if command {
		a.followCommand(id, p.live, sameProcess)
	}
}

// followCommand waits for the command's interaction before releasing queued
// messages. Known pickers stay in Chat; other screens and terminal-only output
// remain accessible in the original terminal.
func (a *App) followCommand(id string, l *liveSession, sameProcess func() bool) {
	defer a.post(func() {
		if v := a.chats[id]; v != nil {
			v.commandWaiting = false
			v.questionAfter = time.Time{}
			a.syncChatQuestion(id, v)
		}
	})
	term := l.Term
	if term == nil {
		return
	}
	for start := time.Now(); ; {
		if !a.wait(150 * time.Millisecond) {
			return
		}
		screen := term.Text()
		if q := parseChatQuestion(screen); q != nil && !q.Blind {
			a.post(func() {
				if v := a.chats[id]; v != nil && sameProcess() && v.active && !v.terminal {
					v.question = q
				}
			})
			return // the chat shows it as a question
		}
		if unshownScreen(screen) {
			break
		}
		if time.Since(start) > 3*time.Second {
			// Commands such as /help or /status may print only to the
			// terminal, without a transcript message or an Escape footer.
			// Show their real output instead of silently losing the result.
			break
		}
	}
	opened, ran := onMain(a, func() bool {
		v := a.chats[id]
		if v == nil || !sameProcess() || v.terminal || !v.active || v.question != nil || v.working {
			return false
		}
		v.terminal, v.pickerTerminal = true, true
		return true
	})
	if ran && opened {
		a.followScreen(id, term, sameProcess)
	}
}

// unshownScreen: the CLI shows a screen of its own the chat cannot answer.
func unshownScreen(screen string) bool {
	if q := parseChatQuestion(screen); q != nil {
		return q.Blind
	}
	return cliScreen(screen)
}

func (a *App) wait(d time.Duration) bool {
	select {
	case <-a.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// followScreen keeps the terminal a screen brought forward in front until
// the CLI leaves it, then brings the chat back, unless the person changed
// the view meanwhile.
func (a *App) followScreen(id string, term *terminal.Terminal, sameProcess func() bool) {
	wait := a.wait
	for gone := 0; gone < 2; {
		if !wait(300 * time.Millisecond) {
			return
		}
		still, ran := onMain(a, func() bool {
			v := a.chats[id]
			return v != nil && v.pickerTerminal && v.terminal && sameProcess()
		})
		if !ran || !still {
			return
		}
		if unshownScreen(term.Text()) {
			gone = 0
		} else {
			gone++
		}
	}
	a.post(func() {
		if v := a.chats[id]; v != nil && v.pickerTerminal && v.terminal && sameProcess() {
			v.terminal, v.pickerTerminal = false, false
		}
	})
}

// cliScreen reports a screen of the CLI's own at the foot of the terminal:
// a picker or a panel, which says how to leave it with Escape ("Esc to
// cancel", "esc back"). A turn at work ("esc to interrupt") is not one.
func cliScreen(screen string) bool {
	lines := strings.Split(strings.ReplaceAll(screen[max(0, len(screen)-4096):], "\r", ""), "\n")
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < 3; i-- {
		l := strings.ToLower(strings.TrimSpace(lines[i]))
		if l == "" {
			continue
		}
		seen++
		at := strings.Index(l, "esc")
		if at < 0 || strings.Contains(l, "interrupt") {
			continue
		}
		after := l[at:]
		for _, w := range []string{"cancel", "back", "exit", "close", "dismiss", "go back"} {
			if strings.Contains(after, w) {
				return true
			}
		}
	}
	return false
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

// chatCommand: the message is a command of the CLI's, a slash and a name
// on its first line.
func chatCommand(text string) bool {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") || len(text) < 2 {
		return false
	}
	name, _, _ := strings.Cut(text[1:], " ")
	name, _, _ = strings.Cut(name, "\n")
	return name != "" && !strings.ContainsAny(name, `/\.`)
}
