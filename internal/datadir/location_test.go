package datadir

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
)

func fixture(t *testing.T) (string, string, workspace.State) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, target, repo := filepath.Join(base, "data"), filepath.Join(base, "新 数据"), filepath.Join(base, "repo")
	for _, p := range []string{source, target, repo} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if volume := os.Getenv("CARREL_TEST_DATA_VOLUME"); volume != "" {
		target, err = os.MkdirTemp(volume, "data-migration-*")
		if err != nil {
			t.Fatal(err)
		}
		// Only a directory freshly allocated by this test is cleaned up.
		t.Cleanup(func() { _ = os.RemoveAll(target) })
		target, err = filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "test"}, {"config", "user.email", "test@example.invalid"}} {
		run(t, repo, args...)
	}
	write(t, filepath.Join(repo, "a.txt"), "base\n")
	write(t, filepath.Join(repo, ".gitignore"), "cache/\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", "base")
	path := filepath.Join(source, "worktrees", workspace.StoreKey(repo), workspace.ID())
	if _, err := gitrepo.AddWorktree(context.Background(), repo, path, "feature", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	_, common, err := gitrepo.GitDirs(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.Worktree{ProjectID: "p", Source: repo, Common: common, Path: path, Managed: true, ManagedParent: filepath.Dir(path), Branch: "feature"}
	store, s, err := workspace.OpenStore(source)
	if err != nil {
		t.Fatal(err)
	}
	s.Projects = []workspace.Project{{ID: "p", Root: repo, Worktree: path}}
	s.Worktrees = []workspace.Worktree{w}
	s.Tasks = []workspace.Task{{ID: workspace.ID(), Title: "Keep my checkout", ProjectID: "p", Worktree: path}}
	s.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: "p", Cwd: path, BaselineRoot: path}}
	s.ActiveProject, s.ActiveSession = "p", s.Sessions[0].ID
	if err = store.Save(s); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveHistory(s.ActiveSession, []byte("terminal history")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(source, "phone", "key"), "private fixture")
	write(t, filepath.Join(source, "window-state.json"), "{}")
	write(t, filepath.Join(source, "recovery", "fixture", "notes.md"), "unsaved draft")
	write(t, filepath.Join(source, "usage", "prices.json"), `{"fixture":{"Input":1}}`)
	return source, target, s
}

