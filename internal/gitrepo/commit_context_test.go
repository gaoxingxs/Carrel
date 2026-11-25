package gitrepo

import (
	"context"
	"strings"
	"testing"
)

func TestCommitContextUsesIndexAndChecksIdentity(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	if _, err := ReadCommitContext(ctx, root); err == nil {
		t.Fatal("accepted empty index")
	}
	write("含 空格.txt", "STAGED_ONLY\n")
	git("add", ".")
	write("含 空格.txt", "WORKTREE_PRIVATE\n")
	write("untracked.txt", "UNTRACKED_PRIVATE\n")
	s, err := ReadCommitContext(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	prompt := s.Prompt("zh")
	if !strings.Contains(prompt, "STAGED_ONLY") || strings.Contains(prompt, "WORKTREE_PRIVATE") || strings.Contains(prompt, "UNTRACKED_PRIVATE") || !strings.Contains(prompt, "Simplified Chinese") {
		t.Fatalf("wrong data in prompt: %s", prompt)
	}
	if ok, err := s.Matches(ctx, root); !ok || err != nil {
		t.Fatal("unstaged edits invalidated snapshot", err)
	}
	git("add", "含 空格.txt")
	if ok, _ := s.Matches(ctx, root); ok {
		t.Fatal("index edit not detected")
	}
	git("commit", "-qm", "feat: initial")
	write("含 空格.txt", "next\n")
	git("add", "含 空格.txt")
	s, err = ReadCommitContext(ctx, root)
	if err != nil || !strings.Contains(s.Recent, "feat: initial") {
		t.Fatal(s, err)
	}
	git("switch", "-c", "another")
	if ok, _ := s.Matches(ctx, root); ok {
		t.Fatal("branch change at same HEAD not detected")
	}
	s, err = ReadCommitContext(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	git("commit", "--allow-empty", "--only", "-qm", "new head")
	if ok, _ := s.Matches(ctx, root); ok {
		t.Fatal("HEAD change not detected")
	}
}

func TestCommitContextBoundsLargeDiffAndSummarizesBinary(t *testing.T) {
	ctx := context.Background()
	root, git, write := writeTestRepo(t)
	write("binary.dat", "\x00\x01PRIVATE_BINARY\x00")
	write("large.txt", strings.Repeat("0123456789 large staged diff\n", 200000))
	git("add", ".")
	s, err := ReadCommitContext(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Truncated || len(s.Diff) > 48<<10 || len(s.Stat) > 8<<10 || strings.Contains(s.Diff, "PRIVATE_BINARY") || !strings.Contains(s.Prompt(""), "truncated") {
		t.Fatalf("unexpected context bounds: diff=%d stat=%d truncated=%v", len(s.Diff), len(s.Stat), s.Truncated)
	}
}
