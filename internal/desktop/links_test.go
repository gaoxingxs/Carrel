package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"carrel/internal/workspace"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSplitPlace(t *testing.T) {
	ui.TakeTurn(t)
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
	ui.TakeTurn(t)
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
	ui.TakeTurn(t)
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

func TestResolveWrappedLink(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	target := filepath.Join(root, "internal", "desktop", "very_long_subdir", "dialogs.go")
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package desktop\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Relative path hard-wrapped across two lines with TUI indentation and :line:col on the second line.
	relPrinted := "  ● Edit(internal/desktop/very_long_\n    subdir/dialogs.go:42:7)\n"
	relText := func() string { return relPrinted }
	if got, line, col := resolveLinkPlace("internal/desktop/very_long_", 0, 0, []string{root}, relText); got != target || line != 42 || col != 7 {
		t.Errorf("wrapped relative first half = (%q, %d, %d), want (%q, 42, 7)", got, line, col, target)
	}
	if got, line, col := resolveLinkPlace("subdir/dialogs.go", 42, 7, []string{root}, relText); got != target || line != 42 || col != 7 {
		t.Errorf("wrapped relative second half = (%q, %d, %d), want (%q, 42, 7)", got, line, col, target)
	}

	// Box-bordered 3-line wrapped path.
	boxPrinted := "│ internal/desktop/\n│ very_long_sub\n│ dir/dialogs.go:15\n"
	boxText := func() string { return boxPrinted }
	if got, line, col := resolveLinkPlace("very_long_sub", 0, 0, []string{root}, boxText); got != target || line != 15 || col != 0 {
		t.Errorf("wrapped 3-line middle = (%q, %d, %d), want (%q, 15, 0)", got, line, col, target)
	}

	if runtime.GOOS != "windows" {
		return
	}
	// Windows absolute path hard-wrapped mid-segment across two lines.
	cut := len(target) - len("subdir\\dialogs.go")
	firstHalf, secondHalf := target[:cut], target[cut:]
	winPrinted := "│ " + firstHalf + "\r\n│ " + secondHalf + ":88:3\r\n"
	winText := func() string { return winPrinted }
	if got, line, col := resolveLinkPlace(firstHalf, 0, 0, nil, winText); got != target || line != 88 || col != 3 {
		t.Errorf("wrapped windows first half = (%q, %d, %d), want (%q, 88, 3)", got, line, col, target)
	}
	if got, line, col := resolveLinkPlace("dialogs.go", 88, 3, nil, winText); got != target || line != 88 || col != 3 {
		t.Errorf("wrapped windows filename = (%q, %d, %d), want (%q, 88, 3)", got, line, col, target)
	}
}

func TestFollowLinkChatPaths(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	p := workspace.Project{ID: workspace.ID(), Name: "proj", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	file := filepath.Join(root, "notes", "sample.go")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package notes\n\nfunc hello() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var sysOpened []string
	defer func(f func(string) error) { openSystem = f }(openSystem)
	openSystem = func(path string) error { sysOpened = append(sysOpened, path); return nil }

	tt := newTester(t, a.view, 900, 600)
	doc := &document{Path: filepath.Join(root, "conversation.md")}

	cases := []struct {
		name string
		url  string
		line int
	}{
		{"relative-line", "notes/sample.go:3", 3},
		{"relative-anchor", "notes/sample.go#L3-L4", 3},
		{"file-url-anchor", "file:///" + strings.TrimPrefix(filepath.ToSlash(file), "/") + "#L3", 3},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases,
			struct {
				name string
				url  string
				line int
			}{"leading-slash-drive", "/" + filepath.ToSlash(file) + ":3", 3},
		)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			delete(a.docs, file)
			a.preview = nil
			a.followLink(doc, tc.url)
			waitUI(t, tt, func() bool { return a.docs[file] != nil })
			if len(sysOpened) != 0 {
				t.Fatalf("unexpected system open: %v", sysOpened)
			}
			if got := a.docs[file].state.Selection().Head; got != len("package notes\n\n") {
				t.Errorf("caret at %d, want line 3 (%d)", got, len("package notes\n\n"))
			}
		})
	}

	// Missing file notifies instead of opening Explorer / a directory.
	a.message = ""
	a.followLink(doc, "notes/does-not-exist.go:9")
	waitUI(t, tt, func() bool { return a.message != "" })
	if len(sysOpened) != 0 {
		t.Fatalf("missing file triggered system open: %v", sysOpened)
	}
}

func TestLinkOpensByKind(t *testing.T) {
	ui.TakeTurn(t)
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
	ui.TakeTurn(t)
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
	tt := newTester(t, func() { mountTestApp(a); terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill)) }, 900, 500)
	term.Feed([]byte("main.go:3 holds it\r\nindex.html shows it\r\n"))
	publishFrame(tt)

	// The second cell of each row is inside the path that starts it.
	cellW, cellH := float32(900), float32(500)
	cols, rows := term.Size()
	cellW, cellH = cellW/float32(cols), cellH/float32(rows)
	tt.Press(ui.Point{X: cellW * 1.5, Y: cellH * .5}, ui.Cmd)
	tt.Release(ui.Point{X: cellW * 1.5, Y: cellH * .5})
	waitUI(t, tt, func() bool { return a.docs[source] != nil })
	if d := a.docs[source]; d.state.Selection().Head != len("package main\n\n") {
		t.Errorf("the caret is at %d, not on line 3", d.state.Selection().Head)
	}
	if len(a.fileTabs) != 1 || !strings.EqualFold(a.fileTabs[0].Doc.Path, source) {
		t.Error("the file did not open in a tab")
	}
	tt.Press(ui.Point{X: cellW * 1.5, Y: cellH * 1.5}, ui.Cmd)
	tt.Release(ui.Point{X: cellW * 1.5, Y: cellH * 1.5})
	waitUI(t, tt, func() bool { return len(opened) > 0 })
	if opened[0] != page {
		t.Errorf("opened %q with the system, want the page", opened[0])
	}
}
