package desktop

import (
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

const chatChoice = "Which implementation should I use?\r\n\r\n❯ 1. Keep the existing CLI\r\n  2. Build a new transport\r\n\r\nEnter to select · Esc to cancel"

func TestChatQuestionChoiceAndDuplicate(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 2)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 2)
	v.draft = "Keep my unsent message"
	a.live[id].Term.Feed([]byte("\x1b[2J\x1b[H" + chatChoice))
	a.live[id].Status = agentStatus{State: "blocked", Kind: "question"}
	waitUI(t, tt, func() bool { return v.question != nil })
	fp := v.question.FP
	if a.sendChat(id, v, "ordinary message") {
		t.Fatal("composer sent into menu")
	}
	click(t, tt, "Build a new transport")
	waitUI(t, tt, func() bool { return !v.sending && v.questionSent == fp })
	waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.Len() > 0 })
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != "\x1b[B\r" || v.draft != "Keep my unsent message" {
		t.Fatalf("answer=%q draft=%q", got, v.draft)
	}
	if a.answerChatQuestion(id, v, fp, "2") {
		t.Fatal("duplicate answer allowed")
	}
	v.questionSentAt = time.Now().Add(-5 * time.Second)
	v.questionAfter = time.Time{}
	waitUI(t, tt, func() bool { return v.questionSent == "" && v.questionErr != "" })
	a.live[id].Term.Feed([]byte("\x1b[2J\x1b[HWorking on it"))
	a.live[id].Status = agentStatus{State: "working"}
	waitUI(t, tt, func() bool { return v.question == nil })
}

const chatMulti = "Select capabilities.\r\n› 1. [ ] Readable chat\r\n  2. [x] Message anchors\r\n  3. [ ] Question forms\r\nSpace to toggle • Enter to submit • Esc to cancel"

func TestChatQuestionStaleChecksAndDrafts(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 800)
	v := waitChat(t, a, id, tt, 1)
	term := a.live[id].Term
	term.Feed([]byte("\x1b[2J\x1b[H" + chatMulti))
	v.question = remote.ParseQuestion(term.Text())
	v.questionAfter = time.Now().Add(time.Hour)
	d := v.questionDraft()
	d.Checks[0] = true
	d.Text = "保留草稿"
	first := v.question
	term.Feed([]byte("\x1b[2J\x1b[H" + strings.Replace(chatMulti, "[x] Message anchors", "[ ] Message anchors", 1)))
	if !a.submitChatQuestion(id, v) {
		t.Fatal("submit refused")
	}
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	n := conn.typed.Len()
	conn.mu.Unlock()
	if n != 0 || v.questionErr == "" || v.questionDraft() != d {
		t.Fatal("stale checks submitted or draft discarded")
	}
	v.question = remote.ParseQuestion(strings.Replace(chatMulti, "Select capabilities.", "Another question.", 1))
	second := v.questionDraft()
	second.Text = "second draft"
	v.question = first
	if v.questionDraft() != d || d.Text != "保留草稿" || !d.Checks[0] {
		t.Fatal("back navigation lost draft")
	}
}

func TestChatQuestionCancellationDuringCheck(t *testing.T) {
	ui.TakeTurn(t)
	for _, action := range []string{"hidden", "terminal", "other input", "exit"} {
		t.Run(action, func(t *testing.T) {
			a, id, conn := chatFixture(t, 1)
			tt := newTester(t, a.view, 1100, 800)
			v := waitChat(t, a, id, tt, 1)
			a.live[id].Term.Feed([]byte("\x1b[2J\x1b[H" + chatMulti))
			v.question = remote.ParseQuestion(a.live[id].Term.Text())
			v.questionAfter = time.Now().Add(time.Hour)
			v.questionDraft().Checks[0] = true
			entered, release := make(chan struct{}, 1), make(chan struct{})
			a.chatInputCheck = func(agentproc.Agent) bool {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-release
				return true
			}
			if !a.submitChatQuestion(id, v) {
				t.Fatal("refused")
			}
			checking := false
			waitUI(t, tt, func() bool {
				select {
				case <-entered:
					checking = true
				default:
				}
				return checking
			})
			switch action {
			case "hidden":
				v.active = false
			case "terminal":
				v.terminal = true
			case "other input":
				a.live[id].lastInput = time.Now()
			case "exit":
				a.live[id].Detected.PID = 0
			}
			close(release)
			// Keep the explicitly hidden pane hidden while processing posted work.
			if action == "hidden" {
				v.terminal = true
			}
			waitUI(t, tt, func() bool { return !v.sending })
			conn.mu.Lock()
			n := conn.typed.Len()
			conn.mu.Unlock()
			if n != 0 {
				t.Fatal("input after cancellation")
			}
		})
	}
}

