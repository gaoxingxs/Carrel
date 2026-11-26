package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	if _, err := RemoveWorktree(ctx, root, root, common, nil); err == nil {
		t.Fatal("removed primary checkout")
	}
	if _, err := RemoveWorktree(ctx, root, path, "wrong repo", nil); err == nil {
		t.Fatal("ignored repository identity")
	}
	run("worktree", "lock", path)
	if _, err := RemoveWorktree(ctx, root, path, common, nil); err == nil {
		t.Fatal("removed locked checkout")
	}
	run("worktree", "unlock", path)
	for _, name := range []string{"a.txt", "untracked.txt"} {
		full := filepath.Join(path, name)
		if err := os.WriteFile(full, []byte("keep\n"), 0600); err != nil {
			t.Fatal(err)
		}
		// Changed files stop it even with the ignored ones confirmed.
		var dirty *DirtyWorktreeError
		if _, err := RemoveWorktree(ctx, root, path, common, []string{"cache/"}); !errors.As(err, &dirty) || !slices.Equal(dirty.Changed, []string{name}) {
			t.Fatalf("deleted %s: %v", name, err)
		}
		if name == "a.txt" {
			if _, err := Run(ctx, path, "restore", "a.txt"); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(full); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(path, "cache", "output")
	if err := os.MkdirAll(filepath.Dir(output), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("keep\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Ignored files go only with a removal confirmed for exactly them.
	for _, confirmed := range [][]string{nil, {"other/"}, {"cache/", "other/"}} {
		var dirty *DirtyWorktreeError
		if _, err := RemoveWorktree(ctx, root, path, common, confirmed); !errors.As(err, &dirty) || len(dirty.Changed) > 0 || !slices.Equal(dirty.Ignored, []string{"cache/"}) {
			t.Fatalf("ignored files with %q: %v", confirmed, err)
		}
	}
	branch, err := RemoveWorktree(ctx, root, path, common, []string{"cache/"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("directory remains: %v", err)
	}
	if branch != "feat/中文" || run("rev-parse", "feat/中文") != base {
		t.Fatalf("removal touched branch %q", branch)
	}
	if _, err := DeleteBranch(ctx, root, "--force"); err == nil {
		t.Fatal("accepted an option as a branch")
	}
	if note, err := DeleteBranch(ctx, root, branch); err != nil || !strings.Contains(note, branch) {
		t.Fatalf("branch kept: %q %v", note, err)
	}
	if _, err := Run(ctx, root, "rev-parse", "--verify", "refs/heads/"+branch); err == nil {
		t.Fatal("branch remains")
	}
	if run("status", "--porcelain") != "" {
		t.Fatal("main checkout changed")
	}
}

func TestWorktreeDetachedRemoval(t *testing.T) {
	for _, ref := range []string{"main", "refs/heads/saved", "refs/tags/saved", "refs/remotes/origin/saved", "unreferenced"} {
		t.Run(ref, func(t *testing.T) {
			root, run := worktreeRepo(t)
			ctx := context.Background()
			path := filepath.Join(filepath.Dir(root), "分离 HEAD")
			run("worktree", "add", "--detach", path, "HEAD")
			_, common, err := GitDirs(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if ref != "main" {
				if _, err := Run(ctx, path, "commit", "--allow-empty", "-qm", "detached work"); err != nil {
					t.Fatal(err)
				}
			}
			head, err := Run(ctx, path, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			head = strings.TrimSpace(head)
			if strings.HasPrefix(ref, "refs/") {
				run("update-ref", ref, head)
			}
			if ref == "unreferenced" {
				// A second detached checkout and a deleted branch's reflog
				// cannot substitute for a lasting reference to these commits.
				run("worktree", "add", "--detach", filepath.Join(filepath.Dir(root), "other"), head)
				run("branch", "temporary", head)
				run("branch", "-D", "temporary")
				if _, err := RemoveWorktree(ctx, root, path, common, nil); err == nil {
					t.Fatal("removed detached commits with no branch or tag")
				}
				if _, err := os.Stat(filepath.Join(path, "a.txt")); err != nil {
					t.Fatalf("refused removal changed files: %v", err)
				}
				// Saving the commit is sufficient; no checkout switch needed.
				run("tag", "-a", "recovered", "-m", "keep detached work", head)
			}
			refs := run("show-ref")
			branch, err := RemoveWorktree(ctx, root, path, common, nil)
			if err != nil || branch != "" {
				t.Fatalf("remove detached checkout: branch=%q err=%v", branch, err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("checkout remains: %v", err)
			}
			if run("show-ref") != refs || run("status", "--porcelain") != "" {
				t.Fatal("removal changed refs or main checkout")
			}
		})
	}
}

func TestWorktreeDetachedFilesProtected(t *testing.T) {
	root, run := worktreeRepo(t)
	ctx := context.Background()
	path := filepath.Join(filepath.Dir(root), "detached")
	run("worktree", "add", "--detach", path, "HEAD")
	_, common, err := GitDirs(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, staged := range []bool{false, true} {
		if err := os.WriteFile(filepath.Join(path, "a.txt"), []byte("keep edits\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if staged {
			if _, err := Run(ctx, path, "add", "a.txt"); err != nil {
				t.Fatal(err)
			}
		}
		var dirty *DirtyWorktreeError
		if _, err := RemoveWorktree(ctx, root, path, common, nil); !errors.As(err, &dirty) || !slices.Equal(dirty.Changed, []string{"a.txt"}) {
			t.Fatalf("staged=%v: lost edits or wrong error: %v", staged, err)
		}
	}
	if _, err := Run(ctx, path, "restore", "--staged", "--worktree", "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(path, "cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "cache", "output"), []byte("keep output\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var dirty *DirtyWorktreeError
	if _, err := RemoveWorktree(ctx, root, path, common, nil); !errors.As(err, &dirty) || !slices.Equal(dirty.Ignored, []string{"cache/"}) {
		t.Fatalf("ignored files not protected: %v", err)
	}
	if _, err := RemoveWorktree(ctx, root, path, common, []string{"cache/"}); err != nil {
		t.Fatalf("confirmed ignored files: %v", err)
	}
}

func TestUnmergedCommits(t *testing.T) {
	root, run := worktreeRepo(t)
	ctx := context.Background()
	path := filepath.Join(filepath.Dir(root), "unmerged")
	if _, err := AddWorktree(ctx, root, path, "topic", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	head := run("rev-parse", "--abbrev-ref", "HEAD")
	if n, into, err := UnmergedCommits(ctx, root, "topic"); err != nil || n != 0 || into != head {
		t.Fatalf("merged branch: %d %q %v", n, into, err)
	}
	for range 2 {
		if _, err := Run(ctx, path, "commit", "--allow-empty", "-qm", "wip"); err != nil {
			t.Fatal(err)
		}
	}
	if n, _, err := UnmergedCommits(ctx, root, "topic"); err != nil || n != 2 {
		t.Fatalf("unmerged branch: %d %v", n, err)
	}
	for _, branch := range []string{"", "--all", "missing"} {
		if _, _, err := UnmergedCommits(ctx, root, branch); err == nil {
			t.Fatalf("accepted %q", branch)
		}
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
		if _, err := RemoveWorktree(ctx, root, path, common, nil); err == nil {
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

// A worktree another tool removed, or whose folder was deleted, leaves
// only Git's record: removing it prunes that, and never a folder Git does
// not list.
func TestWorktreeAlreadyGone(t *testing.T) {
	root, run := worktreeRepo(t)
	ctx := context.Background()
	_, common, err := GitDirs(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(root), "gone")
	if _, err := AddWorktree(ctx, root, path, "tool/gone", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveWorktree(ctx, root, path, common, nil); !errors.Is(err, ErrWorktreeGone) {
		t.Fatalf("prunable: %v", err)
	}
	if err := PruneWorktrees(ctx, root); err != nil {
		t.Fatal(err)
	}
	if trees, _ := Worktrees(ctx, root); len(trees) != 1 {
		t.Fatalf("not pruned: %+v", trees)
	}
	if _, err := RemoveWorktree(ctx, root, path, common, nil); !errors.Is(err, ErrWorktreeGone) {
		t.Fatalf("unlisted: %v", err)
	}
	stray := filepath.Join(filepath.Dir(root), "stray")
	if err := os.Mkdir(stray, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveWorktree(ctx, root, stray, common, nil); err == nil || errors.Is(err, ErrWorktreeGone) {
		t.Fatalf("stray folder: %v", err)
	}
	if run("branch", "--list", "tool/gone") == "" {
		t.Fatal("branch removed")
	}
}
