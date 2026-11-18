package desktop

import (
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"github.com/egoist/mygo/ui"
)

func TestChatPasteEchoRequiresNewCompleteInput(t *testing.T) {
	for _, c := range []struct {
		screen, before, text string
		want                 bool
	}{
		{"› 中文\nsecond line", "› ", "中文\nsecond line", true},
		{"old message\n› old", "old message\n› ", "old message", false},
		{"old message\n› old message", "old message\n› ", "old message", true},
		{"› [Pasted Content 4000 chars]", "› ", strings.Repeat("字", 4000), true},
		{"› [Pasted Content 3999 chars]", "› ", strings.Repeat("字", 4000), false},
	} {
		if got := chatPasteEcho(c.screen, c.before, c.text); got != c.want {
			t.Fatalf("echo=%v want %v", got, c.want)
		}
	}
}

func TestChatPasteCancelledBeforeEnter(t *testing.T) {
	for _, action := range []string{"input", "terminal", "hidden", "exit"} {
		t.Run(action, func(t *testing.T) {
			a, id, conn := chatFixture(t, 1)
			tt := ui.NewTester(a.view, 1200, 900)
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
			if strings.Contains(got, "\r") || v.draft == "" || v.inputErr == "" {
				t.Fatalf("unsafe submit: %q", got)
			}
		})
	}
}

func TestChatRetrySubmitsWithoutPastingAgain(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "retry the pasted answer"
	checks := 0
	a.chatInputCheck = func(agentproc.Agent) bool { checks++; return checks == 1 }
	a.sendChat(id, v, v.draft)
	waitUI(t, tt, func() bool { return !v.sending })
	if v.paste == nil || v.draft == "" {
		t.Fatal("lost pending paste")
	}
	a.chatInputCheck = func(agentproc.Agent) bool { return true }
	a.sendChat(id, v, v.draft)
	waitUI(t, tt, func() bool { return !v.sending })
	waitUI(t, tt, func() bool {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return strings.HasSuffix(conn.typed.String(), "\r")
	})
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if got != "\x1b[200~retry the pasted answer\x1b[201~\r" || v.paste != nil || v.draft != "" {
		t.Fatalf("retry=%q", got)
	}
}
