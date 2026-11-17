package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/workspace"

	"github.com/egoist/mygo/ui"
)

// BenchmarkWorkspaceFrame builds and paints a frame of a busy workspace:
// a dozen projects with 40 sessions each, some folded, and agents at work
// in eight terminals, two of them waiting and one finished.
func BenchmarkWorkspaceFrame(b *testing.B) {
	benchmarkWorkspaceFrame(b, 0)
}

func BenchmarkWorkspaceFrame100Worktrees(b *testing.B) {
	benchmarkWorkspaceFrame(b, 100)
}

func benchmarkWorkspaceFrame(b *testing.B, worktrees int) {
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		b.Skip("requires native terminal library")
	}
	a := testApp(b)
	var projects []workspace.Project
	for i := range 12 {
		projects = append(projects, workspace.Project{ID: workspace.ID(), Name: fmt.Sprintf("project-%d", i), Root: b.TempDir()})
	}
	a.state.Projects = projects
	for i := range worktrees {
		a.state.Worktrees = append(a.state.Worktrees, workspace.Worktree{ProjectID: projects[0].ID, Path: filepath.Join(projects[0].Root, fmt.Sprintf("checkout-%d", i)), Branch: fmt.Sprintf("feature/%d", i)})
	}
	for i, p := range projects {
		for j := range 40 {
			a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code",
				Name: fmt.Sprintf("session %d.%d", i, j), Updated: time.Now().Add(-time.Duration(i*40+j) * time.Minute)})
		}
	}
	states := []agentStatus{{State: "working"}, {State: "working"}, {State: "blocked", Kind: "permission"}, {State: "blocked"}, {State: "done"}, {State: "working"}, {State: "idle"}, {State: "working"}}
	for i, st := range states {
		p := projects[i%len(projects)]
		id := fixtureTerminal(b, a, p)
		a.live[id].SessionID = a.state.Sessions[i*40].ID
		a.setStatus(id, a.live[id], st)
	}
	a.state.ActiveProject = projects[0].ID
	a.selectProject(projects[0].ID)
	a.open[projects[1].ID] = true
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}
