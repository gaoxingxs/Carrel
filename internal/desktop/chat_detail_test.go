package desktop

import (
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func shotTo(t *testing.T, tt *ui.Tester, env string) {
	t.Helper()
	out := os.Getenv(env)
	if out == "" {
		return
	}
	for range 4 {
		tt.Frame()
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

// A call opens into its input as fields; its output stays folded under a
// line until opened.
func TestChatToolInputAndOutput(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 1)
	appendChatTurn(t, a.state.Sessions[0].SourcePath)
	tt := newTester(t, a.view, 1200, 1100)
	v := waitChat(t, a, id, tt, 2)
	waitUI(t, tt, func() bool { return len(v.results) == 5 })
	click(t, tt, "Read 2 files, searched once, ran a command, edited a file")
	publishFrame(tt)
	click(t, tt, "Ran go test ./internal/desktop -run Chat")
	waitUI(t, tt, func() bool { tt.Advance(100 * time.Millisecond); return tt.HasText("Description") })
	for range 3 {
		publishFrame(tt)
	}
	tt.Advance(time.Second)
	if !tt.HasText("Run chat tests") || !tt.HasText("Error") {
		t.Fatalf("command input or output line missing: %q", tt.Texts())
	}
	if v.bodies["r-c4:0"].text != "" {
		t.Fatal("a folded output was read")
	}
	click(t, tt, "Error")
	waitUI(t, tt, func() bool { tt.Advance(100 * time.Millisecond); _, ok := v.bodies["r-c4:0"]; return ok })
	tt.Advance(time.Second)
	if !tt.HasText("--- FAIL: TestChatRows\nexit status 1") {
		t.Fatalf("output did not open: %q", tt.Texts())
	}
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_FIELDS")
	// The input as JSON, colored.
	click(t, tt, "Show JSON")
	tt.Advance(time.Second)
	if !v.open["raw:t-c4:0"] {
		t.Fatal("JSON view not chosen")
	}
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_DETAIL")
}

func TestChatJSON(t *testing.T) {
	ui.TakeTurn(t)
	j := parseChatJSON(`{"file_path":"a.go","todos":[{"content":"Write it","status":"done"},{"content":"Test it","status":"open"}],"limit":20,"all":true,"none":null}`)
	if j == nil {
		t.Fatal("not read")
	}
	var keys []string
	for _, k := range j.root.kids {
		keys = append(keys, k.key)
	}
	if strings.Join(keys, ",") != "file_path,todos,limit,all,none" {
		t.Fatal("keys out of order", keys)
	}
	if got := j.root.kids[1].kids[0].identity(); got != "Write it" {
		t.Fatal(got)
	}
	if j.root.field("limit").kind != jsonNumber || j.root.field("all").text != "true" {
		t.Fatal("scalars")
	}
	if !strings.Contains(j.pretty, "\n  \"file_path\": \"a.go\"") {
		t.Fatal(j.pretty)
	}
	var props, strs int
	for _, tok := range j.toks {
		switch {
		case strings.Contains(tok.text, `"file_path"`):
			props++
		case tok.text == `"a.go"`:
			strs++
		}
	}
	if props != 1 || strs != 1 {
		t.Fatalf("tokens %+v", j.toks)
	}
	for _, s := range []string{"", "plain", `"a string"`, "{not json", `{"a":1} trailing`} {
		if parseChatJSON(s) != nil {
			t.Fatalf("%q read as JSON", s)
		}
	}
	for in, want := range map[string]string{"file_path": "File path", "filePath": "File path", "old_string": "Old string", "URL": "URL", "replace_all": "Replace all", "maxTokens2": "Max tokens2"} {
		if got := jsonKey(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	if commandText(&parseChatJSON(`{"command":["bash","-lc","go test ./..."]}`).root) != "go test ./..." {
		t.Fatal("argv")
	}
}

// @ completes a file of the conversation's folder; Tab writes it into the
// message. / completes a command only at the message's start.
func TestChatCompletion(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 1)
	root := a.state.Projects[0].Root
	if err := os.MkdirAll(filepath.Join(root, "internal", "desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"internal/desktop/chat_ui.go", "internal/desktop/chat.go", "README.md"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	typeField(t, tt, T("Message"), "look at @chat_u")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	if v.complete.items[0].label != "internal/desktop/chat_ui.go" {
		t.Fatalf("first %+v", v.complete.items)
	}
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_COMPLETE")
	tt.Key(0, ui.KeyTab)
	publishFrame(tt)
	publishFrame(tt)
	if v.draft != "look at @internal/desktop/chat_ui.go " {
		t.Fatalf("draft %q", v.draft)
	}
	if v.complete.sigil != 0 {
		t.Fatal("completion stayed open")
	}
	v.draft = ""
	publishFrame(tt)
	typeField(t, tt, T("Message"), "/comp")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	if v.complete.items[0].label != "/compact" {
		t.Fatalf("commands %+v", v.complete.items)
	}
	tt.Key(0, ui.KeyEscape)
	publishFrame(tt)
	if v.complete.sigil != 0 || v.draft != "/comp" {
		t.Fatalf("escape %q %+v", v.draft, v.complete)
	}
	// Escape left the word alone: Enter sends it.
	if !chatCommand("/compact") || chatCommand("/usr/bin/env") || chatCommand("a /b") {
		t.Fatal("chatCommand")
	}
}

func TestChatThinkingLevel(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 1)
	path := a.state.Sessions[0].SourcePath
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"assistant","uuid":"e1","effort":"xhigh","message":{"role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"Done."}]}}` + "\n")
	_ = f.Close()
	tt := newTester(t, a.view, 1100, 760)
	waitChat(t, a, id, tt, 1)
	waitUI(t, tt, func() bool { return tt.HasText("Extra high") })
	if !tt.HasText("claude-opus-5-5") {
		t.Fatal("model missing")
	}
}

// The project's menu draws in the window with the look of its lists; the
// task's project field looks as choosable as the others.
func TestMenuAndFieldLooks(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_SCREENSHOT_MENUS")
	if out == "" {
		t.Skip("screenshots only")
	}
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	_, _, tt := worktreeFixture(t)
	if err := tt.RightClick("Project Worktree demo"); err != nil {
		t.Fatal(err)
	}
	publishFrame(tt)
	pt, ok := tt.Find("Edit project")
	if !ok {
		t.Fatal("menu not drawn")
	}
	tt.MoveTo(ui.Point{X: pt.X + pt.W/2, Y: pt.Y + pt.H/2})
	publishFrame(tt)
	t.Setenv("CARREL_SCREENSHOT_MENU_OUT", out)
	shotTo(t, tt, "CARREL_SCREENSHOT_MENU_OUT")
}

func TestTaskProjectFieldLook(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_SCREENSHOT_TASK_START")
	if out == "" {
		t.Skip("screenshots only")
	}
	a, p, tt := worktreeFixture(t)
	a.state.Tasks = []workspace.Task{{ID: workspace.ID(), Title: "Try task worktree", Quadrant: 1}}
	a.state.ActiveProject = p.ID
	a.openTaskStart(a.state.Tasks[0].ID)
	publishFrame(tt)
	click(t, tt, T("Task project"))
	publishFrame(tt)
	t.Setenv("CARREL_SCREENSHOT_TASK_OUT", out)
	shotTo(t, tt, "CARREL_SCREENSHOT_TASK_OUT")
}
