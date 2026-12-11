package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carrel/internal/remote"
)

type chatQuestionDraft struct {
	used   uint64
	Choice int
	Checks []bool
	Text   string
	Notes  bool
	Fields []string
}

func (v *chatView) questionDraft() *chatQuestionDraft {
	q := v.question
	if v.questionDrafts == nil {
		v.questionDrafts = map[string]*chatQuestionDraft{}
	}
	if d := v.questionDrafts[q.FP]; d != nil {
		v.clock++
		d.used = v.clock
		return d
	}
	// Questionnaire drafts are independent of the conversation composer.
	if len(v.questionDrafts) >= 32 {
		oldest := ""
		var used uint64
		for fp, d := range v.questionDrafts {
			if oldest == "" || d.used < used {
				oldest, used = fp, d.used
			}
		}
		delete(v.questionDrafts, oldest)
	}
	d := &chatQuestionDraft{Choice: -1, Checks: slices.Clone(q.Checked), Text: q.Input, Notes: q.InputActive && q.Notes}
	v.clock++
	d.used = v.clock
	if !q.InputActive {
		d.Text = q.CustomValue
	}
	if q.InputActive {
		d.Choice = q.Selected
	}
	for _, f := range q.Fields {
		d.Fields = append(d.Fields, f.Value)
	}
	v.questionDrafts[q.FP] = d
	return d
}

// At most one worker reads a visible terminal. An action owns input and
// polling until it completes or cancels; idle panes need fewer reads.
func (a *App) syncChatQuestion(id string, v *chatView) {
	if !v.active || v.terminal {
		return
	}
	if !a.chatProcessAvailable(id, v) {
		v.question, v.questionSent = nil, ""
		v.cliError = chatErrorState{}
		return
	}
	l := a.live[id]
	if v.questionReading || v.sending || v.commandWaiting || time.Now().Before(v.questionAfter) {
		return
	}
	v.questionReading = true
	interval := 1200 * time.Millisecond
	if v.question != nil || v.unshown > 0 || l.Status.waits() || time.Now().Before(v.questionUntil) {
		interval = 500 * time.Millisecond
	}
	v.questionAfter = time.Now().Add(interval)
	term, gen, detected, input := l.Term, l.gen, l.Detected, l.lastInput
	go func() {
		text := term.Text()
		cliError := parseChatTerminalError(detected.Name, text)
		q := parseChatQuestion(text)
		prompt := remote.ParseAnyPrompt(text)
		unshown := q == nil && cliScreen(text) || q != nil && q.Blind
		if unshown {
			q = nil
		}
		a.post(func() {
			v.questionReading = false
			if a.chats[id] != v || a.live[id] != l || l.gen != gen || l.Detected != detected || !v.active || v.terminal || v.sending {
				return
			}
			if l.lastInput == input {
				v.cliError.observe(cliError, input, detected, gen)
				v.question = q
				a.observeQuestion(id, l, q != nil || prompt != nil || unshown)
				a.phoneObservedQuestion(id, l, q, prompt)
				if q == nil || q.FP != v.questionSent || v.questionNavigationState != "" && q.State != v.questionNavigationState {
					v.questionSent = ""
					v.questionNavigationState = ""
				} else if !v.questionSentAt.IsZero() && time.Since(v.questionSentAt) > 4*time.Second {
					// Enter can be consumed by a CLI paste burst. Never remain
					// disabled forever or blindly send a second confirmation.
					v.questionSent, v.questionNavigationState = "", ""
					v.questionErr = T("The CLI did not confirm the change. Your answer is saved; review and retry.")
				}
				if q != nil {
					v.inputErr = ""
				}
				a.showUnshown(id, v, l, unshown)
			}
			time.AfterFunc(time.Until(v.questionAfter), func() {
				a.post(func() {
					if a.chats[id] == v && v.active {
						a.syncChatQuestion(id, v)
					}
				})
			})
		})
	}()
}

// showUnshown brings the terminal in front when the CLI waits on a screen
// the chat cannot answer, seen on two reads in a row, and the chat back
// once the CLI leaves it. Once the person returns to the chat while the
// screen stays, it stays with them.
func (a *App) showUnshown(id string, v *chatView, l *liveSession, unshown bool) {
	if !unshown {
		v.unshown, v.unshownBack = 0, false
		return
	}
	if v.unshown++; v.unshown < 2 || v.unshownBack || l.Term == nil {
		return
	}
	v.unshownBack = true
	v.terminal, v.pickerTerminal = true, true
	gen, detected, term := l.gen, l.Detected, l.Term
	go a.followScreen(id, term, func() bool { return a.live[id] == l && l.gen == gen && l.Detected == detected })
}

type chatQuestionAnswer = remote.QuestionAnswer

