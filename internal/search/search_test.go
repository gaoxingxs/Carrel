package search

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
)

func put(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, roots []string, o Options) Result {
	t.Helper()
	res, err := Run(context.Background(), roots, o, gitrepo.ListFiles, time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func paths(r Result) []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Path)
	}
	return out
}

func TestSearchFolderWithoutGit(t *testing.T) {
	root := t.TempDir()
	put(t, root, "a.go", "package a\n\nfunc Hello() {}\n\thello again\r\n")
	put(t, root, "sub/b.txt", "nothing\nHELLO there\n")
	put(t, root, "node_modules/x/c.js", "hello")
	put(t, root, "bin.dat", "hello\x00world")
	res := run(t, []string{root}, Options{Query: "hello"})
	if got := strings.Join(paths(res), ","); got != "a.go,sub/b.txt" {
		t.Fatalf("files = %s", got)
	}
	a := res.Files[0].Matches
	if len(a) != 2 || a[0].Line != 3 || a[1].Line != 4 || a[1].Text != "hello again" || a[1].Col != 1 {
		t.Fatalf("a.go matches = %+v", a)
	}
	if m := a[0]; m.Text[m.Start:m.End] != "Hello" {
		t.Fatalf("highlight = %q", m.Text[m.Start:m.End])
	}
	if res.Matches != 3 {
		t.Fatalf("matches = %d", res.Matches)
	}
	if got := run(t, []string{root}, Options{Query: "hello", CaseSensitive: true}); strings.Join(paths(got), ",") != "a.go" || got.Matches != 1 {
		t.Fatalf("case-sensitive = %+v", got)
	}
	if got := run(t, []string{root}, Options{Query: "^func \\w+", Regex: true}); got.Matches != 1 || got.Files[0].Matches[0].Line != 3 {
		t.Fatalf("regex = %+v", got)
	}
	if _, err := Run(context.Background(), []string{root}, Options{Query: "(", Regex: true}, nil, 0, nil); err == nil {
		t.Fatal("a bad pattern searched")
	}
}

func TestSearchUnicodeIgnoresCase(t *testing.T) {
	root := t.TempDir()
	put(t, root, "zh.md", "第一行\n你好 ÄBC 世界\n")
	res := run(t, []string{root}, Options{Query: "äbc"})
	if res.Matches != 1 {
		t.Fatalf("matches = %d", res.Matches)
	}
	m := res.Files[0].Matches[0]
	if m.Line != 2 || m.Text[m.Start:m.End] != "ÄBC" {
		t.Fatalf("match = %+v", m)
	}
}

func TestSearchFollowsGitIgnore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	put(t, root, ".gitignore", "build/\n*.log\n")
	put(t, root, "tracked.go", "needle\n")
	put(t, root, "new.txt", "a needle\n")
	put(t, root, "build/out.go", "needle\n")
	put(t, root, "debug.log", "needle\n")
	git("add", "tracked.go")
	res := run(t, []string{root}, Options{Query: "needle"})
	if got := strings.Join(paths(res), ","); got != "new.txt,tracked.go" {
		t.Fatalf("files = %s", got)
	}
	// A folder under the repository's root lists only its own files.
	put(t, root, "pkg/inner.go", "needle\n")
	res = run(t, []string{filepath.Join(root, "pkg")}, Options{Query: "needle"})
	if got := strings.Join(paths(res), ","); got != "inner.go" {
		t.Fatalf("sub-folder files = %s", got)
	}
}

func TestSearchStopsAtLimit(t *testing.T) {
	root := t.TempDir()
	put(t, root, "many.txt", strings.Repeat("x\n", maxPerFile*2))
	for i := range MaxMatches/maxPerFile + 2 {
		put(t, root, filepath.Join("d", string(rune('a'+i))+".txt"), strings.Repeat("x\n", maxPerFile))
	}
	res := run(t, []string{root}, Options{Query: "x"})
	if !res.Truncated || res.Matches != MaxMatches {
		t.Fatalf("truncated = %v, matches = %d", res.Truncated, res.Matches)
	}
	for _, f := range res.Files {
		if len(f.Matches) > maxPerFile {
			t.Fatalf("%s has %d matches", f.Path, len(f.Matches))
		}
	}
}

func TestSearchCancels(t *testing.T) {
	root := t.TempDir()
	put(t, root, "a.txt", "x")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, []string{root}, Options{Query: "x"}, nil, 0, nil); err == nil {
		t.Fatal("a cancelled search reported no error")
	}
}

func TestPreviewWindowsLongLines(t *testing.T) {
	line := strings.Repeat("a", 500) + "NEEDLE" + strings.Repeat("b", 500)
	m := preview([]byte(line), 500, 506, 7)
	if m.Text[m.Start:m.End] != "NEEDLE" || len(m.Text) > previewLen*2+10 || !strings.HasPrefix(m.Text, "…") || !strings.HasSuffix(m.Text, "…") {
		t.Fatalf("preview = %q %d %d", m.Text, m.Start, m.End)
	}
	if m.Col != 500 || m.Line != 7 {
		t.Fatalf("position = %d:%d", m.Line, m.Col)
	}
}

func BenchmarkSearchLiteral(b *testing.B) {
	root := b.TempDir()
	text := strings.Repeat("the quick brown fox jumps over the lazy dog\n", 2000)
	for i := range 400 {
		p := filepath.Join(root, "d", string(rune('a'+i%26)), strings.Repeat("f", 1+i/26)+".txt")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(text+"needle\n"), 0o644)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := Run(context.Background(), []string{root}, Options{Query: "NEEDLE"}, nil, time.Second, nil); err != nil {
			b.Fatal(err)
		}
	}
}