func run(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := gitrepo.Run(context.Background(), root, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestKeepWorktreesAndStableCoreNamespace(t *testing.T) {
	src, dst, s := fixture(t)
	if _, err := Schedule(src, src, dst, KeepWorktrees); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "workspace.json")); !os.IsNotExist(err) {
		t.Fatal("schedule copied live state")
	}
	dir, warning, err := Resolve(context.Background(), src)
	if err != nil || warning != "" || dir != dst {
		t.Fatalf("%s %s %v", dir, warning, err)
	}
	store, got, err := workspace.OpenStore(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Worktrees[0].Path != s.Worktrees[0].Path || got.CoreKey != workspace.StoreKey(src) || got.ActiveSession != s.ActiveSession {
		t.Fatalf("lost state: %+v", got)
	}
	if b, err := store.History(s.ActiveSession); err != nil || string(b) != "terminal history" {
		t.Fatal(string(b), err)
	}
	if read(t, filepath.Join(dst, "phone", "key")) != "private fixture" {
		t.Fatal("phone identity lost")
	}
	if read(t, filepath.Join(dst, "recovery", "fixture", "notes.md")) != "unsaved draft" {
		t.Fatal("recovery copy lost")
	}
	if read(t, filepath.Join(dst, "usage", "prices.json")) != `{"fixture":{"Input":1}}` {
		t.Fatal("usage pricing lost")
	}
	if _, err := os.Stat(filepath.Join(dst, "worktrees")); !os.IsNotExist(err) {
		t.Fatal("default copied worktrees")
	}
	run(t, s.Worktrees[0].Path, "status", "--porcelain")
	if read(t, filepath.Join(src, "workspace.json")) == "" {
		t.Fatal("source lost")
	}
	if dir, _, err = Resolve(context.Background(), src); err != nil || dir != dst {
		t.Fatal(dir, err)
	}
}

func TestMoveWorktreesPreservesAllFilesAndRepairsGit(t *testing.T) {
	src, dst, s := fixture(t)
	old := s.Worktrees[0].Path
	write(t, filepath.Join(old, "a.txt"), "staged\n")
	run(t, old, "add", "a.txt")
	write(t, filepath.Join(old, "a.txt"), "unstaged\n")
	write(t, filepath.Join(old, "untracked.txt"), "untracked")
	write(t, filepath.Join(old, "cache", "binary"), "ignored")
	before := run(t, old, "status", "--porcelain=v1", "--ignored")
	change, err := Schedule(src, src, dst, MoveWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	dir, warning, err := Resolve(context.Background(), src)
	if err != nil || warning != "" || dir != dst {
		t.Fatal(dir, warning, err)
	}
	_, got, err := workspace.OpenStore(dst)
	if err != nil {
		t.Fatal(err)
	}
	newPath := got.Worktrees[0].Path
	if !workspace.Within(dst, newPath) || got.Sessions[0].Cwd != newPath || got.Sessions[0].BaselineRoot != newPath || got.Projects[0].Worktree != newPath || got.Tasks[0].Worktree != newPath {
		t.Fatal("paths not remapped")
	}
	if status := run(t, newPath, "status", "--porcelain=v1", "--ignored"); status != before {
		t.Fatalf("status changed: %q -> %q", before, status)
	}
	for _, name := range []string{"a.txt", "untracked.txt", "cache/binary"} {
		if read(t, filepath.Join(old, name)) != read(t, filepath.Join(newPath, name)) {
			t.Fatal("file changed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(old, ".git.carrel-backup-"+change.ID)); err != nil {
		t.Fatal("old checkout backup missing", err)
	}
	trees, err := gitrepo.Worktrees(context.Background(), s.Projects[0].Root)
	if err != nil || len(trees) != 2 || !workspace.SamePath(trees[1].Path, newPath) {
		t.Fatal(trees, err)
	}
}

func TestMigrationRecoversPublishedCopyAfterInterruption(t *testing.T) {
	src, dst, s := fixture(t)
	_, err := Schedule(src, src, dst, MoveWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	l, _ := Read(src)
	receipt, err := prepareTransfer(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	l.Pending.RepairStarted = true
	if err = writeJSON(filepath.Join(src, locationFile), l); err != nil {
		t.Fatal(err)
	}
	run(t, s.Projects[0].Root, "worktree", "repair", "--", receipt.Trees[0].After)
	// Simulate a crash after Git repair and disabling the original checkout.
	oldGit := filepath.Join(s.Worktrees[0].Path, ".git")
	if err = os.Rename(oldGit, oldGit+".carrel-backup-"+l.Pending.ID); err != nil {
		t.Fatal(err)
	}
	dir, warning, err := Resolve(context.Background(), src)
	if err != nil || warning != "" || dir != dst {
		t.Fatal(dir, warning, err)
	}
	run(t, receipt.Trees[0].After, "status", "--porcelain")
}

func TestMigrationRollsBackGitWhenValidationFails(t *testing.T) {
	src, dst, s := fixture(t)
	_, err := Schedule(src, src, dst, MoveWorktrees)
	if err != nil {
		t.Fatal(err)
	}
	l, _ := Read(src)
	r, err := prepareTransfer(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	r.Trees[0].Before.Common = filepath.Join(src, "wrong-metadata")
	if err = writeJSON(filepath.Join(dst, transferFile), r); err != nil {
		t.Fatal(err)
	}
	dir, warning, err := Resolve(context.Background(), src)
	if err != nil || warning == "" || dir != src {
		t.Fatal(dir, warning, err)
	}
	run(t, s.Worktrees[0].Path, "status", "--porcelain")
	trees, _ := gitrepo.Worktrees(context.Background(), s.Projects[0].Root)
	if len(trees) != 2 || !workspace.SamePath(trees[1].Path, s.Worktrees[0].Path) {
		t.Fatal(trees)
	}
}

func TestDataDirectoryValidationCancelAndIndependent(t *testing.T) {
	src, dst, _ := fixture(t)
	if _, err := Schedule(src, src, src, KeepWorktrees); err == nil {
		t.Fatal("accepted same directory")
	}
	nested := filepath.Join(src, "child")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Schedule(src, src, nested, KeepWorktrees); err == nil {
		t.Fatal("accepted nested directory")
	}
	write(t, filepath.Join(dst, "keep.txt"), "existing")
	if _, err := Schedule(src, src, dst, KeepWorktrees); err == nil {
		t.Fatal("accepted occupied target")
	}
	if _, err := Schedule(src, src, dst, Independent); err != nil {
		t.Fatal(err)
	}
	if err := Cancel(src, src); err != nil {
		t.Fatal(err)
	}
	if dir, _, err := Resolve(context.Background(), src); err != nil || dir != src {
		t.Fatal(dir, err)
	}
	if _, err := Schedule(src, src, dst, Independent); err != nil {
		t.Fatal(err)
	}
	if dir, warning, err := Resolve(context.Background(), src); err != nil || warning != "" || dir != dst {
		t.Fatal(dir, warning, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "workspace.json")); !os.IsNotExist(err) {
		t.Fatal("independent copied data")
	}
	if read(t, filepath.Join(dst, "keep.txt")) != "existing" {
		t.Fatal("overwrote target")
	}
}

func TestLockedWorktreeMigrationKeepsOriginal(t *testing.T) {
	src, dst, s := fixture(t)
	run(t, s.Projects[0].Root, "worktree", "lock", s.Worktrees[0].Path)
	if _, err := Schedule(src, src, dst, MoveWorktrees); err != nil {
		t.Fatal(err)
	}
	dir, warning, err := Resolve(context.Background(), src)
	if err != nil || warning == "" || dir != src {
		t.Fatal(dir, warning, err)
	}
	var original workspace.State
	if err = json.Unmarshal([]byte(read(t, filepath.Join(src, "workspace.json"))), &original); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run(t, original.Worktrees[0].Path, "status", "--branch", "--porcelain"), "feature") {
		t.Fatal("old checkout broken")
	}
}

func TestMoveRechecksProcessesBeforeCopying(t *testing.T) {
	src, dst, _ := fixture(t)
	if _, err := Schedule(src, src, dst, MoveWorktrees); err != nil {
		t.Fatal(err)
	}
	called := false
	dir, warning, err := ResolveChecked(context.Background(), src, func(context.Context, string) error { called = true; return context.Canceled })
	if !called || dir != src || warning == "" || err != nil {
		t.Fatal(called, dir, warning, err)
	}
	entries, _ := os.ReadDir(dst)
	if len(entries) != 0 {
		t.Fatal("copied before checking programs")
	}
}

func TestRecoveryNeverOpensOldWorkspaceAfterGitMoved(t *testing.T) {
	src, dst, s := fixture(t)
	if _, err := Schedule(src, src, dst, MoveWorktrees); err != nil {
		t.Fatal(err)
	}
	l, _ := Read(src)
	r, err := prepareTransfer(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	l.Pending.RepairStarted = true
	if err = writeJSON(filepath.Join(src, locationFile), l); err != nil {
		t.Fatal(err)
	}
	run(t, s.Projects[0].Root, "worktree", "repair", "--", r.Trees[0].After)
	if dir, _, err := ResolveChecked(context.Background(), src, func(context.Context, string) error { return context.Canceled }); !errors.Is(err, errRecovery) || dir != "" {
		t.Fatal("opened partially moved data", dir, err)
	}
	still, err := Read(src)
	if err != nil || still.Pending == nil || !still.Pending.RepairStarted {
		t.Fatal("lost recovery state", err)
	}
	if dir, warning, err := Resolve(context.Background(), src); err != nil || warning != "" || dir != dst {
		t.Fatal(dir, warning, err)
	}
}