func (a *App) answerChatQuestion(id string, v *chatView, fp, key string) bool {
	if v.question == nil || v.question.FP != fp {
		return false
	}
	for i, o := range v.question.Options {
		if o.Key == key && len(v.question.Keys(key)) > 0 {
			return a.runChatQuestion(id, v, chatQuestionAnswer{Choice: i})
		}
	}
	return false
}

func (a *App) submitChatQuestion(id string, v *chatView) bool {
	if v.question == nil {
		return false
	}
	d := v.questionDraft()
	return a.runChatQuestion(id, v, chatQuestionAnswer{Choice: d.Choice, Checks: slices.Clone(d.Checks), Text: d.Text, Notes: d.Notes, Fields: slices.Clone(d.Fields)})
}

func validQuestionText(s string) bool {
	return len(s) <= 64<<10 && !strings.ContainsFunc(s, func(r rune) bool { return r < 32 && r != '\n' && r != '\t' || r == 127 })
}

// Screen text loses indentation/trailing whitespace and gains line wraps. The
// original answer is pasted unchanged; compare visible glyphs for its echo.
func questionEcho(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// Each exchange checks process identity, the latest screen and other input,
// then waits for the CLI to show the expected state before sending more keys.
// The worker never mutates UI state; even delayed dispatch is guarded by its
// deadline so a timed-out operation cannot type later.
func (a *App) runChatQuestion(id string, v *chatView, answer chatQuestionAnswer) bool {
	shown := v.question
	if shown == nil || shown.Blind || !v.active || v.terminal || !a.chatProcessAvailable(id, v) || v.sending || v.questionSent == shown.FP {
		return false
	}
	if err := validateQuestionAnswer(shown, answer); err != nil {
		v.questionErr = err.Error()
		return false
	}
	l := a.live[id]
	if l.phoneQuestion || l.phoneInput != nil && l.phoneInput.busy {
		return false
	}
	term, gen, detected, root, input := l.Term, l.gen, l.Detected, l.ShellPID, l.lastInput
	v.sending, v.questionErr = true, ""
	go func() {
		guard := func() bool {
			return a.chats[id] == v && a.live[id] == l && l.gen == gen && l.Detected == detected && l.lastInput == input && v.active && !v.terminal && a.chatProcessAvailable(id, v)
		}
		alive := func() bool { ok, ran := onMain(a, guard); return ran && ok }
		write := func(keys []byte) error {
			deadline := time.Now().Add(4 * time.Second)
			sent, ran := onMain(a, func() bool {
				if !guard() || time.Now().After(deadline) {
					return false
				}
				term.Send(keys)
				l.lastInput = time.Now()
				input = l.lastInput
				return true
			})
			if !ran || !sent {
				return errors.New(T("Answer paused because the terminal or input changed. Your draft is saved."))
			}
			return nil
		}
		current, finished, err := executeQuestion(a.ctx, shown, answer, term.Text, func() bool { return a.checkChatProcess(detected, root) }, alive, write)
		a.post(func() {
			v.sending = false
			if a.chats[id] != v || a.live[id] != l || l.gen != gen {
				return
			}
			if finished {
				v.questionSent = shown.FP
				v.questionSentAt = time.Now()
				if answer.Navigate != "" {
					v.questionNavigationState = current.State
				}
			} else if err != nil {
				v.questionErr = err.Error()
				v.question = current
				if current == nil {
					v.inputErr = v.questionErr
				}
			}
			v.questionUntil = time.Now().Add(5 * time.Second)
			v.questionAfter = time.Time{}
			a.syncChatQuestion(id, v)
		})
	}()
	return true
}

// executeQuestion shares the staged CLI interaction between local and remote
// views. Callers own process identity, authorization and main-thread writes.
func executeQuestion(ctx context.Context, shown *remote.Question, answer chatQuestionAnswer, read func() string, process, alive func() bool, write func([]byte) error) (current *remote.Question, finished bool, err error) {
	current = parseChatQuestion(read())
	changed := errors.New(T("The question changed. Review it before answering."))
	unconfirmed := errors.New(T("The CLI did not confirm the change. Your answer is saved; review and retry."))
	stopped := errors.New(T("Answer paused because the terminal or input changed. Your draft is saved."))

	// send requires the exact observed state; a changed cursor is accepted
	// only by the first read, before any staged operation has started.
	send := func(keys []byte) error {
		if !process() {
			return stopped
		}
		fresh := parseChatQuestion(read())
		if fresh == nil || current == nil || fresh.State != current.State {
			current = fresh
			return changed
		}
		return write(keys)
	}
	exchange := func(keys []byte, accept func(*remote.Question) bool) error {
		if err := send(keys); err != nil {
			return err
		}
		deadline, stable := time.Now().Add(4*time.Second), ""
		stableSince := time.Now()
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return stopped
			case <-time.After(60 * time.Millisecond):
			}
			if !alive() {
				return stopped
			}
			next := parseChatQuestion(read())
			if next == nil {
				stable = ""
				continue
			}
			if next.State == stable && time.Since(stableSince) >= 250*time.Millisecond {
				samePicker := shown.Editor == "picker" && next.Editor == "picker" && strings.Split(next.Context, "\n")[0] == strings.Split(shown.Context, "\n")[0]
				if next.FP != shown.FP && !samePicker {
					current = next
					return changed
				}
				if accept(next) {
					current = next
					return nil
				}
			}
			if stable != next.State {
				stable, stableSince = next.State, time.Now()
			}
		}
		current = parseChatQuestion(read())
		return unconfirmed
	}
	move := func(index int) error {
		if current.Selected == index {
			return nil
		}
		if current.Editor == "picker" {
			label := current.Options[index].Label
			return exchange(current.Move(index), func(q *remote.Question) bool { return q.Selected >= 0 && q.Options[q.Selected].Label == label })
		}
		return exchange(current.Move(index), func(q *remote.Question) bool { return q.Selected == index })
	}
	// Paste into an observed editor, then wait for its full text to echo.
	paste := func(want string) error {
		if current.Input == want {
			return nil
		}
		if current.Input != "" {
			if current.Editor == "codebuddy" {
				// Its field is one line, its cursor at the end.
				keys := strings.Repeat("\x7f", utf8.RuneCountInString(current.Input)+1)
				if err := exchange([]byte(keys), func(q *remote.Question) bool { return q.InputActive && q.Input == "" }); err != nil {
					return err
				}
				return exchange([]byte("\x1b[200~"+want+"\x1b[201~"), func(q *remote.Question) bool { return q.InputActive && questionEcho(q.Input) == questionEcho(want) })
			}
			if current.Editor != "codex" && current.Editor != "pi" {
				return errors.New(T("The CLI editor already contains different text. Clear it before replacing the answer."))
			}
			// Codex's default editor moves to the previous line on Ctrl+A
			// at BOL; Ctrl+K removes a line's remainder, then its newline.
			lines := strings.Count(current.Input, "\n") + 2
			keys := strings.Repeat("\x01", lines) + strings.Repeat("\x0b", 2*lines)
			if current.Editor == "pi" {
				keys = strings.Repeat("\x15", 2*lines) + strings.Repeat("\x0b", 2*lines)
			}
			if err := exchange([]byte(keys), func(q *remote.Question) bool { return q.InputActive && q.Input == "" }); err != nil {
				return err
			}
		}
		return exchange([]byte("\x1b[200~"+want+"\x1b[201~"), func(q *remote.Question) bool { return q.InputActive && questionEcho(q.Input) == questionEcho(want) })
	}
	finished = false
	err = func() error {
		if !alive() || !process() {
			return stopped
		}
		if current == nil || current.FP != shown.FP {
			return changed
		}
		if !slices.Equal(current.Checked, shown.Checked) || current.Input != shown.Input || current.CustomValue != shown.CustomValue || !slices.Equal(current.Fields, shown.Fields) {
			return changed
		}
		if answer.Navigate != "" {
			if err := send([]byte(answer.Navigate)); err != nil {
				return err
			}
			finished = true
			return nil
		}
		if len(current.Fields) > 0 {
			for i, want := range answer.Fields {
				for n := 0; current.Field != i && n < len(current.Fields); n++ {
					next := (current.Field + 1) % len(current.Fields)
					if err := exchange([]byte("\t"), func(q *remote.Question) bool { return q.Field == next }); err != nil {
						return err
					}
				}
				if current.Fields[i].Value != want {
					if current.Fields[i].Value != "" {
						if err := exchange([]byte(current.Clear), func(q *remote.Question) bool { return q.Field == i && q.Fields[i].Value == "" }); err != nil {
							return err
						}
					}
					if want != "" {
						if err := exchange([]byte("\x1b[200~"+want+"\x1b[201~"), func(q *remote.Question) bool { return q.Field == i && q.Fields[i].Value == want }); err != nil {
							return err
						}
					}
				}
			}
			for i, want := range answer.Fields {
				if current.Fields[i].Value != want {
					return changed
				}
			}
		} else if current.Multi {
			if current.InputActive {
				if err := exchange([]byte("\x1b"), func(q *remote.Question) bool { return !q.InputActive }); err != nil {
					return err
				}
			}
			custom := -1
			for i, want := range answer.Checks {
				if current.Custom[i] {
					if want {
						custom = i
					} else if current.Checked[i] {
						return errors.New(T("Edit the custom answer before submitting this question."))
					}
					continue
				}
				if current.Checked[i] == want {
					continue
				}
				if err := move(i); err != nil {
					return err
				}
				expected := slices.Clone(current.Checked)
				expected[i] = want
				if err := exchange([]byte(" "), func(q *remote.Question) bool { return slices.Equal(q.Checked, expected) }); err != nil {
					return err
				}
			}
			for i, want := range answer.Checks {
				if !current.Custom[i] && current.Checked[i] != want {
					return changed
				}
			}
			if custom >= 0 {
				if err := move(custom); err != nil {
					return err
				}
				if err := exchange([]byte("\r"), func(q *remote.Question) bool { return q.InputActive }); err != nil {
					return err
				}
				if err := paste(answer.Text); err != nil {
					return err
				}
			} else if current.Custom[current.Selected] {
				for i := range current.Options {
					if !current.Custom[i] {
						if err := move(i); err != nil {
							return err
						}
						break
					}
				}
			}
		} else if len(current.Options) > 0 {
			if current.Editor == "picker" {
				// A scrolled picker can shift its rows while moving. Confirm
				// the requested row before sending the final Enter.
				if err := move(answer.Choice); err != nil {
					return err
				}
				confirm := "\r"
				if current.Clear == "s" {
					confirm = "s"
				}
				if err := send([]byte(confirm)); err != nil {
					return err
				}
				finished = true
				return nil
			}
			custom := current.Custom[answer.Choice]
			if !custom && !answer.Notes && !current.InputActive {
				if err := send(current.Keys(current.Options[answer.Choice].Key)); err != nil {
					return err
				}
				finished = true
				return nil
			}
			// CodeBuddy's field holds the input only while the cursor is
			// on it; arrows leave it, and Escape would cancel the question.
			if current.InputActive && current.Editor != "codebuddy" && (current.Input != answer.Text || current.Selected != answer.Choice || !custom && !answer.Notes) {
				// Leave the editor before moving the option cursor. Reentry
				// and paste independently check any retained editor content.
				if current.Notes {
					if err := exchange([]byte("\t"), func(q *remote.Question) bool { return !q.InputActive }); err != nil {
						return err
					}
				} else {
					if err := exchange([]byte("\x1b"), func(q *remote.Question) bool { return !q.InputActive }); err != nil {
						return err
					}
				}
			}
			if err := move(answer.Choice); err != nil {
				return err
			}
			if custom || answer.Notes || current.InputActive {
				if !current.InputActive {
					key := "\r"
					if !custom {
						if !current.Notes {
							return changed
						}
						key = "\t"
					}
					if err := exchange([]byte(key), func(q *remote.Question) bool { return q.InputActive }); err != nil {
						return err
					}
				}
				if err := paste(answer.Text); err != nil {
					return err
				}
			}
		} else if current.InputActive {
			if err := paste(answer.Text); err != nil {
				return err
			}
		}
		if err := send([]byte("\r")); err != nil {
			return err
		}
		finished = true
		return nil
	}()
	return
}

