package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentadapters/opencode/testfixture"
	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
)

func keyboardFixture(t *testing.T, agent string, messages ...string) (*App, string, *echoConn, *ui.Tester, *chatView) {
	t.Helper()
	a, id, conn := chatFixture(t, 0)
	a.state.Sessions[0].Agent, a.live[id].Detected.Name = agent, agent
	var lines strings.Builder
	if agent == "OpenCode" {
		_, path := testfixture.Users(t, messages...)
		a.state.Sessions[0].SourcePath = path
	}
	for i, text := range messages {
		if agent != "OpenCode" {
			lines.Write(fixtureUserRecord(t, agent, i, text))
		}
	}
	if agent != "OpenCode" {
		if err := os.WriteFile(a.state.Sessions[0].SourcePath, []byte(lines.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	conn.onWrite = nil
	tt := newTester(t, a.view, 1100, 800)
	v := waitChat(t, a, id, tt, len(messages))
	return a, id, conn, tt, v
}

func fixtureUserRecord(t *testing.T, agent string, i int, text string) []byte {
	t.Helper()
	content := []map[string]string{{"type": "input_text", "text": text}}
	var record any
	switch agent {
	case "Antigravity CLI":
		record = map[string]any{"step_index": i, "type": "USER_INPUT", "source": "USER_EXPLICIT", "content": text}
	case "Claude Code":
		record = map[string]any{"type": "user", "uuid": fmt.Sprint(i), "message": map[string]any{"content": text}}
	case "Codex":
		record = map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": content}}
	case "CodeBuddy Code":
		record = map[string]any{"type": "message", "role": "user", "content": content}
	case "Pi":
		content[0]["type"] = "text"
		record = map[string]any{"type": "message", "id": fmt.Sprint(i), "message": map[string]any{"role": "user", "content": content}}
	default:
		t.Fatalf("missing transcript fixture for %s", agent)
	}
	b, _ := json.Marshal(record)
	return append(b, '\n')
}

func TestChatKeyboardBuiltInAgents(t *testing.T) {
	ui.TakeTurn(t)
	for _, d := range agentDefs {
		if d.Retired || !agents.HasConversation(d.Name) {
			continue
		}
		t.Run(d.Name, func(t *testing.T) {
			long := strings.Repeat("完整历史内容", 160)
			a, id, conn, tt, v := keyboardFixture(t, d.Name, "first message", long)
			typeField(t, tt, T("Message"), "unsent draft")
			v.attachments = []string{"draft.png"}
			// Evict the latest body: recall must use the background reader,
			// never its truncated preview or synchronous file IO.
			v.bodies = map[string]chatBody{}
			v.cacheBytes = 0
			tt.Key(0, ui.KeyUp)
			waitUI(t, tt, func() bool { return v.draft == long })
			tt.Key(0, ui.KeyUp)
			waitUI(t, tt, func() bool { return v.draft == "first message" })
			tt.Key(0, ui.KeyUp)
			if v.draft != "first message" {
				t.Fatal("went past oldest entry")
			}
			tt.Key(0, ui.KeyDown)
			waitUI(t, tt, func() bool { return v.draft == long })
			tt.Key(0, ui.KeyDown)
			waitUI(t, tt, func() bool { return v.draft == "unsent draft" })
			if len(v.attachments) != 1 || v.attachments[0] != "draft.png" || typedInput(conn) != "" {
				t.Fatal("history lost attachments or sent input")
			}
			a.live[id].Status.State = "working"
			tt.Key(0, ui.KeyEscape)
			waitUI(t, tt, func() bool { return typedInput(conn) == "\x1b" })
			if v.draft != "unsent draft" || len(v.attachments) != 1 || !a.live[id].Running {
				t.Fatal("Escape changed draft or ended the CLI")
			}
			// Escape works when a composer button, rather than its editor,
			// has focus as well.
			tt.Key(0, ui.KeyTab)
			publishFrame(tt)
			tt.Key(0, ui.KeyEscape)
			waitUI(t, tt, func() bool { return typedInput(conn) == "\x1b\x1b" })
		})
	}
}

func TestChatHistoryEditingAndCompletion(t *testing.T) {
	ui.TakeTurn(t)
	_, _, conn, tt, v := keyboardFixture(t, "Claude Code", "old message")
	typeField(t, tt, T("Message"), "first line\nsecond line")
	tt.Key(0, ui.KeyUp)
	if v.draft != "first line\nsecond line" {
		t.Fatal("Up replaced a multiline draft before its first line")
	}
	tt.Key(ui.Cmd, ui.KeyHome)
	tt.Key(ui.Shift, ui.KeyDown)
	if v.draft != "first line\nsecond line" {
		t.Fatal("selection changed draft")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("/mo")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	tt.Key(0, ui.KeyUp)
	if v.draft != "/mo" {
		t.Fatal("history stole completion navigation")
	}
	tt.Key(0, ui.KeyEscape)
	if typedInput(conn) != "" || v.complete.sigil != 0 {
		t.Fatal("completion dismissal reached CLI")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("draft")
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return v.draft == "old message" })
	tt.Type(" edited")
	tt.Key(0, ui.KeyDown)
	if v.draft != "old message edited" {
		t.Fatalf("Down discarded edits: %q", v.draft)
	}
}

func TestChatKeyboardIMEAndSearch(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn, tt, v := keyboardFixture(t, "Claude Code", "earlier")
	typeField(t, tt, T("Message"), "draft")
	tt.Compose("中文", 2)
	for _, key := range []ui.Key{ui.KeyEscape, ui.KeyUp, ui.KeyDown, ui.KeyEnter} {
		tt.Key(0, key)
	}
	if typedInput(conn) != "" || v.history.entries != nil || len(v.outbox) != 0 {
		t.Fatal("Chat consumed IME keys")
	}
	tt.Compose("", 0)
	tt.Key(appMod, ui.KeyF)
	if !v.outline {
		t.Fatal("search did not open")
	}
	tt.Key(0, ui.KeyEscape)
	if v.outline || typedInput(conn) != "" {
		t.Fatal("search dismissal interrupted the agent")
	}
	a.live[id].Running = false
	if a.escapeChat(id, v) {
		t.Fatal("accepted input after process exit")
	}
}

func TestChatHistoryDoesNotOpenCompletion(t *testing.T) {
	ui.TakeTurn(t)
	a, _, _, tt, v := keyboardFixture(t, "Claude Code", "earlier", "inspect @example.go")
	if err := os.WriteFile(filepath.Join(a.state.Projects[0].Root, "example.go"), []byte("package example"), 0600); err != nil {
		t.Fatal(err)
	}
	click(t, tt, T("Message"))
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return v.draft == "inspect @example.go" })
	if v.complete.sigil != 0 {
		t.Fatal("recalling history opened a completion")
	}
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return v.draft == "earlier" })
}

