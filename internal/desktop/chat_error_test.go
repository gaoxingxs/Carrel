package desktop

import (
	"os"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"
	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
)

const capacityError = "Selected model is at capacity. Please try a different model."

func TestChatTerminalErrorLayouts(t *testing.T) {
	ui.TakeTurn(t)
	for _, tc := range []struct{ agent, screen, want string }{
		{"Codex", "■ " + capacityError + "\n\n›\n? for shortcuts", capacityError},
		{"Codex", "■ " + capacityError + "\n\n›\n  gpt-5 · 99% context left", capacityError},
		{"Codex", "■ Request failed\n  status 429\n  retry after 10 seconds\n\n› Ask Codex\n? for shortcuts", "Request failed\nstatus 429\nretry after 10 seconds"},
		{"Claude Code", "❯ hello\n  ⎿ API Error: 529 overloaded\n\n❯", "API Error: 529 overloaded"},
		{"Pi", "Error: 401 invalid key\n\n>\n? for help", "Error: 401 invalid key"},
		{"CodeBuddy Code", "✕ Error: Request failed\n\n> ", "Error: Request failed"},
		{"Codex", "■ old error\n› retry\n• Answer is ready\n›", ""},
		{"Codex", "› ■ copied error example\n• That is an example", ""},
		{"Codex", "• Example:\n```\n■ not a CLI error\n```\n›", ""},
		{"Claude Code", "● Bash(go test ./...)\n  ⎿ Error: Exit code 1\n❯", ""},
		{"Pi", "> Error: copied prompt\nThe word error is ordinary text.", ""},
		{"Pi", "Error: compiler failed", ""},
		{"CodeBuddy Code", "Tool output:\n  └ Error: compiler failed", ""},
		{"OpenCode", "Error: unknown layout", ""},
	} {
		got := parseChatTerminalError(tc.agent, tc.screen)
		if got.text != tc.want {
			t.Errorf("%s: got %q want %q", tc.agent, got.text, tc.want)
		}
	}
	if got := parseChatTerminalError("Codex", "■ old\n"+strings.Repeat("ordinary line\n", 101)); got.text != "" {
		t.Fatal("read old scrollback", got)
	}
	got := parseChatTerminalError("Codex", "■ "+strings.Repeat("超长错误", 4000))
	if len(got.text) > 4099 {
		t.Fatal("unbounded diagnostic")
	}
}

func TestChatTerminalErrorLifecycle(t *testing.T) {
	ui.TakeTurn(t)
	var state chatErrorState
	agent := agentproc.Agent{Name: "Codex", PID: 42}
	input := time.Now()
	err := parseChatTerminalError("Codex", "■ "+capacityError)
	state.observe(err, input, agent, 1)
	if state.shown.text != capacityError {
		t.Fatal("error not shown")
	}
	state.observe(err, input.Add(time.Second), agent, 1)
	state.observe(err, input.Add(2*time.Second), agent, 1)
	if state.shown.text != "" {
		t.Fatal("old error returned during staged input")
	}
	next := parseChatTerminalError("Codex", "› retry\n■ "+capacityError)
	state.observe(next, input.Add(2*time.Second), agent, 1)
	if state.shown.text != capacityError {
		t.Fatal("equal error on new turn lost")
	}
	state.observe(chatTerminalError{}, input, agent, 2)
	if state.shown.text != "" {
		t.Fatal("old process error survived")
	}
}

func TestChatTerminalErrorClearsOnTranscriptProgress(t *testing.T) {
	ui.TakeTurn(t)
	agent := agentproc.Agent{Name: "Codex", PID: 42}
	diagnostic := parseChatTerminalError(agent.Name, "■ "+capacityError)
	v := &chatView{loading: true}
	v.reset(1)
	v.cliError.observe(diagnostic, time.Time{}, agent, 1)
	v.append([]agents.ChatRef{{ID: "old", Kind: "agent"}})
	if v.cliError.shown.text == "" {
		t.Fatal("initial history load dismissed current terminal failure")
	}
	v.loading = false
	v.append([]agents.ChatRef{{ID: "retry", Kind: "agent"}})
	v.cliError.observe(diagnostic, time.Time{}, agent, 1)
	if v.cliError.shown.text != "" {
		t.Fatal("old terminal failure returned after new reply")
	}
	v.cliError.observe(chatTerminalError{}, time.Time{}, agent, 1)
	v.cliError.observe(diagnostic, time.Time{}, agent, 1)
	if v.cliError.shown.text != capacityError {
		t.Fatal("new failure after screen recovery was hidden")
	}
}

