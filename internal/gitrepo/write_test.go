package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestRepo(t *testing.T) (string, func(...string) string, func(string, string)) {
	t.Helper()
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := Run(context.Background(), root, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return strings.TrimSpace(out)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "Carrel test")
	git("config", "user.email", "carrel@example.invalid")
	git("config", "commit.gpgsign", "false")
	return root, git, write
}

func TestCommitWaitsForSlowHook(t *testing.T) {
	if os.Getenv("CARREL_TEST_SLOW_GIT") != "1" {
		t.Skip("opt in to a hook longer than the former two-minute deadline")
	}
	root, git, write := writeTestRepo(t)
	write("a.txt", "hook test\n")
	git("add", ".")
	hooks := t.TempDir()
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nsleep 125\n"), 0700); err != nil {
		t.Fatal(err)
	}
	git("config", "core.hooksPath", filepath.ToSlash(hooks))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := CommitStaged(ctx, root, "waited for hook"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "index.lock")); !os.IsNotExist(err) {
		t.Fatal("commit left index.lock", err)
	}
	if got := git("log", "-1", "--format=%s"); got != "waited for hook" {
		t.Fatal(got)
	}
}

func TestUntimedGitStillHonorsCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runInput(ctx, 0, t.TempDir(), nil, nil, "status"); err != context.Canceled {
		t.Fatalf("cancellation ignored: %v", err)
	}
}

func TestCommitStagedPreservesUnstagedAndMessage(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	write("含 空格.txt", "staged\n")
	git("add", ".")
	write("含 空格.txt", "unstaged\n")
	write("untracked.txt", "keep\n")
	message := "fix: 修复提交 'quotes'\n\nKeep `literal` and $(literal) as text."
	if err := CommitStaged(ctx, root, message); err != nil {
		t.Fatal(err)
	}
	if got := git("log", "-1", "--format=%B"); got != message {
		t.Fatalf("message changed: %q", got)
	}
	if got := git("show", "HEAD:含 空格.txt"); got != "staged" {
		t.Fatalf("committed working copy: %q", got)
	}
	if got := git("ls-tree", "--name-only", "HEAD"); got != "含 空格.txt" {
		t.Fatalf("untracked file committed: %q", got)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "含 空格.txt")); string(data) != "unstaged\n" {
		t.Fatal("working copy changed")
	}
	head := git("rev-parse", "HEAD")
	if err := CommitStaged(ctx, root, ""); err == nil {
		t.Fatal("empty message accepted")
	}
	if err := CommitStaged(ctx, root, "nothing staged"); err == nil || git("rev-parse", "HEAD") != head {
		t.Fatal("committed without staged changes")
	}
	if err := StageAll(ctx, root); err != nil {
		t.Fatal(err)
	}
	hooks := t.TempDir()
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\necho 'fixture rejects commit' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	git("config", "core.hooksPath", filepath.ToSlash(hooks))
	if err := CommitStaged(ctx, root, "hook rejection"); err == nil || !strings.Contains(err.Error(), "fixture rejects commit") || git("rev-parse", "HEAD") != head {
		t.Fatalf("commit hook bypassed: %v", err)
	}
	status, err := ReadStatus(ctx, root)
	if err != nil || len(status.Changes) != 2 || !status.Changes[0].Staged() || !status.Changes[1].Staged() {
		t.Fatalf("failed commit lost staged files: %+v %v", status, err)
	}
}

func TestPushPublishesOnlySelectedBranchAndRejectsDivergence(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	write("a.txt", "base\n")
	git("add", ".")
	git("commit", "-qm", "base")
	if _, err := ReadPushPlan(ctx, root); err == nil {
		t.Fatal("missing remote accepted")
	}
	origin := t.TempDir()
	remote := func(args ...string) string {
		t.Helper()
		out, err := Run(ctx, origin, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	remote("init", "--bare")
	git("remote", "add", "origin", origin)
	git("branch", "private")
	git("tag", "-a", "private-tag", "-m", "keep local")
	// Explicit refspecs must still be narrow with broad user defaults.
	git("config", "remote.origin.mirror", "true")
	git("config", "push.followTags", "true")
	p, err := ReadPushPlan(ctx, root)
	if err != nil || p.Branch != "main" || p.Remote != "origin" || !p.SetUpstream {
		t.Fatalf("initial plan %+v %v", p, err)
	}
	p.Target = "review/topic"
	if err = Push(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	if refs := remote("for-each-ref", "--format=%(refname)"); refs != "refs/heads/review/topic" {
		t.Fatalf("pushed unexpected refs: %q", refs)
	}
	p, err = ReadPushPlan(ctx, root)
	if err != nil || p.Target != "review/topic" || p.SetUpstream {
		t.Fatalf("upstream not preserved: %+v %v", p, err)
	}
	git("checkout", "-q", "private")
	if err = Push(ctx, root, p); err == nil {
		t.Fatal("changed checkout pushed")
	}
	git("checkout", "-q", "main")
	git("checkout", "--detach", "-q")
	if _, err = ReadPushPlan(ctx, root); err == nil {
		t.Fatal("detached HEAD accepted")
	}
	git("checkout", "-q", "main")
	write("a.txt", "local\n")
	git("add", ".")
	git("commit", "-qm", "local")
	if err = Push(ctx, root, p); err == nil {
		t.Fatal("changed HEAD pushed without a new preview")
	}
	// Advance the same remote branch independently.
	_, otherGit, otherWrite := writeTestRepo(t)
	otherGit("fetch", origin, "refs/heads/review/topic")
	otherGit("reset", "--hard", "FETCH_HEAD")
	otherWrite("b.txt", "remote\n")
	otherGit("add", ".")
	otherGit("commit", "-qm", "remote")
	otherGit("push", origin, "HEAD:refs/heads/review/topic")
	remoteHead := remote("rev-parse", "refs/heads/review/topic")
	p, err = ReadPushPlan(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err = Push(ctx, root, p); err == nil {
		t.Fatal("divergent branch force pushed")
	}
	if got := remote("rev-parse", "refs/heads/review/topic"); got != remoteHead {
		t.Fatal("rejected push changed remote")
	}
	p.Target = "bad:ref"
	if err = Push(ctx, root, p); err == nil {
		t.Fatal("invalid destination accepted")
	}
}

func TestCommitStagedRejectsUnresolvedIndex(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	write("conflict.txt", "base\n")
	git("add", ".")
	git("commit", "-qm", "base")
	head := git("rev-parse", "HEAD")
	blob := git("rev-parse", "HEAD:conflict.txt")
	git("update-index", "--force-remove", "conflict.txt")
	index := "100644 " + blob + " 1\tconflict.txt\n100644 " + blob + " 2\tconflict.txt\n100644 " + blob + " 3\tconflict.txt\n"
	if _, err := runInput(ctx, 12*time.Second, root, nil, strings.NewReader(index), "update-index", "--index-info"); err != nil {
		t.Fatal(err)
	}
	write("ready.txt", "staged alongside conflict\n")
	git("add", "ready.txt")
	if err := CommitStaged(ctx, root, "must not commit"); err == nil || git("rev-parse", "HEAD") != head {
		t.Fatalf("conflicted index committed: %v", err)
	}
}
