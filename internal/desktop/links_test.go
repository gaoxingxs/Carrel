package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"carrel/internal/workspace"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestSplitPlace(t *testing.T) {
	for _, c := range []struct {
		link, name string
		line, col  int
	}{
		{"main.go", "main.go", 0, 0},
		{"main.go:12", "main.go", 12, 0},
		{"internal/view.go:12:5", "internal/view.go", 12, 5},
		{`D:\dev\view.go:7`, `D:\dev\view.go`, 7, 0},
		{`D:\dev\view.go`, `D:\dev\view.go`, 0, 0},
	} {
		name, line, col := splitPlace(c.link)
		if name != c.name || line != c.line || col != c.col {
			t.Errorf("splitPlace(%q) = %q %d %d", c.link, name, line, col)
		}
	}
}

func TestLinkName(t *testing.T) {
	if _, ok := linkName("https://example.com/a.html"); ok {
		t.Error("a web link taken for a file")
	}
	if _, ok := linkName("mailto:a@example.com"); ok {
		t.Error("a mail taken for a file")
	}
	if name, ok := linkName("notes/plan.md:3"); !ok || name != "notes/plan.md:3" {
		t.Errorf("a path changed: %q", name)
	}
	want := filepath.FromSlash("/srv/a b.txt")
	link := "file:///srv/a%20b.txt"
	if runtime.GOOS == "windows" {
		want, link = `D:\dev\a b.txt`, "file:///D:/dev/a%20b.txt"
	}
	if name, ok := linkName(link); !ok || name != want {
		t.Errorf("linkName(%q) = %q, want %q", link, name, want)
	}
}

func TestResolveLink(t *testing.T) {
	root := t.TempDir()
	plan := filepath.Join(root, "notes", "plan.md")
	if err := os.MkdirAll(filepath.Dir(plan), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, []byte("# plan\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := resolveLink("notes/plan.md", []string{"", t.TempDir(), root}, nil); got != plan {
		t.Errorf("relative: %q, want %q", got, plan)
	}
	if got := resolveLink(plan, nil, nil); got != plan {
		t.Errorf("absolute: %q", got)
	}
	if got := resolveLink("notes/none.md", []string{root}, nil); got != "" {
		t.Errorf("a missing file found: %q", got)
	}
	if runtime.GOOS != "windows" {
		return
	}
	// The terminal cuts D:\dev\notes\plan.md down to plan.md, and
	// D:/dev/notes/plan.md down to /dev/notes/plan.md: the whole path is
	// in its text.
	printed := "● Update(" + plan + ")\n  ⎿ wrote 1 line to " + filepath.ToSlash(plan) + ".\n"
	text := func() string { return printed }
	if got := resolveLink("plan.md", nil, text); got != plan {
		t.Errorf("cut to its name: %q, want %q", got, plan)
	}
	tail := filepath.ToSlash(plan)[2:]
	if got := resolveLink(tail, nil, text); got != plan {
		t.Errorf("cut at its drive: %q, want %q", got, plan)
	}
	if got := resolveLink("other.md", nil, text); got != "" {
		t.Errorf("a name not printed found: %q", got)
	}
}

func TestLinkOpensByKind(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		path   string
		system bool
	}{
		{write("page.html", []byte("<html></html>")), true},
		{write("Shot.PNG", []byte("\x89PNG\r\n\x1a\n\x00\x00")), false},
		{write("icon.svg", []byte("<svg/>")), false},
		{write("favicon.ico", []byte("\x00\x00\x01\x00")), true},
		{write("report.pdf", []byte("%PDF-1.7\n\x00\x01")), true},
		{write("main.go", []byte("package main\n")), false},
		{write("README", []byte("plain text\n")), false},
		{dir, true},
	} {
		if got := targetOf(c.path, 0, 0); got.System != c.system {
			t.Errorf("%s: System %v, want %v", filepath.Base(c.path), got.System, c.system)
		}
	}
}

func TestControlClickOpensAPrintedFile(t *testing.T) {
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	source := filepath.Join(p.Root, "main.go")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(p.Root, "index.html")
	if err := os.WriteFile(page, []byte("<html></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	var opened []string
	defer func(f func(string) error) { openSystem = f }(openSystem)
	openSystem = func(path string) error { opened = append(opened, path); return nil }

	id := workspace.ID()
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminal.DarkTheme(), NoBlink: true,
		OpenLink: func(link string) bool { return a.openTerminalLink(id, link) }})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Claude Code", Cwd: p.Root, Name: "终端"})
	a.live[id] = &liveSession{Term: term, Running: true}
	tt := ui.NewTester(func(c *ui.Context) { a.drain(); terminal.View(c, term).Fill() }, 900, 500)
	term.Feed([]byte("main.go:3 holds it\r\nindex.html shows it\r\n"))
	tt.Frame()

	// The second cell of each row is inside the path that starts it.
	cellW, cellH := float32(900), float32(500)
	cols, rows := term.Size()
	cellW, cellH = cellW/float32(cols), cellH/float32(rows)
	tt.ClickAtWith(ui.Cmd, cellW*1.5, cellH*.5)
	waitUI(t, tt, func() bool { return a.docs[source] != nil })
	if d := a.docs[source]; d.state.Selection().Head != len("package main\n\n") {
		t.Errorf("the caret is at %d, not on line 3", d.state.Selection().Head)
	}
	if len(a.fileTabs) != 1 || !strings.EqualFold(a.fileTabs[0].Doc.Path, source) {
		t.Error("the file did not open in a tab")
	}
	tt.ClickAtWith(ui.Cmd, cellW*1.5, cellH*1.5)
	waitUI(t, tt, func() bool { return len(opened) > 0 })
	if opened[0] != page {
		t.Errorf("opened %q with the system, want the page", opened[0])
	}
}
