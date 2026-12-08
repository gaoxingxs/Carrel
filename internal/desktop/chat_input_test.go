package desktop

import (
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"github.com/egoist/mygo/ui"
)

func TestChatPasteEchoRequiresNewCompleteInput(t *testing.T) {
	ui.TakeTurn(t)
	for _, c := range []struct {
		screen, before, text string
		want                 bool
	}{
		{"› 中文\nsecond line", "› ", "中文\nsecond line", true},
		{"old message\n› old", "old message\n› ", "old message", false},
		{"old message\n› old message", "old message\n› ", "old message", true},
		{"› [Pasted Content 4000 chars]", "› ", strings.Repeat("字", 4000), true},
		{"› [Pasted Content 3999 chars]", "› ", strings.Repeat("字", 4000), false},
		// Codex on Windows counts two more per line break.
		{"› [Pasted Content 4004 chars]", "› ", strings.Repeat("字", 3998) + "\n\n", true},
		// Claude Code folds a long or multi-line paste.
		{"> [Pasted text #1 +3 lines]", "> ", "one\ntwo\nthree\nfour", true},
		{"[Pasted text #1 +3 lines]\n> [Pasted text #1 +3 lines]", "[Pasted text #1 +3 lines]\n> ", "one\ntwo\nthree\nfour", true},
		{"[Pasted text #1 +3 lines]\n> ", "[Pasted text #1 +3 lines]\n> ", "one\ntwo\nthree\nfour", false},
	} {
		if got := chatPasteEcho(c.screen, c.before, c.text); got != c.want {
			t.Fatalf("echo=%v want %v", got, c.want)
		}
	}
}

func TestChatPasteCancelledBeforeEnter(t *testing.T) {
	ui.TakeTurn(t)
	for _, action := range []string{"input", "terminal", "hidden", "exit"} {
		t.Run(action, func(t *testing.T) {
			a, id, conn := chatFixture(t, 1)
			tt := newTester(t, a.view, 1200, 900)
			v := waitChat(t, a, id, tt, 1)
			v.draft = "keep this answer"
			a.sendChat(id, v, v.draft)
			waitUI(t, tt, func() bool { return v.paste != nil })
			switch action {
			case "input":
				a.live[id].lastInput = time.Now()
			case "terminal":
				v.terminal = true
			case "hidden":
				a.overview = true
			case "exit":
				a.live[id].Detected.PID = 0
			}
			waitUI(t, tt, func() bool { return !v.sending })
			conn.mu.Lock()
			got := conn.typed.String()
			conn.mu.Unlock()
			if o := v.outbox[0]; strings.Contains(got, "\r") || o.state != outFailed || o.err == "" {
				t.Fatalf("unsafe submit: %q", got)
			}
		})
	}
}

func TestChatRetrySubmitsWithoutPastingAgain(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "retry the pasted answer"
	checks := 0
	a.chatInputCheck = func(agentproc.Agent) bool { checks++; return checks == 1 }
	a.sendChat(id, v, v.draft)
	waitUI(t, tt, func() bool { return !v.sending })
	if v.paste == nil || len(v.outbox) != 1 || v.outbox[0].state != outFailed {
		t.Fatal("lost pending paste")
	}
	a.chatInputCheck = func(agentproc.Agent) bool { return true }
	a.retryChat(id, v, v.outbox[0])
	waitUI(t, tt, func() bool { return !v.sending })
	waitUI(t, tt, func() bool {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return strings.HasSuffix(conn.typed.String(), "\r")
	})
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != "\x1b[200~retry the pasted answer\x1b[201~\r" || v.paste != nil {
		t.Fatalf("retry=%q", got)
	}
}
