package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Agents are told of a project's extra folders, so that they search them
// unasked, each in its own way, and not over what the person set.
func TestAgentsAreToldOfExtraFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	extra := []string{`D:\shared\lib "a"`, `E:\docs`}
	def := func(name string) agentDef {
		d, ok := findAgentDef(name)
		if !ok {
			t.Fatal(name)
		}
		return d
	}
	for _, name := range []string{"Claude Code", "CodeBuddy Code", "Pi"} {
		got := extraBrief(def(name), []string{"x"}, "", extra)
		if len(got) != 2 || got[0] != "--append-system-prompt" || !strings.Contains(got[1], extra[0]+"; "+extra[1]) || strings.Contains(got[1], "\n") {
			t.Fatalf("%s: %q", name, got)
		}
	}
	got := extraBrief(def("Codex"), []string{"codex"}, "", extra)
	if len(got) != 2 || got[0] != "-c" || !strings.HasPrefix(got[1], `developer_instructions="Besides`) || !strings.Contains(got[1], `D:\\shared\\lib \"a\"; E:\\docs`) {
		t.Fatalf("codex: %q", got)
	}
	for name, cases := range map[string][][2]string{
		"Claude Code": {{"claude --append-system-prompt mine", ""}, {"claude", "--append-system-prompt-file\nmine.md"}},
		"Codex":       {{"codex -c developer_instructions=mine", ""}},
	} {
		for _, c := range cases {
			if got := extraBrief(def(name), strings.Fields(c[0]), c[1], extra); got != nil {
				t.Fatalf("%s over %q: %q", name, c, got)
			}
		}
	}
	if got := extraBrief(def("Claude Code"), []string{"claude"}, "", nil); got != nil {
		t.Fatalf("without folders: %q", got)
	}
	if got := extraBrief(def("Antigravity CLI"), []string{"agy"}, "", extra); got != nil {
		t.Fatalf("antigravity: %q", got)
	}
	// Codex's own developer instructions stay.
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model = \"x\"\ndeveloper_instructions = \"mine\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := extraBrief(def("Codex"), []string{"codex"}, "", extra); got != nil {
		t.Fatalf("codex over its configuration: %q", got)
	}
}
