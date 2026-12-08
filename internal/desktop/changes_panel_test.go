package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestChangesComposerDisclosureAndDraft(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel = panelChanges
	if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 })
	if _, ok := tt.Find(T("Commit message")); ok {
		t.Fatal("input visible by default")
	}
	click(t, tt, T("Commit…"))
	tt.Type("keep my draft")
	d := a.currentCommitDraft()
	if d.Message != "keep my draft" {
		t.Fatalf("composer was not focused: %q", d.Message)
	}
	tt.Key(0, ui.KeyEscape)
	if d.Open || d.Message != "keep my draft" {
		t.Fatal("escape lost the draft", d)
	}
	click(t, tt, T("Continue commit…"))
	if !d.Open || d.Message != "keep my draft" {
		t.Fatal("reopen lost the draft")
	}
	click(t, tt, T("Hide commit message"))
	if d.Open {
		t.Fatal("close did not collapse composer")
	}
	click(t, tt, T("Stage group"))
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if d.Open {
		t.Fatal("staging auto-opened composer")
	}
	click(t, tt, T("Continue commit…"))
	tt.Key(ui.Cmd, ui.KeyEnter)
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if d.Open || d.Message != "" || d.Error != "" {
		t.Fatal("commit shortcut failed", d)
	}
}

func TestChangesFolderStagesOnlyItsGroup(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel, a.state.ChangesTree = panelChanges, true
	if err := os.Mkdir(filepath.Join(p.Root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"src/one.txt", "src/two.txt", "outside.txt"} {
		if err := os.WriteFile(filepath.Join(p.Root, filepath.FromSlash(name)), []byte("new\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 3 })
	if err := tt.RightClick(Tf("Folder %s", "src")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, T("Stage folder")); err != nil {
		t.Fatal(err)
	}
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	for _, ch := range a.git.Changes {
		if ch.Staged() != (ch.Path != "outside.txt") {
			t.Fatal("wrong directory staged", ch)
		}
	}
}

func TestChangesConflictResolvedExplicitly(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	git := func(args ...string) {
		t.Helper()
		if _, err := gitrepo.Run(a.ctx, p.Root, args...); err != nil {
			t.Fatal(err)
		}
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("switch", "-c", "other")
	write("other\n")
	git("commit", "-am", "other")
	git("switch", "main")
	write("main edited\n")
	git("commit", "-am", "main")
	if _, err := gitrepo.Run(a.ctx, p.Root, "merge", "other"); err == nil {
		t.Fatal("expected conflict")
	}
	a.panel = panelChanges
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 })
	if !a.git.Changes[0].Conflicted() || !tt.HasText(T("Conflicts")) {
		t.Fatal("conflict not grouped")
	}
	click(t, tt, T("Commit…"))
	tt.Type("resolve merge")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.gitWriting() {
		t.Fatal("unresolved conflict committed")
	}
	write("resolved\n")
	if err := tt.RightClick(Tf("Diff %s", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, Tf("Mark %s as resolved", "a.txt")); err != nil {
		t.Fatal(err)
	}
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if n, conflicts := stagedChanges(a.git.Changes); n != 1 || conflicts {
		t.Fatal("resolution not staged", a.git.Changes)
	}
}

func TestChangesPanelChineseScreenshots(t *testing.T) {
	ui.TakeTurn(t)
	dir := os.Getenv("CARREL_GIT_WRITE_SHOTS")
	if dir == "" {
		t.Skip("optional screenshots")
	}
	i18n.Set("zh")
	t.Cleanup(func() { usePalette(true); useTextSize(defaultTextSize) })
	for _, darkMode := range []bool{false, true} {
		usePalette(darkMode)
		useTextSize(defaultTextSize)
		a := testApp(t)
		a.theme = makeTheme(uiFont)
		a.root = t.TempDir()
		a.state.Projects = []workspace.Project{{ID: "p", Name: "Carrel", Root: a.root}}
		a.state.ActiveProject = "p"
		a.panel, a.state.ChangesTree = panelChanges, true
		a.git = gitrepo.Status{Branch: "main...origin/main [ahead 1]", Changes: []gitrepo.Change{
			{Path: "internal/desktop/changes_panel.go", Index: "M", Worktree: "M"},
			{Path: "internal/desktop/git_write.go", Index: "M", Worktree: " "},
			{Path: "docs/git-actions.md", Index: " ", Worktree: "M"},
			{Path: "internal/desktop/changes_panel_test.go", Index: "?", Worktree: "?"},
		}}
		tt := newTester(t, func() { c := ui.Current(); c.SetTheme(a.theme); a.inspector() }, 360, 740)
		tt.Advance(time.Second)
		theme := "light"
		if darkMode {
			theme = "dark"
		}
		shot(t, tt, filepath.Join(dir, "changes-zh-"+theme+".png"))
		click(t, tt, T("Commit…"))
		tt.Type("优化变更面板与提交交互")
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(dir, "commit-zh-"+theme+".png"))
	}
}

func BenchmarkChangesGroupedRowsIdle(b *testing.B) {
	a := &App{changeFolds: map[string]bool{}}
	for i := 0; i < 10000; i++ {
		a.git.Changes = append(a.git.Changes, gitrepo.Change{Path: fmt.Sprintf("dir/%d/file.go", i), Index: "M", Worktree: "M"})
	}
	a.state.ChangesTree = true
	a.groupedChangeRows()
	b.ReportAllocs()
	for b.Loop() {
		a.groupedChangeRows()
	}
}

func TestChangesGroupsAndFilterCache(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.git.Changes = []gitrepo.Change{
		{Path: "src/partial.go", Index: "M", Worktree: "M"},
		{Path: "src/new.go", Index: "?", Worktree: "?"},
		{Path: "conflict.go", Index: "U", Worktree: "U"},
		{Path: "removed.go", Index: "D", Worktree: " "},
	}
	a.state.ChangesTree = true
	first := a.groupedChangeRows()
	p := &a.changePanel
	if len(p.groups[changesStaged]) != 2 || len(p.groups[changesUnstaged]) != 1 || len(p.groups[changesUntracked]) != 1 || len(p.groups[changesConflict]) != 1 {
		t.Fatal(p.groups)
	}
	if next := a.groupedChangeRows(); &first[0] != &next[0] {
		t.Fatal("idle frame rebuilt changes")
	}
	p.query = "PARTIAL"
	a.groupedChangeRows()
	if len(p.groups[changesStaged]) != 1 || len(p.groups[changesUnstaged]) != 1 || len(p.groups[changesConflict]) != 0 {
		t.Fatal("filter did not preserve partial staging", p.groups)
	}
	p.closed[changesStaged], p.rows = true, nil
	for _, r := range a.groupedChangeRows() {
		if r.group == changesStaged && !r.header {
			t.Fatal("collapsed group retained files")
		}
	}
}

func TestChangesPartialDiffAndGroupUnstage(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel = panelChanges
	file := filepath.Join(p.Root, "a.txt")
	if err := os.WriteFile(file, []byte("staged version\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := gitrepo.Stage(a.ctx, p.Root, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("working version\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 })
	click(t, tt, Tf("Staged diff %s", "a.txt"))
	waitCommitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc.rev == "index" })
	staged := a.preview
	if staged.Changes.Old.String() != "main\n" || staged.Changes.New.String() != "staged version\n" || !staged.Doc.state.ReadOnly || staged.Changes.Editable {
		t.Fatal("staged diff includes working copy")
	}
	click(t, tt, Tf("Diff %s", "a.txt"))
	waitCommitUI(t, tt, func() bool { return a.preview != nil && a.preview != staged })
	if a.preview.Changes.Old.String() != "staged version\n" || a.preview.Changes.New.String() != "working version\n" || a.preview.Doc.state.ReadOnly {
		t.Fatal("unstaged diff includes staged edits")
	}
	click(t, tt, T("Unstage group"))
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if n, _ := stagedChanges(a.git.Changes); n != 0 {
		t.Fatal("group not unstaged")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "working version\n" {
		t.Fatal("unstage changed working copy")
	}
}

func TestChangesFilteredGroupStagesOnlyVisibleFiles(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel = panelChanges
	for _, name := range []string{"a.txt", "other.txt"} {
		if err := os.WriteFile(filepath.Join(p.Root, name), []byte("changed\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 2 })
	typeField(t, tt, T("Filter changed files"), "other")
	tt.Advance(time.Second)
	click(t, tt, T("Stage group"))
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	for _, ch := range a.git.Changes {
		if ch.Staged() != (ch.Path == "other.txt") {
			t.Fatal("filter staged an unrelated file", ch)
		}
	}
	click(t, tt, T("Clear filter"))
	tt.Advance(time.Second)
	if _, ok := tt.Find(Tf("Diff %s", "a.txt")); !ok {
		t.Fatal("clear did not reveal file")
	}
}

func TestChangesInitialAndDeletedStagedDiff(t *testing.T) {
	ui.TakeTurn(t)
	for _, mode := range []string{"added", "deleted"} {
		t.Run(mode, func(t *testing.T) {
			a, p, tt := worktreeFixture(t)
			a.panel = panelChanges
			var ch gitrepo.Change
			if mode == "added" {
				if err := os.WriteFile(filepath.Join(p.Root, "new.txt"), []byte("new\n"), 0600); err != nil {
					t.Fatal(err)
				}
				ch = gitrepo.Change{Path: "new.txt", Index: "A", Worktree: " "}
			} else {
				if err := os.Remove(filepath.Join(p.Root, "a.txt")); err != nil {
					t.Fatal(err)
				}
				ch = gitrepo.Change{Path: "a.txt", Index: "D", Worktree: " "}
			}
			if err := gitrepo.Stage(a.ctx, p.Root, ch.Path); err != nil {
				t.Fatal(err)
			}
			a.openChangeDiff(ch, true)
			waitCommitUI(t, tt, func() bool { return a.preview != nil })
			if mode == "added" && (a.preview.Changes.Old.String() != "" || a.preview.Changes.New.String() != "new\n") {
				t.Fatal("bad new file diff")
			}
			if mode == "deleted" && (a.preview.Changes.Old.String() != "main\n" || a.preview.Changes.New.String() != "") {
				t.Fatal("bad deleted file diff")
			}
		})
	}
}
