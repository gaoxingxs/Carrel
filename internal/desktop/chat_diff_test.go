package desktop

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const chatPatchFixture = "*** Begin Patch\n*** Update File: main.go\n@@ func main()\n-println(\"old\")\n+println(\"新内容\")\n*** Add File: note.txt\n+hello\n*** Delete File: obsolete.txt\n*** End Patch"

func TestChatToolDiffSources(t *testing.T) {
	ui.TakeTurn(t)
	for _, c := range []struct {
		tool, text, path      string
		files, added, removed int
	}{
		{"functions.apply_patch", chatPatchFixture, "main.go", 3, 1, 1},
		{"apply_patch", `{"patch":"--- a/a.go\n+++ b/a.go\n@@ -10 +10 @@\n-old\n+new\n"}`, "a.go", 1, 1, 1},
		{"Edit", `{"file_path":"a.go","old_string":"old\n","new_string":"new\n"}`, "a.go", 1, 1, 1},
		{"edit", `{"path":"a.go","oldText":"old\n","newText":"new\n"}`, "a.go", 1, 1, 1},
		{"MultiEdit", `{"file_path":"a.go","edits":[{"old_string":"old","new_string":"new"},{"old_string":"two","new_string":"three"}]}`, "a.go", 2, 1, 1},
		{"apply_patch", "*** Begin Patch\n*** Update File: a.go\n*** Move to: b.go\n@@\n-a\n+b\n*** End Patch", "a.go → b.go", 1, 1, 1},
	} {
		t.Run(c.tool+c.path, func(t *testing.T) {
			got := chatDiffs(c.tool, c.text)
			if len(got) != c.files || got[0].name != c.path || got[0].added != c.added || got[0].removed != c.removed || got[0].state.Editable {
				t.Fatalf("diffs: %+v", got)
			}
		})
	}
	for _, c := range []struct{ tool, text string }{
		{"exec_command", `{"cmd":"git diff"}`},
		{"Write", `{"file_path":"a.go","content":"unknown previous content"}`},
		{"apply_patch", strings.TrimSuffix(chatPatchFixture, "*** End Patch")},
		{"apply_patch", strings.Repeat("x", (512<<10)+1)},
		{"edit", `{"path":"a","oldText":"` + strings.Repeat(`x\n`, 10001) + `","newText":"x"}`},
	} {
		if got := chatDiffs(c.tool, c.text); len(got) != 0 {
			t.Fatal("must retain raw input", c.tool)
		}
	}
}

func TestChatDiffLoadedOnExpansionAndReleased(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	path := a.state.Session("session").SourcePath
	line, _ := json.Marshal(map[string]any{"type": "assistant", "uuid": "edit", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "patch-call", "name": "apply_patch", "input": map[string]any{"patch": chatPatchFixture}}}}})
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	waitUI(t, tt, func() bool { return len(v.refs) == 3 })
	tool := v.refs[2]
	if _, exists := v.bodies[tool.ID]; exists {
		t.Fatal("collapsed tool loaded")
	}
	click(t, tt, toolLabel(tool))
	waitUI(t, tt, func() bool { tt.Advance(100 * time.Millisecond); return len(v.bodies[tool.ID].diffs) == 3 })
	if !tt.HasText("main.go") {
		t.Fatal("missing file header")
	}
	v.list.ScrollTo(2, s.Start)
	tt.Advance(time.Second)
	shot := filepath.Join("..", "..", "artifacts", "chat-diff.png")
	_ = os.MkdirAll(filepath.Dir(shot), 0700)
	out, err := os.Create(shot)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(out, tt.Image())
	_ = out.Close()
	if err != nil {
		t.Fatal(err)
	}
	click(t, tt, T("View tool input"))
	waitUI(t, tt, func() bool { return v.detail != nil })
	if !strings.Contains(v.detail.Buffer.String(), "*** Begin Patch") {
		t.Fatal("raw input unavailable")
	}
	v.detailOpen = false
	v.terminal = true
	publishFrame(tt)
	if len(v.bodies) > 0 || v.cacheBytes != 0 {
		t.Fatal("hidden diffs retained")
	}
	// A replacement record must also evict the old parsed diff.
	v.cache(tool.ID, "input", false, chatDiffs("apply_patch", chatPatchFixture)...)
	v.append([]agents.ChatRef{tool})
	if v.cacheBytes != 0 {
		t.Fatal("diff accounting after replacement", v.cacheBytes)
	}
}
