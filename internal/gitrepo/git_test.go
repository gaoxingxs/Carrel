package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRepositoryStatusDiffGraphAndIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	ctx := context.Background()
	root := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := Run(ctx, root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.invalid")
	write("含 空格.txt", "before\n")
	run("add", ".")
	run("commit", "-m", "initial")
	run("checkout", "-b", "feature")
	write("feature.txt", "feature\n")
	run("add", ".")
	run("commit", "-m", "feature")
	run("checkout", "main")
	write("main.txt", "main\n")
	run("add", ".")
	run("commit", "-m", "main work")
	run("merge", "--no-ff", "feature", "-m", "merge feature")
	history, err := History(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 4 || len(history[0].Parents) != 2 {
		t.Fatalf("real merge parents lost: %+v", history)
	}
	graph := Layout(history)
	if len(graph[0].Edges) != 2 {
		t.Fatal("merge edges missing")
	}
	for _, row := range graph {
		for _, edge := range row.Edges {
			if edge.From < 0 || edge.To < 0 {
				t.Fatal("invalid graph lane")
			}
		}
	}
	write("含 空格.txt", "after\n")
	status, err := ReadStatus(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Changes) != 1 || status.Changes[0].Path != "含 空格.txt" {
		t.Fatalf("status: %+v", status)
	}
	diff, err := Diff(ctx, root, status.Changes[0])
	if err != nil || len(diff) == 0 {
		t.Fatal("diff missing", err)
	}
	if err = Stage(ctx, root, "含 空格.txt"); err != nil {
		t.Fatal(err)
	}
	status, _ = ReadStatus(ctx, root)
	if status.Changes[0].Index != "M" {
		t.Fatal("stage failed")
	}
	if err = Unstage(ctx, root, "含 空格.txt"); err != nil {
		t.Fatal(err)
	}
	status, _ = ReadStatus(ctx, root)
	if status.Changes[0].Worktree != "M" || status.Changes[0].Index != " " {
		t.Fatal("unstage failed")
	}
	run("mv", "main.txt", "renamed file.txt")
	status, _ = ReadStatus(ctx, root)
	found := false
	for _, ch := range status.Changes {
		if ch.Path == "renamed file.txt" && ch.Original == "main.txt" {
			found = true
		}
	}
	if !found {
		t.Fatal("rename path parsed incorrectly")
	}
}

func TestUnbornBranchUnstagePreservesFile(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if _, err := Run(ctx, root, "init"); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(root, "first.txt")
	_ = os.WriteFile(path, []byte("keep me"), 0600)
	if err := Stage(ctx, root, "first.txt"); err != nil {
		t.Fatal(err)
	}
	if err := Unstage(ctx, root, "first.txt"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "keep me" {
		t.Fatal("unstage removed working file")
	}
}

func TestPorcelainZeroHandlesNewlines(t *testing.T) {
	s := ParseStatus("## main\x00R  new\nname\x00old name\x00?? spaced name\x00")
	if len(s.Changes) != 2 || s.Changes[0].Path != "new\nname" || s.Changes[0].Original != "old name" {
		t.Fatalf("bad parse: %+v", s)
	}
}