func validateQuestionAnswer(shown *remote.Question, answer chatQuestionAnswer) error {
	if shown == nil || shown.Blind {
		return errors.New(T("The question changed. Review it before answering."))
	}
	if !validQuestionText(answer.Text) {
		return errors.New(T("The answer is too long or contains terminal control characters"))
	}
	if shown.Editor == "codebuddy" && strings.ContainsAny(answer.Text, "\n\t") {
		return errors.New(T("Use a single line for this answer"))
	}
	for _, f := range answer.Fields {
		if !validQuestionText(f) || strings.ContainsAny(f, "\n\t") {
			return errors.New(T("Use a single line for each field"))
		}
	}
	pickerKey := shown.Editor == "picker" && (answer.Navigate == shown.Clear && shown.Clear != "" || strings.Contains(shown.Context, "←/→") && (answer.Navigate == "\x1b[D" || answer.Navigate == "\x1b[C"))
	if answer.Navigate != "" && answer.Navigate != shown.Previous && answer.Navigate != shown.Next && !(answer.Navigate == "\x1b" && shown.Cancel) && !pickerKey {
		return errors.New(T("The question changed. Review it before answering."))
	}
	if answer.Navigate == "" {
		if shown.Multi {
			if len(answer.Checks) != len(shown.Options) {
				return errors.New(T("The question changed. Review it before answering."))
			}
		} else if len(shown.Options) > 0 && (answer.Choice < 0 || answer.Choice >= len(shown.Options)) {
			return errors.New(T("The question changed. Review it before answering."))
		}
		if len(answer.Fields) != len(shown.Fields) {
			return errors.New(T("The question changed. Review it before answering."))
		}
	}
	return nil
}
