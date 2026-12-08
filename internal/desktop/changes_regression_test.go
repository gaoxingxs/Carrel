package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestNestedUntrackedChangesCountAndOpen(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	gitProject(t, root)
	ctx := context.Background()
	base, err := gitrepo.Snapshot(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "remote"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"remote.go", "other.go"} {
		if err := os.WriteFile(filepath.Join(root, "remote", name), []byte("package remote\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := workspace.Project{ID: "p", Name: "repo", Root: root}
	s := workspace.Session{ID: "s", ProjectID: p.ID, Name: "changes", Baseline: base, BaselineRoot: root}
	a.state.Projects, a.state.Sessions = []workspace.Project{p}, []workspace.Session{s}
	a.selectProject(p.ID)
	a.panel, a.state.ChangesTree = panelChanges, true
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return !a.loading })
	if len(a.git.Changes) != 3 {
		t.Fatalf("want README plus two untracked files, got %+v", a.git.Changes)
	}
	click(t, tt, "差异 remote/remote.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if a.preview.Doc.state.Buffer.String() != "package remote\n" {
		t.Fatal("nested file did not open")
	}
	a.closePreview()
	a.reviewChanges(s.ID)
	waitUI(t, tt, func() bool { return !a.review.loading })
	if len(a.review.changes) != 2 {
		t.Fatalf("session: %+v", a.review)
	}
	tt.Advance(time.Second)
	click(t, tt, "差异 remote/remote.go")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Changes != nil })
	if a.preview.Changes.Old.String() != "" {
		t.Fatal("new file has a baseline")
	}

	// The same path remains a file after it becomes tracked, regardless of
	// matching directory/file stems.
	for _, args := range [][]string{{"add", "remote"}, {"commit", "-m", "remote"}} {
		if _, err := gitrepo.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	status, err := gitrepo.ReadStatus(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	changes, _, err := gitrepo.ChangedSince(ctx, root, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Changes) != 1 || len(changes) != 2 {
		t.Fatalf("committed session changes should remain: %v / %v", status.Changes, changes)
	}
	if err := os.WriteFile(filepath.Join(root, "remote", "remote.go"), []byte("package remote\n// edited\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.changeScope = ""
	a.refresh()
	waitUI(t, tt, func() bool { return !a.loading })
	a.closePreview()
	publishFrame(tt)
	tt.Advance(time.Second)
	click(t, tt, "差异 remote/remote.go")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Changes != nil })
	if a.preview.Changes.Old.String() != "package remote\n" {
		t.Fatal("tracked nested file baseline missing")
	}
}

func TestSessionReviewBelongsToSelectedRepository(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Sessions = []workspace.Session{{ID: "s", Baseline: "tree", BaselineRoot: `C:\repo-one`}}
	a.state.ActiveSession = "s"
	a.root, a.gitTop = `C:\repo-two`, `C:\repo-two`
	if a.reviewSession() != nil {
		t.Fatal("session offered for a different repository")
	}
	a.review = sessionChanges{key: "old", changes: []gitrepo.Change{{Path: "old.go"}}}
	a.loadSessionChanges()
	if a.review.loading || len(a.review.changes) != 0 {
		t.Fatal("stale review survived")
	}
}
