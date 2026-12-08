package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestCommitComposerStagesAndCommits(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel = panelChanges
	if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 })
	if _, ok := tt.Find(T("Commit message")); ok {
		t.Fatal("commit input is visible before opening")
	}
	click(t, tt, T("Commit…"))
	typeField(t, tt, T("Commit message"), "fix: 保存已暂存内容")
	click(t, tt, T("Stage group"))
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if n, _ := stagedChanges(a.git.Changes); n != 1 {
		t.Fatalf("group did not stage: changes=%+v groups=%+v query=%q draft=%+v message=%q busy=%v", a.git.Changes, a.changePanel.groups, a.changePanel.query, a.currentCommitDraft(), a.message, a.gitWriting())
	}
	// A later edit in the same file must stay outside this commit.
	if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("later\n"), 0600); err != nil {
		t.Fatal(err)
	}
	click(t, tt, Tf("Commit staged (%d)", 1))
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if d := a.currentCommitDraft(); d.Error != "" || d.Message != "" || d.Open {
		t.Fatalf("commit draft after success: %+v", d)
	}
	if out, err := gitrepo.Run(a.ctx, p.Root, "show", "HEAD:a.txt"); err != nil || out != "changed\n" {
		t.Fatalf("wrong content committed: %q %v", out, err)
	}
	if len(a.git.Changes) != 1 || a.git.Changes[0].Worktree != "M" {
		t.Fatal("unstaged edit lost")
	}
	// Errors retain the message and drafts belong to their repository.
	d := a.currentCommitDraft()
	d.Message = "keep this draft"
	a.commitStaged()
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if d.Error == "" || d.Message != "keep this draft" {
		t.Fatalf("failed commit lost draft: %+v", d)
	}
	root, top := a.root, a.gitTop
	a.root, a.gitTop = t.TempDir(), ""
	if next := a.currentCommitDraft(); next == d || next.Message != "" {
		t.Fatal("repository switch reused another draft")
	}
	a.root, a.gitTop = root, top
	if a.currentCommitDraft() != d {
		t.Fatal("repository draft lost")
	}
}

func TestGraphPushReviewsCurrentBranchAndPublishes(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	origin := t.TempDir()
	for _, cmd := range []struct {
		root string
		args []string
	}{
		{origin, []string{"init", "--bare"}},
		{p.Root, []string{"remote", "add", "origin", origin}},
		{p.Root, []string{"branch", "other"}},
	} {
		if _, err := gitrepo.Run(a.ctx, cmd.root, cmd.args...); err != nil {
			t.Fatal(err)
		}
	}
	a.panel, a.showRight = panelGraph, true
	a.graphUI.scope = "refs/heads/other"
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading })
	click(t, tt, T("Push"))
	waitCommitUI(t, tt, func() bool { return a.pushForm != nil && !a.pushForm.Loading })
	f := a.pushForm
	if f.Error != "" || f.Plan.Branch != "main" || !f.Plan.SetUpstream {
		t.Fatalf("push follows the graph filter: %+v", f)
	}
	if out, _ := gitrepo.Run(a.ctx, origin, "for-each-ref"); strings.TrimSpace(out) != "" {
		t.Fatal("opening Push already pushed")
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, T("Remote branch"))
	if !ok {
		t.Fatal("remote branch field missing")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("feature/publish")
	if f.Plan.Target != "feature/publish" {
		t.Fatalf("remote branch edit failed: %q", f.Plan.Target)
	}
	click(t, tt, T("Push branch"))
	if !f.Busy {
		t.Fatal("push confirmation did not start the operation")
	}
	waitCommitUI(t, tt, func() bool { return !a.gitWriting() && !a.loading })
	if f.Open || f.Error != "" {
		t.Fatalf("push failed: %+v", f)
	}
	if out, err := gitrepo.Run(a.ctx, origin, "show-ref", "--verify", "refs/heads/feature/publish"); err != nil || out == "" {
		t.Fatalf("branch not pushed: %q %v", out, err)
	}
}

func TestGitWriteControlsFitNarrowInspector(t *testing.T) {
	ui.TakeTurn(t)
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh"); usePalette(true); useTextSize(defaultTextSize) })
	for _, darkMode := range []bool{false, true} {
		usePalette(darkMode)
		useTextSize(16)
		a := testApp(t)
		a.theme = makeTheme(uiFont)
		a.root = t.TempDir()
		a.state.Projects = []workspace.Project{{ID: "p", Name: "carrel", Root: a.root}}
		a.state.ActiveProject = "p"
		a.git = gitrepo.Status{Branch: "main...origin/main [ahead 2]", Changes: []gitrepo.Change{
			{Path: "internal/desktop/inspector.go", Index: "M", Worktree: " "},
			{Path: "README.md", Index: " ", Worktree: "M"},
		}}
		a.currentCommitDraft().Message = "feat: add Git commit and push actions"
		a.panel = panelChanges
		tt := newTester(t, func() { c := ui.Current(); c.SetTheme(a.theme); a.inspector(); a.pushDialog() }, 300, 660)
		tt.Advance(time.Second)
		if _, ok := tt.Find(T("Commit message")); ok {
			t.Fatal("restored draft opened the composer")
		}
		if dir := os.Getenv("CARREL_GIT_WRITE_SHOTS"); dir != "" {
			theme := "light"
			if darkMode {
				theme = "dark"
			}
			shot(t, tt, filepath.Join(dir, "changes-"+theme+".png"))
		}
		click(t, tt, T("Continue commit…"))
		for _, label := range []string{T("Commit message"), Tf("Commit staged (%d)", 1), T("Stage group"), T("Commit message agent"), T("Generate commit message"), T("Filter changed files")} {
			bounds, ok := tt.Find(label)
			if !ok || bounds.X < 0 || bounds.X+bounds.W > 300 || bounds.H <= 0 {
				t.Fatalf("control does not fit: %s %+v", label, bounds)
			}
		}
		message, _ := tt.Find(T("Commit message"))
		generate, _ := tt.Find(T("Generate commit message"))
		picker, _ := tt.Find(T("Commit message agent"))
		if message.Y < 440 || generate.Y < message.Y || generate.Y+generate.H > message.Y+message.H || picker.X < generate.X+generate.W || picker.X+picker.W > message.X+message.W {
			t.Fatalf("composer must stay at the bottom with inline controls at its top right: message=%+v generate=%+v picker=%+v", message, generate, picker)
		}
		if dir := os.Getenv("CARREL_GIT_WRITE_SHOTS"); dir != "" {
			theme := "light"
			if darkMode {
				theme = "dark"
			}
			shot(t, tt, filepath.Join(dir, "commit-"+theme+".png"))
		}
		a.panel = panelGraph
		publishFrame(tt)
		if bounds, ok := tt.Find(T("Push")); !ok || bounds.X+bounds.W > 300 {
			t.Fatalf("push does not fit toolbar: %+v", bounds)
		}
		a.pushForm = &pushForm{Open: true, Root: a.root, Plan: gitrepo.PushPlan{Branch: "main", Remote: "origin", Target: "feature/git-actions", Remotes: []string{"origin"}, SetUpstream: true}}
		publishFrame(tt)
		tt.Advance(time.Second)
		if dir := os.Getenv("CARREL_GIT_WRITE_SHOTS"); dir != "" {
			theme := "light"
			if darkMode {
				theme = "dark"
			}
			shot(t, tt, filepath.Join(dir, "push-"+theme+".png"))
		}
	}
}
