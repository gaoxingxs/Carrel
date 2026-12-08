package desktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestProjectBranchLabelsLoadOffscreenAndFit(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	name := "feature/" + strings.Repeat("long-branch-", 12)
	if _, err := gitrepo.Run(context.Background(), root, "init", "-b", name); err != nil {
		t.Fatal(err)
	}
	// The app must support long refs even when the repository has not
	// opted into Git for Windows' long-path handling.
	if _, err := gitrepo.Run(context.Background(), root, "config", "core.longpaths", "false"); err != nil {
		t.Fatal(err)
	}
	a.state.Projects = []workspace.Project{{ID: "git", Name: "Repository with a long name", Root: root}, {ID: "plain", Name: "Folder", Root: t.TempDir()}}
	a.refreshProjectBranches()
	tt := newTester(t, func() { c := ui.Current(); mountTestApp(a); c.SetTheme(a.theme); a.sidebar() }, 252, 400)
	waitUI(t, tt, func() bool { return !a.branchesLoading })
	if a.mainBranches["git"] != name || a.mainBranches["plain"] != "" {
		t.Fatalf("branches %v", a.mainBranches)
	}
	r, ok := tt.Find(Tf("Branch %s", name))
	if !ok || r.W > 90 || r.X+r.W > 252 {
		t.Fatalf("branch badge overflows: %v", r)
	}
	started := a.branchChecks["git"]
	a.refreshProjectBranches()
	if a.branchesLoading || a.branchChecks["git"] != started {
		t.Fatal("cached branches started new processes")
	}
	// Changing the root bypasses the TTL and removes the old badge.
	a.state.Projects[0].Root = t.TempDir()
	a.refreshProjectBranches()
	waitUI(t, tt, func() bool { return !a.branchesLoading })
	tt.Advance(time.Second)
	if a.mainBranches["git"] != "" {
		t.Fatal("branch from previous directory retained")
	}
}

func TestApplicationMenuIcons(t *testing.T) {
	ui.TakeTurn(t)
	for _, name := range []string{"file-plus", "folder-plus", "terminal", "folder", "arrow", "app", "copy", "settings", "edit", "trash", "image", "refresh", "stop", "split", "close", "play", "branch", "changes"} {
		pic := menuIcon(name)
		if pic == nil || pic.PlatformMenuIcon() == nil {
			t.Fatalf("missing menu icon %s", name)
		}
		if menuIcon(name) != pic {
			t.Fatalf("menu icon %s rerasterized", name)
		}
	}
}