func TestChatHistoryBoundsAndCommandOrder(t *testing.T) {
	ui.TakeTurn(t)
	v := &chatView{ids: map[string]int{}, path: "transcript"}
	command := &chatOutgoing{draft: "/model", text: "/model"}
	v.history.remember(command)
	message := &chatOutgoing{draft: "next", text: "next", historyPath: v.path, want: 1}
	v.history.remember(message)
	v.append([]agents.ChatRef{{ID: "next", Kind: "user"}})
	entries := v.historyEntries()
	if len(entries) != 2 || entries[0].out != command || entries[1].out != message {
		t.Fatal("commands moved after later messages")
	}
	for range 150 {
		v.history.remember(&chatOutgoing{text: strings.Repeat("x", 64<<10)})
	}
	bytes := 0
	for _, o := range v.history.sent {
		bytes += len(o.text) + len(o.draft)
	}
	if bytes > 1<<20 || len(v.history.sent) > 100 {
		t.Fatal("history exceeded its budget")
	}
}

func TestChatHistoryRecentSubmissionsAndRebuild(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _, tt, v := keyboardFixture(t, "Claude Code", "earlier")
	// Hold delivery so a queued submission is available before a receipt.
	v.sending = true
	v.attachments = []string{"sent.png"}
	if !a.sendChat(id, v, "queued message") {
		t.Fatal("send refused")
	}
	typeField(t, tt, T("Message"), "new draft")
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return v.draft == "queued message" })
	if len(v.attachments) != 1 || v.attachments[0] != "sent.png" {
		t.Fatal("submission lost its attachments")
	}
	tt.Key(0, ui.KeyDown)
	waitUI(t, tt, func() bool { return v.draft == "new draft" })
	if len(v.attachments) != 0 {
		t.Fatal("history attachments leaked into draft")
	}
	// Once recorded, that same submission must appear just once.
	o := v.history.sent[0]
	v.entered(o)
	r := agents.ChatRef{ID: "recorded", Kind: "user", Preview: o.text}
	v.append([]agents.ChatRef{r})
	v.cache(r.ID, o.text, false)
	v.outbox = nil
	if got := len(v.historyEntries()); got != 2 {
		t.Fatalf("recorded submission duplicated: %d entries", got)
	}
	v.history.remember(&chatOutgoing{text: "/model", draft: "/model"})
	a.state.Sessions[0].SourcePath += ".new"
	next := a.chatFor(id)
	if len(next.history.sent) != 2 || next.history.sent[1].draft != "/model" {
		t.Fatal("transcript rebinding lost recent history")
	}
}

func TestChatEscapeCancelsStagedEnterAndQueue(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn, tt, v := keyboardFixture(t, "Claude Code", "earlier")
	if !a.sendChat(id, v, "pending paste") || !a.sendChat(id, v, "queued message") {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return strings.Contains(typedInput(conn), "pending paste") })
	typeField(t, tt, T("Message"), "keep draft")
	tt.Key(0, ui.KeyEscape)
	waitUI(t, tt, func() bool { return !v.sending && !v.escaping })
	if got := typedInput(conn); !strings.HasSuffix(got, "\x1b") || strings.Contains(got, "\r") || strings.Contains(got, "queued message") {
		t.Fatalf("input continued after Escape: %q", got)
	}
	if v.draft != "keep draft" || v.outbox[1].state != outFailed {
		t.Fatal("cancel lost draft or left queue active")
	}
}

func TestChatEscapeRejectsChangedProcess(t *testing.T) {
	ui.TakeTurn(t)
	for _, change := range []string{"exit", "disconnect", "generation", "process", "terminal", "input"} {
		t.Run(change, func(t *testing.T) {
			a, id, conn, tt, v := keyboardFixture(t, "Claude Code", "earlier")
			checked, release := make(chan struct{}), make(chan struct{})
			a.chatInputCheck = func(agentproc.Agent) bool { close(checked); <-release; return true }
			typeField(t, tt, T("Message"), "draft")
			tt.Key(0, ui.KeyEscape)
			select {
			case <-checked:
			case <-time.After(3 * time.Second):
				t.Fatal("process check did not start")
			}
			l := a.live[id]
			switch change {
			case "exit":
				l.Running = false
			case "disconnect":
				l.Lost = true
			case "generation":
				l.gen++
			case "process":
				l.Detected.PID++
			case "terminal":
				v.terminal = true
			case "input":
				l.lastInput = l.lastInput.Add(time.Nanosecond)
			}
			close(release)
			waitUI(t, tt, func() bool { return !v.escaping })
			if typedInput(conn) != "" {
				t.Fatal("Escape reached a stale process/input")
			}
		})
	}
}
