package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func worktreeRepo(t testing.TB) (string, func(...string) string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "项目 repo")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	run := func(args ...string) string {
		t.Helper()
		out, err := Run(context.Background(), root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "test")
	run("config", "user.email", "test@example.invalid")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("cache/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "base")
	return root, run
}

func TestRemoveWorktreeAndBranch(t *testing.T) {
	ctx := context.Background()
	root, run := worktreeRepo(t)
	_, common, err := GitDirs(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		branch           string
		unique, upstream bool
	}{{"merged", false, false}, {"unmerged", true, false}, {"pushed", true, true}} {
		branch, unique := tc.branch, tc.unique
		parent, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(parent, "checkout")
		if _, err := AddWorktree(ctx, root, path, branch, "HEAD", false); err != nil {
			t.Fatal(err)
		}
		if unique {
			if _, err := Run(ctx, path, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "unique work"); err != nil {
				t.Fatal(err)
			}
		}
		if tc.upstream {
			// Git's own -d check passes against an upstream that has the
			// work, although main does not.
			run("branch", branch+"-upstream", branch)
			run("branch", "--set-upstream-to="+branch+"-upstream", branch)
		}
		removeErr, branchErr := RemoveWorktreeAndBranch(ctx, root, path, common, "wrong-branch")
		if removeErr == nil || branchErr != nil {
			t.Fatal("stale branch not rejected")
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal("stale branch removed checkout")
		}
		removeErr, branchErr = RemoveWorktreeAndBranch(ctx, root, path, common, branch)
		if removeErr != nil || (branchErr != nil) != unique {
			t.Fatalf("remove=%v branch=%v unique=%v", removeErr, branchErr, unique)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("checkout kept")
		}
		_, err = Run(ctx, root, "show-ref", "--verify", "refs/heads/"+branch)
		if (err == nil) != unique {
			t.Fatalf("branch existence: %v", err)
		}
	}
	run("rev-parse", "main")
}

func TestWorktreeLifecycleAndProtection(t *testing.T) {
	root, run := worktreeRepo(t)
	ctx := context.Background()
	path := filepath.Join(filepath.Dir(root), "分支 space")
	base := run("rev-parse", "HEAD")
	got, err := AddWorktree(ctx, root, path, "feat/中文", "HEAD", false)
	if err != nil || got != base {
		t.Fatalf("create: %q %v", got, err)
	}
	trees, err := Worktrees(ctx, root)
	if err != nil || len(trees) != 2 || trees[1].Branch != "feat/中文" {
		t.Fatalf("list: %+v %v", trees, err)
	}
	local, common, err := GitDirs(ctx, path)
	if err != nil || local == common || filepath.Clean(common) != filepath.Join(root, ".git") {
		t.Fatalf("metadata: %q %q %v", local, common, err)
	}
	if _, err := AddWorktree(ctx, root, path, "another", "HEAD", false); err == nil {
		t.Fatal("overwrote existing destination")
	}
	other := filepath.Join(filepath.Dir(root), "other")
	if _, err := AddWorktree(ctx, root, other, "feat/中文", "HEAD", true); err == nil {
		t.Fatal("checked out a busy branch")
	}
	for _, branch := range []string{"--force", "@{-1}", "../bad", "HEAD", ""} {
		if _, err := AddWorktree(ctx, root, other, branch, "HEAD", false); err == nil {
			t.Fatalf("accepted %q", branch)
		}
	}
	if err := RemoveWorktree(ctx, root, root, common); err == nil {
		t.Fatal("removed primary checkout")
	}
	if err := RemoveWorktree(ctx, root, path, "wrong repo"); err == nil {
		t.Fatal("ignored repository identity")
	}
	run("worktree", "lock", path)
	if err := RemoveWorktree(ctx, root, path, common); err == nil {
		t.Fatal("removed locked checkout")
	}
	run("worktree", "unlock", path)
	if _, err := Run(ctx, path, "switch", "--detach"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, root, path, common); err == nil {
		t.Fatal("removed detached HEAD")
	}
	if _, err := Run(ctx, path, "switch", "feat/中文"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "untracked.txt", "cache/output"} {
		full := filepath.Join(path, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("keep\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RemoveWorktree(ctx, root, path, common); err == nil {
			t.Fatalf("deleted %s", name)
		}
		if name == "a.txt" {
			if _, err := Run(ctx, path, "restore", "a.txt"); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.Remove(full); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Remove(filepath.Join(path, "cache")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, root, path, common); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("directory remains: %v", err)
	}
	if run("rev-parse", "feat/中文") != base {
		t.Fatal("deleted branch")
	}
	if run("status", "--porcelain") != "" {
		t.Fatal("main checkout changed")
	}
}

func TestWorktreeRejectsHiddenIndexEdits(t *testing.T) {
	root, _ := worktreeRepo(t)
	ctx := context.Background()
	path := filepath.Join(filepath.Dir(root), "hidden")
	if _, err := AddWorktree(ctx, root, path, "hidden", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	_, common, _ := GitDirs(ctx, root)
	for _, flag := range []string{"assume-unchanged", "skip-worktree"} {
		if _, err := Run(ctx, path, "update-index", "--"+flag, "a.txt"); err != nil {
			t.Fatal(err)
		}
		if err := RemoveWorktree(ctx, root, path, common); err == nil {
			t.Fatalf("removed with %s", flag)
		}
		if _, err := Run(ctx, path, "update-index", "--no-"+flag, "a.txt"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorktreeSnapshotAndCancelledCreation(t *testing.T) {
	root, run := worktreeRepo(t)
	ctx := context.Background()
	run("branch", "existing")
	path := filepath.Join(filepath.Dir(root), "linked")
	if _, err := AddWorktree(ctx, root, path, "existing", "", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "a.txt"), []byte("linked\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := run("write-tree")
	tree, err := Snapshot(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	text, err := Show(ctx, path, tree, "a.txt")
	if err != nil || text != "linked\n" {
		t.Fatalf("snapshot: %q %v", text, err)
	}
	if run("write-tree") != before || run("status", "--porcelain") != "" {
		t.Fatal("snapshot touched main index")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := AddWorktree(cancelled, root, filepath.Join(filepath.Dir(root), "cancelled"), "cancelled", "HEAD", false); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestWorktreePorcelainIsNulDelimited(t *testing.T) {
	text := "worktree /repo with space\x00HEAD abc\x00branch refs/heads/main\x00\x00worktree /repo\nnewline\x00HEAD def\x00detached\x00locked reason with spaces\x00\x00worktree /gone\x00prunable missing\x00\x00"
	got := parseWorktrees(text)
	if len(got) != 3 || got[1].Path != filepath.Clean("/repo\nnewline") || !got[1].Locked || !got[1].Detached || !got[2].Prunable {
		t.Fatalf("%+v", got)
	}
}

func TestWorktreeCreationDoesNotRunCheckoutHook(t *testing.T) {
	root, run := worktreeRepo(t)
	hooks := filepath.Join(root, ".git", "hooks")
	if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\necho ran > hook-ran\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run("config", "core.hooksPath", hooks)
	path := filepath.Join(filepath.Dir(root), "hooks-disabled")
	if _, err := AddWorktree(context.Background(), root, path, "hooks-disabled", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "hook-ran")); !os.IsNotExist(err) {
		t.Fatalf("hook ran: %v", err)
	}
}
