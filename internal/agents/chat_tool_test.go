package agents

import (
	"strings"
	"testing"
)

func TestToolTarget(t *testing.T) {
	long := `{"file_path": "D:\\dev\\carrel\\main.go", "content": "` + strings.Repeat("x", toolTargetLimit) + `"}`
	for _, c := range []struct{ input, want string }{
		{"{\n  \"file_path\": \"D:\\\\dev\\\\carrel\\\\chat.go\",\n  \"offset\": 10\n}", `D:\dev\carrel\chat.go`},
		{`{"command": "go test ./...\ngo vet ./...", "description": "Run the tests"}`, "go test ./..."},
		{`{"command": ["bash", "-lc", "rg -n chatRow"], "workdir": "/repo"}`, "rg -n chatRow"},
		{`{"cmd": "npm run build"}`, "npm run build"},
		{`{"pattern": "func chat", "path": "internal"}`, "func chat"},
		{`{"path": "src/app.ts"}`, "src/app.ts"},
		{`{"pattern": "**/*.go"}`, "**/*.go"},
		{`{"url": "https://example.com/a", "prompt": "Summarize"}`, "https://example.com/a"},
		{"*** Begin Patch\n*** Update File: internal/desktop/chat.go\n@@\n*** Add File: docs/chat.md\n*** End Patch", "internal/desktop/chat.go +1"},
		{`{"todos": [{"content": "a"}]}`, ""},
		{`{"patch": "*** Begin Patch
*** Update File: main.go
*** End Patch"}`, "main.go"},
		{long, `D:\dev\carrel\main.go`},
		{`{"file_path": "cut.go", "content": "no end`, "cut.go"},
	} {
		if got := ToolTarget(c.input); got != c.want {
			t.Errorf("ToolTarget(%.60q) = %q, want %q", c.input, got, c.want)
		}
	}
}
