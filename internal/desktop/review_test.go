package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// gitProject is a repository with one commit and an edit of the person's own.
func gitProject(t *testing.T, root string) {
	t.Helper()
	ctx := context.Background()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.invalid"}} {
		if _, err := gitrepo.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"main.go": "package main\n", "README.md": "# 项目\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "init"}} {
		if _, err := gitrepo.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# 项目\n我自己的修改\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionChangesExcludeThePersonsEdits(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	gitProject(t, root)
	base, err := gitrepo.Snapshot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "agent.go"), []byte("package main\n\nfunc agent() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: root}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "实现 agent", Updated: time.Now(), Baseline: base, BaselineRoot: root}
	a.state.Projects = []workspace.Project{p}
	a.state.Sessions = []workspace.Session{s}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 2 })

	if err := tt.RightClick("会话 实现 agent"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "查看改动"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return !a.review.loading && len(a.review.changes) > 0 })
	if len(a.review.changes) != 1 || a.review.changes[0].Path != "agent.go" {
		t.Fatalf("session changes: %+v", a.review.changes)
	}
	if !tt.HasText("此会话") || !tt.HasText("工作区") || !tt.HasText("1") || !tt.HasText("2") {
		t.Fatal("scope counts missing")
	}
	click(t, tt, "差异 agent.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if c := a.preview.Changes; c == nil || c.Old.String() != "" || c.New.String() != "package main\n\nfunc agent() {}\n" {
		t.Fatal("session diff not shown")
	}
	tt.Advance(time.Second) // the tab grown in
	click(t, tt, "关闭 agent.go · 此会话")
	click(t, tt, "变更范围 工作区")
	if a.changeScope != "" || !tt.HasText("README.md") {
		t.Fatalf("working tree scope lost: scope=%q", a.changeScope)
	}
}

func TestDetectedAgentGetsABaseline(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	fixture := buildFixture(t)
	a := testApp(t)
	go a.monitorProcesses()
	root := shellDir(t)
	gitProject(t, root)
	p := workspace.Project{ID: workspace.ID(), Name: "本地", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	id := a.state.ActiveSession
	term := a.live[id].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") || strings.Contains(term.Text(), "$") })
	runFixture(tt, fixture, t.TempDir())
	waitUI(t, tt, detected(a, id, "Codex"))
	waitUI(t, tt, func() bool { s := a.state.Session(a.live[id].SessionID); return s != nil && s.Baseline != "" })
	sid := a.live[id].SessionID
	if s := a.state.Session(sid); !workspace.SamePath(s.BaselineRoot, root) && !workspace.SamePath(s.BaselineRoot, filepath.Clean(root)) {
		if canon, _ := filepath.EvalSymlinks(root); !workspace.SamePath(s.BaselineRoot, canon) {
			t.Fatalf("baseline of %q, want %q", s.BaselineRoot, root)
		}
	}
	// The agent's work, after its start.
	if err := os.WriteFile(filepath.Join(root, "agent.go"), []byte("package main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.reviewChanges(sid)
	waitUI(t, tt, func() bool { return !a.review.loading && a.review.now != "" })
	if len(a.review.changes) != 1 || a.review.changes[0].Path != "agent.go" {
		t.Fatalf("agent changes: %+v", a.review.changes)
	}
	tt.Key(0, ui.KeyEnter)
}
