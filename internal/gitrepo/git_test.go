package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
	// A path with spaces and Chinese reads back at HEAD.
	if old, err := Show(ctx, root, "HEAD", status.Changes[0].Path); err != nil || old == "after\n" || old == "" {
		t.Fatalf("show: %q %v", old, err)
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

func TestSnapshotSeesOnlyLaterChanges(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	git := func(args ...string) string {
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
	git("init", "-b", "main")
	git("config", "user.name", "t")
	git("config", "user.email", "t@example.invalid")
	write(".gitignore", "*.log\n")
	for _, f := range []string{"a.txt", "b.txt", "c.txt", "r.txt"} {
		write(f, f+" original\n")
	}
	git("add", ".")
	git("commit", "-m", "init")
	// The person's own work before the agent starts.
	write("a.txt", "a edited by the person\n")
	write("mine.txt", "untracked before\n")
	git("add", "a.txt")
	status := git("status", "--porcelain")
	base, err := Snapshot(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := git("status", "--porcelain"); got != status {
		t.Fatalf("snapshot changed the index or files:\n%s\nvs\n%s", got, status)
	}
	// The agent's work.
	write("b.txt", "b changed by the agent\n")
	write("new.txt", "created by the agent\n")
	write("debug.log", "ignored\n")
	_ = os.Remove(filepath.Join(root, "c.txt"))
	_ = os.Rename(filepath.Join(root, "r.txt"), filepath.Join(root, "renamed.txt"))

	changes, now, err := ChangedSince(ctx, root, base)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ch := range changes {
		got[ch.Path] = ch.Index + ch.Original
	}
	want := map[string]string{"b.txt": "M", "new.txt": "A", "c.txt": "D", "renamed.txt": "Rr.txt"}
	if len(got) != len(want) {
		t.Fatalf("changes: %v", got)
	}
	for path, w := range want {
		if got[path] != w {
			t.Fatalf("%s: %q, all %v", path, got[path], got)
		}
	}
	before, err := Show(ctx, root, base, "b.txt")
	after, err2 := Show(ctx, root, now, "b.txt")
	if err != nil || err2 != nil || strings.Contains(before, "b changed by the agent") || !strings.Contains(after, "b changed by the agent") {
		t.Fatalf("snapshots: %v %v\n%s\n%s", err, err2, before, after)
	}
}

func TestReadCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	ctx := context.Background()
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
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
	write("a.txt", "a\n")
	write("old 名.txt", "rename me, as I am long enough to be found again\n")
	run("add", ".")
	run("commit", "-m", "initial")
	write("a.txt", "a2\n")
	write("b.txt", "b\n")
	run("mv", "old 名.txt", "new 名.txt")
	run("add", ".")
	run("commit", "-m", "second\n\nThe body,\nover two lines.")
	history, err := History(ctx, root)
	if err != nil || len(history) != 2 {
		t.Fatal(history, err)
	}
	d, err := ReadCommit(ctx, root, history[0])
	if err != nil {
		t.Fatal(err)
	}
	if d.Email != "test@example.invalid" || d.Message != "second\n\nThe body,\nover two lines." {
		t.Fatalf("message: %+v", d)
	}
	got := map[string]Change{}
	for _, f := range d.Files {
		got[f.Path] = f
	}
	if len(got) != 3 || got["a.txt"].Index != "M" || got["b.txt"].Index != "A" || got["new 名.txt"].Index != "R" || got["new 名.txt"].Original != "old 名.txt" {
		t.Fatalf("files: %+v", d.Files)
	}
	// The first commit changes from nothing.
	if d, err = ReadCommit(ctx, root, history[1]); err != nil || len(d.Files) != 2 || d.Files[0].Index != "A" {
		t.Fatalf("root commit: %+v %v", d, err)
	}
}

func TestRepositoriesOneLevelDown(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	ctx := context.Background()
	base := t.TempDir()
	if _, err := Toplevel(ctx, base); err == nil {
		t.Skip("the temporary folder is inside a repository")
	}
	for _, dir := range []string{"b", "a", "plain", filepath.Join("deep", "c")} {
		full := filepath.Join(base, dir)
		if err := os.MkdirAll(full, 0700); err != nil {
			t.Fatal(err)
		}
		if dir != "plain" {
			if _, err := Run(ctx, full, "init", "-q"); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := Repositories(ctx, base)
	if want := []string{filepath.Join(base, "a"), filepath.Join(base, "b")}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("repositories under a plain folder = %v, want %v", got, want)
	}
	if got = Repositories(ctx, filepath.Join(base, "a")); len(got) != 1 || got[0] != filepath.Join(base, "a") {
		t.Fatalf("a repository's own = %v", got)
	}
	if got = Repositories(ctx, filepath.Join(base, "plain")); len(got) != 0 {
		t.Fatalf("a folder with none = %v", got)
	}
}

func TestParseRefsFullAndShort(t *testing.T) {
	got := ParseRefs("HEAD -> refs/heads/main, refs/remotes/origin/main, refs/remotes/origin/HEAD, tag: refs/tags/v1.0, refs/heads/feat/x, refs/stash")
	want := []Ref{{"main", RefHead}, {"origin/main", RefRemote}, {"v1.0", RefTag}, {"feat/x", RefBranch}, {"stash", RefOther}}
	if !slices.Equal(got, want) {
		t.Fatalf("full: %v", got)
	}
	if got := ParseRefs("HEAD -> main, tag: v2"); !slices.Equal(got, []Ref{{"main", RefHead}, {"v2", RefTag}}) {
		t.Fatalf("short: %v", got)
	}
	if ParseRefs("") != nil {
		t.Fatal("refs read from nothing")
	}
}
