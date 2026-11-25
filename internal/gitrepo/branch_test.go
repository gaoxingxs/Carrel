package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchBranchPreservesChangesAndChecksContext(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	git("config", "core.autocrlf", "false")
	write("a.txt", "main\n")
	git("add", ".")
	git("commit", "-qm", "base")
	git("switch", "-c", "feature/中文")
	write("a.txt", "feature\n")
	git("commit", "-qam", "feature")
	git("switch", "main")
	write("a.txt", "unsaved\n")
	if err := SwitchBranch(ctx, root, "main", "feature/中文"); err == nil {
		t.Fatal("overwrote changes")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(data) != "unsaved\n" {
		t.Fatal("lost changes")
	}
	write("a.txt", "main\n")
	for _, branch := range []string{"--force", "@{-1}", "../bad", "missing", ""} {
		if err := SwitchBranch(ctx, root, "main", branch); err == nil {
			t.Fatalf("accepted %q", branch)
		}
	}
	if err := SwitchBranch(ctx, root, "stale", "feature/中文"); err == nil {
		t.Fatal("accepted stale context")
	}
	if err := SwitchBranch(ctx, root, "main", "feature/中文"); err != nil {
		t.Fatal(err, git("status", "--porcelain=v1"), git("diff", "--", "a.txt"))
	}
	if git("branch", "--show-current") != "feature/中文" {
		t.Fatal("branch unchanged")
	}
	git("worktree", "add", filepath.Join(t.TempDir(), "linked"), "main")
	if err := SwitchBranch(ctx, root, "feature/中文", "main"); err == nil {
		t.Fatal("accepted occupied branch")
	}
}
