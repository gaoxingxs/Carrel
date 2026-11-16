package agentproc

import (
	"strings"
	"testing"
)

func TestIdentifyInteractiveAgents(t *testing.T) {
	for _, tc := range []struct{ name, cmd, want, resume string }{
		{"codex.exe", `codex resume abc-123`, "Codex", "abc-123"},
		{"antigravity-cli.exe", `antigravity-cli --conversation=c-9`, "Antigravity CLI", "c-9"},
		{"agy.exe", `agy --add-dir D:\x`, "Antigravity CLI", ""},
		{"node.exe", `node "E:\npm\node_modules\@tencent-ai\codebuddy-code\bin\codebuddy" -r s-1`, "CodeBuddy Code", "s-1"},
		{"cbc.exe", `cbc -p hi`, "", ""},
		{"CLAUDE.EXE", `claude --resume=xyz`, "Claude Code", "xyz"},
		{"node.exe", `node "C:\npm\@anthropic-ai\claude-code\cli.js" --resume "abc def"`, "Claude Code", "abc def"},
		{"opencode.exe", `opencode --session ses_123`, "OpenCode", "ses_123"},
		{"node.exe", `node "E:\npm\node_modules\@earendil-works\pi-coding-agent\dist\bundle\cli.js" --session 01a1cd2c`, "Pi", "01a1cd2c"},
		{"node.exe", `node "E:\npm\node_modules\@earendil-works\pi-coding-agent\dist\bundle\cli.js" -p hi`, "", ""},
		{"codex.exe", `codex -p development`, "Codex", ""},
		{"powershell.exe", `powershell -Command "echo codex"`, "", ""},
		{"node.exe", `node other.js "@openai/codex/bin/codex.js"`, "", ""},
		{"codex.exe", `codex --version`, "", ""},
		{"codex.exe", `codex exec task`, "", ""},
		{"codex.exe", `codex app-server`, "", ""},
		{"claude.exe", `claude -p prompt`, "", ""},
		{"gemini.exe", `gemini --help`, "", ""},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			a := Identify(Process{PID: 2, Name: tc.name, Command: tc.cmd})
			if a.Name != tc.want || a.ResumeID != tc.resume {
				t.Fatalf("got %+v", a)
			}
		})
	}
}

// An agent going on with an earlier conversation it does not name is told
// from one starting anew, and from one resuming by ID.
func TestIdentifyContinuing(t *testing.T) {
	for cmd, want := range map[string]bool{
		`claude -c`: true, `claude --continue`: true, `claude -r`: true, `claude --resume abc`: false, `claude`: false,
		`codex resume --last`: true, `codex resume`: true, `codex resume 019a`: false, `codex -c model=o3`: false, `codex fork --last`: false,
		`agy -c`: true, `agy --conversation c-1`: false, `pi -c`: true, `pi --session-id 9f`: false,
	} {
		name := strings.Fields(cmd)[0] + ".exe"
		if a := Identify(Process{PID: 2, Name: name, Command: cmd}); a.Name == "" || a.Continue != want {
			t.Errorf("%s: %+v", cmd, a)
		}
	}
}

func TestOnlyTerminalDescendantsAndDeduplicateWrapper(t *testing.T) {
	items := []Process{{PID: 1, Name: "powershell.exe"}, {PID: 2, Parent: 1, Name: "node.exe", Command: `node C:\npm\@openai\codex\bin\codex.js`}, {PID: 3, Parent: 2, Name: "codex.exe"}, {PID: 4, Parent: 99, Name: "claude.exe"}}
	var queried []int
	got := DescendantAgents(1, items, func(id int) string { queried = append(queried, id); return "" })
	if len(got) != 1 || got[0].PID != 2 {
		t.Fatalf("wrong tree: %+v", got)
	}
	for _, id := range queried {
		if id == 4 || id == 3 {
			t.Fatal("queried unrelated or duplicate process")
		}
	}
}

func BenchmarkProcessSnapshot(b *testing.B) {
	for b.Loop() {
		if _, err := Snapshot(); err != nil {
			b.Fatal(err)
		}
	}
}