func TestChatQuestionTimeoutKeepsAnswer(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 800)
	v := waitChat(t, a, id, tt, 1)
	term := a.live[id].Term
	term.Feed([]byte("\x1b[2J\x1b[H" + chatMulti))
	v.question = remote.ParseQuestion(term.Text())
	v.questionAfter = time.Now().Add(time.Hour)
	d := v.questionDraft()
	d.Checks[0] = true
	v.draft = "conversation draft"
	if !a.submitChatQuestion(id, v) {
		t.Fatal("refused")
	}
	waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.Len() > 0 })
	if a.submitChatQuestion(id, v) {
		t.Fatal("duplicate in flight")
	}
	// No CLI redraw acknowledges Space. It must not press Enter on a timer.
	term.Feed([]byte("\x1b[2J\x1b[H" + chatMulti))
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != " " || v.questionErr == "" || v.questionSent != "" || !d.Checks[0] || v.draft != "conversation draft" {
		t.Fatalf("timeout input=%q error=%q", got, v.questionErr)
	}
}

func TestChatQuestionRejectsStaleAndUsesCurrentCursor(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	term := a.live[id].Term
	term.Feed([]byte("\x1b[2J\x1b[H" + chatChoice))
	v.question = remote.ParseQuestion(term.Text())
	v.questionAfter = time.Now().Add(time.Hour) // isolate the click's fresh check
	fp := v.question.FP
	term.Feed([]byte("\x1b[2J\x1b[H" + strings.ReplaceAll(chatChoice, "Which implementation should I use?", "A different question?")))
	if !a.answerChatQuestion(id, v, fp, "1") {
		t.Fatal("did not check stale answer")
	}
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	n := conn.typed.Len()
	conn.mu.Unlock()
	if n != 0 || v.questionErr == "" || v.question == nil || v.question.FP == fp {
		t.Fatal("answered stale prompt")
	}
	term.Feed([]byte("\x1b[2J\x1b[H" + chatChoice))
	v.question = remote.ParseQuestion(term.Text())
	moved := strings.ReplaceAll(strings.ReplaceAll(chatChoice, "❯ 1.", "  1."), "  2.", "❯ 2.")
	term.Feed([]byte("\x1b[2J\x1b[H" + moved))
	a.answerChatQuestion(id, v, fp, "1")
	waitUI(t, tt, func() bool { return !v.sending })
	waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.Len() > 0 })
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != "\x1b[A\r" {
		t.Fatalf("used stale cursor %q", got)
	}
}

func TestChatQuestionHiddenAndExited(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	v.question = remote.ParseQuestion(chatChoice)
	if v.question == nil {
		t.Fatal("fixture")
	}
	fp := v.question.FP
	a.live[id].Detected.PID = 0
	if a.answerChatQuestion(id, v, fp, "1") {
		t.Fatal("answered exited process")
	}
	publishFrame(tt)
	if v.question != nil {
		t.Fatal("kept exited question")
	}
	v.terminal = true
	v.questionAfter = time.Time{}
	a.syncChatQuestion(id, v)
	if v.questionReading {
		t.Fatal("hidden view probes terminal")
	}
}

const codeBuddyChoice = "────────────────────────\r\n←  Approach  ✓ Submit  →\r\n\r\nWhich approach?\r\n\r\n❯ 1. Native\r\n  2. Web\r\n  3. Type something\r\n  Submit\r\n\r\n  Chat about this\r\n\r\nEnter to select · ↑/↓ to navigate · Esc to cancel"

func TestChatQuestionCodeBuddy(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	a.live[id].Term.Feed([]byte("\x1b[2J\x1b[H" + codeBuddyChoice))
	waitUI(t, tt, func() bool { return v.question != nil })
	if v.terminal || v.question.Editor != "codebuddy" {
		t.Fatalf("question %+v terminal=%v", v.question, v.terminal)
	}
	v.questionDraft().Choice = 1
	publishFrame(tt)
	click(t, tt, T("Submit answer"))
	waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.Len() > 0 })
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != "\x1b[B\r" {
		t.Fatalf("answer=%q", got)
	}
}

// A screen the chat cannot answer brings the terminal forward, and the chat
// back once the CLI leaves it; after the person returns to the chat it stays.
func TestChatUnshownScreenFollowsTerminal(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	term := a.live[id].Term
	blind := "Which tests?\r\n\r\n☒ 1. Unit\r\n☐ 2. E2E\r\n☐ 3. Type something\r\n  Next\r\n\r\nEnter to select · ↑/↓ to navigate · Esc to cancel"
	term.Feed([]byte("\x1b[2J\x1b[H" + blind))
	waitUI(t, tt, func() bool { return v.terminal })
	if v.question != nil {
		t.Fatalf("blind question shown %+v", v.question)
	}
	term.Feed([]byte("\x1b[2J\x1b[HWorking on it"))
	waitUI(t, tt, func() bool { return !v.terminal })
	term.Feed([]byte("\x1b[2J\x1b[H" + blind))
	waitUI(t, tt, func() bool { return v.terminal })
	v.terminal, v.pickerTerminal = false, false
	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		publishFrame(tt)
		if v.terminal {
			t.Fatal("took the person away from the chat again")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
