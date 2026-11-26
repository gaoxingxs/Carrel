package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangeIndexLiteralPathsAndUnborn(t *testing.T) {
	root, git, write := writeTestRepo(t)
	write("[ab].txt", "staged\n")
	write("a.txt", "unselected\n")
	write("中文 space.txt", "unicode\n")
	ctx := context.Background()
	files := []Change{{Path: "[ab].txt", Index: "?", Worktree: "?"}, {Path: "中文 space.txt", Index: "?", Worktree: "?"}}
	if err := ChangeIndex(ctx, root, files, true); err != nil {
		t.Fatal(err)
	}
	if got := git("ls-files", "-z"); strings.Contains(got, "\x00a.txt") || !strings.Contains(got, "[ab].txt") || !strings.Contains(got, "中文 space.txt") {
		t.Fatal(got)
	}
	write("[ab].txt", "later edits\n")
	if err := ChangeIndex(ctx, root, files, false); err != nil {
		t.Fatal(err)
	}
	if got := git("ls-files"); got != "" {
		t.Fatal("initial index not cleared", got)
	}
	if got, err := os.ReadFile(filepath.Join(root, "[ab].txt")); err != nil || string(got) != "later edits\n" {
		t.Fatal("working file changed", string(got), err)
	}
}

func TestChangeIndexRenameAndDeletion(t *testing.T) {
	root, git, write := writeTestRepo(t)
	write("old.txt", "original\n")
	write("deleted.txt", "remove\n")
	git("add", ".")
	git("commit", "-qm", "base")
	git("mv", "old.txt", "new.txt")
	if err := os.Remove(filepath.Join(root, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	git("add", "deleted.txt")
	status, err := ReadStatus(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ChangeIndex(context.Background(), root, status.Changes, false); err != nil {
		t.Fatal(err)
	}
	if out := git("diff", "--cached", "--name-only"); out != "" {
		t.Fatal("rename or deletion still staged", out)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "old.txt")); !os.IsNotExist(err) {
		t.Fatal("unstage restored working file")
	}
}

func TestChangeIndexPathsRelativeToRepository(t *testing.T) {
	root, git, write := writeTestRepo(t)
	write("a.txt", "base\n")
	git("add", ".")
	git("commit", "-qm", "base")
	write("a.txt", "staged\n")
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := ChangeIndex(context.Background(), sub, []Change{{Path: "a.txt"}}, true); err != nil {
		t.Fatal(err)
	}
	if got := git("show", ":a.txt"); got != "staged" {
		t.Fatal(got)
	}
}
