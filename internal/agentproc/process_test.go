package agentproc

import "testing"

func TestIdentifyInteractiveAgents(t *testing.T) {
	for _, tc := range []struct{ name, cmd, want, resume string }{
		{"codex.exe", `codex resume abc-123`, "Codex", "abc-123"},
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
