package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mergeFixture(t *testing.T) (string, string, func(...string) string, func(...string) string) {
	t.Helper()
	root, git := worktreeRepo(t)
	source := filepath.Join(filepath.Dir(root), "任务 worktree")
	if _, err := AddWorktree(context.Background(), root, source, "task/example", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	taskGit := func(args ...string) string {
		t.Helper()
		out, err := Run(context.Background(), source, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	return root, source, git, taskGit
}

func TestTaskMergePreservesBothBranchesAndRejectsStalePreview(t *testing.T) {
	ctx := context.Background()
	root, source, git, taskGit := mergeFixture(t)
	if err := os.WriteFile(filepath.Join(source, "task.txt"), []byte("task work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	taskGit("add", "task.txt")
	taskGit("commit", "-qm", "task change")
	plan, err := ReadMergePlan(ctx, root, source)
	if err != nil || plan.Ahead != 1 || len(plan.Files) != 1 {
		t.Fatalf("preview %+v %v", plan, err)
	}
	git("commit", "--allow-empty", "-qm", "main advanced")
	before := git("rev-parse", "HEAD")
	if _, err := MergeWorktree(ctx, plan, "stale preview"); err == nil || git("rev-parse", "HEAD") != before {
		t.Fatal("accepted changed target")
	}
	plan, err = ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "pending.txt"), []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, plan, "dirty source"); err == nil {
		t.Fatal("silently omitted uncommitted task files")
	}
	taskGit("add", "pending.txt")
	taskGit("commit", "-qm", "more work")
	if _, err := MergeWorktree(ctx, plan, "changed source"); err == nil {
		t.Fatal("accepted changed source")
	}
	plan, err = ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	head, err := MergeWorktree(ctx, plan, "Merge 中文\n\nKeep both histories")
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(git("rev-list", "--parents", "-n", "1", head))) != 3 {
		t.Fatal("merge did not preserve two parents")
	}
	if taskGit("rev-parse", "HEAD") != plan.SourceHead {
		t.Fatal("rewrote source branch")
	}
	if _, err := os.Stat(filepath.Join(source, "pending.txt")); err != nil {
		t.Fatal("removed source worktree")
	}
	if got := git("show", "HEAD:pending.txt"); got != "keep me" {
		t.Fatal("lost task changes")
	}
	after, err := ReadMergePlan(ctx, root, source)
	if err != nil || after.Ahead != 0 {
		t.Fatalf("not merged %+v %v", after, err)
	}
	if again, err := MergeWorktree(ctx, after, "already merged"); err != nil || again != head {
		t.Fatal("duplicate merge created a commit")
	}
}

func TestTaskMergeConflictsFinishAndOwnedAbort(t *testing.T) {
	ctx := context.Background()
	root, source, git, taskGit := mergeFixture(t)
	for _, item := range []struct {
		path, text string
		run        func(...string) string
	}{{source, "task\n", taskGit}, {root, "main\n", git}} {
		if err := os.WriteFile(filepath.Join(item.path, "a.txt"), []byte(item.text), 0600); err != nil {
			t.Fatal(err)
		}
		item.run("add", "a.txt")
		item.run("commit", "-qm", item.text)
	}
	plan, err := ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, plan, "conflicting merge"); err == nil {
		t.Fatal("conflict marked merged")
	}
	pending, err := ReadMergePlan(ctx, root, source)
	if err != nil || len(pending.Conflicts) != 1 || pending.MergeHead != plan.SourceHead {
		t.Fatalf("lost conflict %+v %v", pending, err)
	}
	if _, err := FinishTaskMerge(ctx, plan, "unresolved"); err == nil {
		t.Fatal("committed unresolved conflict")
	}
	wrong := plan
	wrong.SourceHead = plan.TargetHead
	if err := AbortTaskMerge(ctx, wrong); err == nil {
		t.Fatal("aborted another merge")
	}
	if err := AbortTaskMerge(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if git("rev-parse", "HEAD") != plan.TargetHead {
		t.Fatal("abort moved target")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "a.txt")); strings.TrimSpace(string(data)) != "main" {
		t.Fatalf("abort lost target: %q", data)
	}
	if _, err := MergeWorktree(ctx, plan, "retry merge"); err == nil {
		t.Fatal("expected conflict")
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main and task\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	if _, err := FinishTaskMerge(ctx, plan, "resolved together"); err != nil {
		t.Fatal(err)
	}
	if git("show", "HEAD:a.txt") != "main and task" {
		t.Fatal("lost conflict resolution")
	}
	if err := AbortTaskMerge(ctx, plan); err == nil {
		t.Fatal("aborted a completed merge")
	}
}

func TestTaskMergeProtectsDirtyTargetAndIgnoredFiles(t *testing.T) {
	ctx := context.Background()
	root, source, git, taskGit := mergeFixture(t)
	if err := os.MkdirAll(filepath.Join(source, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "cache", "local.txt"), []byte("task tracked file"), 0600); err != nil {
		t.Fatal(err)
	}
	taskGit("add", "-f", "cache/local.txt")
	taskGit("commit", "-qm", "tracked cache")
	plan, err := ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("unsaved user work"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, plan, "dirty root"); err == nil {
		t.Fatal("accepted dirty root")
	}
	git("add", "a.txt")
	git("commit", "-qm", "keep user work")
	if err := os.MkdirAll(filepath.Join(root, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cache", "local.txt"), []byte("user ignored file"), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err = ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, plan, "ignored collision"); err == nil {
		t.Fatal("overwrote ignored file")
	}
	data, _ := os.ReadFile(filepath.Join(root, "cache", "local.txt"))
	if string(data) != "user ignored file" || git("rev-parse", "HEAD") != plan.TargetHead {
		t.Fatal("changed target on failure")
	}
}

func TestTaskMergeHookFailureCanResume(t *testing.T) {
	ctx := context.Background()
	root, source, git, taskGit := mergeFixture(t)
	taskGit("commit", "--allow-empty", "-qm", "task ready")
	hooks := t.TempDir()
	hook := filepath.Join(hooks, "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'review hook rejected' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	git("config", "core.hooksPath", filepath.ToSlash(hooks))
	plan, err := ReadMergePlan(ctx, root, source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MergeWorktree(ctx, plan, "merge task"); err == nil || !strings.Contains(err.Error(), "review hook rejected") {
		t.Fatalf("commit hook was bypassed: %v", err)
	}
	pending, err := ReadMergePlan(ctx, root, source)
	if err != nil || pending.MergeHead != plan.SourceHead || pending.TargetHead != plan.TargetHead {
		t.Fatalf("hook failure lost recoverable merge: %+v %v", pending, err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := FinishTaskMerge(ctx, plan, "approved after hook fix"); err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(git("rev-list", "--parents", "-n", "1", "HEAD"))) != 3 {
		t.Fatal("resume lost merge ancestry")
	}
}
