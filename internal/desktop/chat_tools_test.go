package desktop

import (
	"encoding/json"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
)

// appendChatTurn adds a turn of tool calls to a fixture's transcript: two
// reads, a search, a command that fails and an edit, with their outputs,
// then prose, then a command still running.
func appendChatTurn(t testing.TB, path string) {
	t.Helper()
	use := func(id, name string, input map[string]any) map[string]any {
		return map[string]any{"type": "assistant", "uuid": "t-" + id, "message": map[string]any{"content": []map[string]any{{"type": "tool_use", "id": id, "name": name, "input": input}}}}
	}
	result := func(id, text string, failed bool) map[string]any {
		return map[string]any{"type": "user", "uuid": "r-" + id, "message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": text, "is_error": failed}}}}
	}
	lines := []map[string]any{
		{"type": "user", "uuid": "turn", "timestamp": "2026-11-17T05:12:00Z", "message": map[string]any{"content": "Group tool calls the way Orca does."}},
		{"type": "assistant", "uuid": "turn-a", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "I'll look at how the transcript renders tool calls first."}}}},
		use("c1", "Read", map[string]any{"file_path": `D:\dev\carrel\internal\desktop\chat_ui.go`}), result("c1", "package desktop", false),
		use("c2", "Read", map[string]any{"file_path": `D:\dev\carrel\internal\desktop\chat.go`}), result("c2", "package desktop", false),
		use("c3", "Grep", map[string]any{"pattern": "func (a \\*App) chatTool", "path": "internal"}), result("c3", "internal/desktop/chat_ui.go:159", false),
		use("c4", "Bash", map[string]any{"command": "go test ./internal/desktop -run Chat", "description": "Run chat tests"}), result("c4", "--- FAIL: TestChatRows\nexit status 1", true),
		use("c5", "Edit", map[string]any{"file_path": `D:\dev\carrel\internal\desktop\chat_ui.go`, "old_string": "a", "new_string": "b"}), result("c5", "ok", false),
		{"type": "assistant", "uuid": "turn-b", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "Calls now fold into one line per run. Running the tests again."}}}},
		use("c6", "Bash", map[string]any{"command": "go test ./internal/desktop"}),
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		b, _ := json.Marshal(l)
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChatToolRuns(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 2)
	appendChatTurn(t, a.state.Sessions[0].SourcePath)
	a.live[id].Status = agentStatus{State: "working", Since: time.Unix(1_000_000, 0).Add(-42 * time.Second)}
	tt := newTester(t, a.view, 1200, 1100)
	v := waitChat(t, a, id, tt, 3)
	waitUI(t, tt, func() bool { return len(v.results) == 5 })
	// user, agent, user, agent, user, prose, run of five, prose, run of one.
	if len(v.rows) != 9 {
		t.Fatalf("rows %d: %+v", len(v.rows), v.rows)
	}
	run := v.rows[6]
	if run.last-run.first != 4 {
		t.Fatalf("run %+v", run)
	}
	if got := runSentence(v.refs[run.first:run.last+1], false); got != "Read 2 files, searched once, ran a command, edited a file" {
		t.Fatalf("sentence %q", got)
	}
	publishFrame(tt)
	if !tt.HasText("1 failed") {
		t.Fatalf("failed call not counted: %q", tt.Texts())
	}
	if !tt.HasText("go test ./internal/desktop") {
		t.Fatal("single call shows no line")
	}
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "Working · 4") }) {
		t.Fatalf("working line missing: %v", tt.Texts())
	}
	click(t, tt, "Read 2 files, searched once, ran a command, edited a file")
	publishFrame(tt)
	if !tt.HasText("chat.go") || !tt.HasText("func (a \\*App) chatTool") {
		t.Fatal("run did not open into its calls")
	}
	// Navigation counts the person's messages by row.
	v.jumpUser(2)
	publishFrame(tt)
	if v.currentUser() != 2 || v.userRef(2).ID != "turn:0" {
		t.Fatal("user navigation lost its row", v.currentUser())
	}
	if out := os.Getenv("CARREL_SCREENSHOT_CHAT_TOOLS"); out != "" {
		v.list.ScrollToEnd()
		for range 4 {
			publishFrame(tt)
		}
		tt.Advance(time.Second)
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChatToolWords(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	refs := []agents.ChatRef{{Tool: "exec_command"}, {Tool: "shell"}, {Tool: "mcp__dbx__dbx_list_tables"}, {Tool: "apply_patch"}}
	if got := runSentence(refs, true); got != "Running 2 commands, using an integration, editing a file" {
		t.Fatal(got)
	}
	if toolVerb(refs[2]) != "dbx · dbx_list_tables" {
		t.Fatal(toolVerb(refs[2]))
	}
	r := agents.ChatRef{Tool: "apply_patch", Target: "internal/desktop/chat.go +1"}
	if toolShown(r) != "chat.go +1" || toolFile(r) != "internal/desktop/chat.go" {
		t.Fatal(toolShown(r), toolFile(r))
	}
	if s, cut := foldText("a\nb\nc", 100, 2); s != "a\nb…" || !cut {
		t.Fatalf("%q %v", s, cut)
	}
}