func TestChatTerminalErrorSurvivesBatchedHistoryLoad(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 600)
	v := a.chatFor(id)
	l := a.live[id]
	// Freeze the screen probe to isolate transcript loading in several
	// 512-record batches while a current diagnostic is already visible.
	v.questionAfter = time.Now().Add(time.Hour)
	v.cliError.observe(parseChatTerminalError("Claude Code", "API Error: provider unavailable"), l.lastInput, l.Detected, l.gen)
	tt := newTester(t, a.view, 1100, 800)
	waitUI(t, tt, func() bool { return !v.loading && len(v.users) == 600 })
	if !tt.HasText("API Error: provider unavailable") {
		t.Fatal("old history hid current terminal failure")
	}
}

func TestChatTerminalErrorsVisibleAcrossProviders(t *testing.T) {
	ui.TakeTurn(t)
	for _, d := range agentDefs {
		if !agents.HasConversation(d.Name) || !agentregistry.Get(d.Name).Capabilities().Diagnostics {
			continue
		}
		t.Run(d.Name, func(t *testing.T) {
			a, id, conn, tt, v := keyboardFixture(t, d.Name, "hello")
			errorText, mark := "Error: provider unavailable", ""
			switch d.Name {
			case "Codex":
				errorText, mark = capacityError, "■ "
			case "Claude Code":
				errorText, mark = "API Error: provider unavailable", "⎿ "
			case "CodeBuddy Code":
				mark = "✕ "
			}
			l := a.live[id]
			l.Status.State = "working"
			v.terminal = true
			publishFrame(tt)
			conn.out <- []byte("\x1b[2J\x1b[H" + mark + errorText + "\r\n\r\n> ")
			waitUI(t, tt, func() bool { return strings.Contains(l.Term.Text(), errorText) })
			v.terminal = false
			publishFrame(tt)
			waitUI(t, tt, func() bool { return tt.HasText(errorText) })
			if v.working || len(v.refs) != 1 {
				t.Fatal("error kept working indicator or fabricated transcript")
			}
			if d.Name == "Codex" {
				shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_ERROR")
			}
			click(t, tt, T("Open terminal"))
			if !v.terminal {
				t.Fatal("error terminal action failed")
			}
			v.terminal = false
			publishFrame(tt)
			l.lastInput = time.Now()
			publishFrame(tt)
			if tt.HasText(errorText) {
				t.Fatal("stale error survived new input")
			}
			conn.out <- []byte("\x1b[2J\x1b[H> ")
			waitUI(t, tt, func() bool { return v.cliError.shown.text == "" })
			// Authoritative status errors need no screen recognition.
			l.Status = agentStatus{State: "error", Msg: "Authentication expired"}
			publishFrame(tt)
			if !tt.HasText("Authentication expired") {
				t.Fatal("reported error not shown")
			}
			l.Lost = true
			publishFrame(tt)
			if tt.HasText("Authentication expired") {
				t.Fatal("disconnected status error shown")
			}
		})
	}
}

func TestChatDurableErrorsVisibleAcrossProviders(t *testing.T) {
	ui.TakeTurn(t)
	for agent, line := range map[string]string{
		"Codex":          `{"type":"event_msg","payload":{"type":"error","message":"Provider unavailable"}}`,
		"Claude Code":    `{"type":"assistant","uuid":"error","isApiErrorMessage":true,"message":{"role":"assistant","content":"Provider unavailable"}}`,
		"Pi":             `{"type":"message","id":"error","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"Provider unavailable"}}`,
		"CodeBuddy Code": `{"type":"message","id":"error","role":"assistant","content":"Provider unavailable","providerData":{"skipRun":true,"error":{"message":"Provider unavailable"}}}`,
	} {
		t.Run(agent, func(t *testing.T) {
			a, id, _, tt, v := keyboardFixture(t, agent, "hello")
			f, err := os.OpenFile(v.path, os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(line + "\n")
			_ = f.Close()
			if err != nil {
				t.Fatal(err)
			}
			a.live[id].Status.State = "working"
			waitUI(t, tt, func() bool { return tt.HasText("Provider unavailable") })
			if len(v.refs) != 2 || v.refs[1].Kind != "error" || len(v.users) != 1 || v.working {
				t.Fatalf("error misclassified: %+v", v.refs)
			}
			// Hold the durable row at its preview to cover a slow body read.
			ref := v.refs[1]
			waitUI(t, tt, func() bool { _, ready := v.body(ref); return ready })
			delete(v.bodies, ref.ID)
			v.pending[ref.ID] = true
			l := a.live[id]
			v.cliError.observe(parseChatTerminalError("Codex", "■ Provider unavailable"), l.lastInput, l.Detected, l.gen)
			publishFrame(tt)
			count := 0
			for _, text := range tt.Texts() {
				if text == "Provider unavailable" {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("duplicate diagnostic: %d", count)
			}
		})
	}
}

func BenchmarkChatTerminalError(b *testing.B) {
	screen := strings.Repeat("ordinary terminal output\n", 1000) + "■ " + capacityError + "\n›"
	b.ReportAllocs()
	for b.Loop() {
		parseChatTerminalError("Codex", screen)
	}
}
