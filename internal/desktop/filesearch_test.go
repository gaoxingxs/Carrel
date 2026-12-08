package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestFileSearchFindsAndOpensMatches(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	root := t.TempDir()
	files := map[string]string{
		"main.go":         "package main\n\nfunc main() {\n\tprintln(\"Needle in main\")\n}\n",
		"docs/guide.md":   "# Guide\n\nFind the needle here.\nAnd another needle.\n",
		"docs/unused.txt": "nothing to see\n",
	}
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "files"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	a.showRight = true
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 3 })

	tt.Key(appMod, ui.KeyF)
	publishFrame(tt)
	if a.panel != panelFiles {
		t.Fatal("the shortcut did not show the file panel")
	}
	typeField(t, tt, "Search in files", "needle")
	waitUI(t, tt, func() bool { return !a.fsearch.busy && a.fsearch.res.Matches == 3 })
	if len(a.fsearch.res.Files) != 2 || a.fsearch.res.Files[0].Path != "docs/guide.md" {
		t.Fatalf("files = %+v", a.fsearch.res.Files)
	}
	tt.Advance(time.Second)
	if !tt.HasText("3 results in 2 files") || !tt.HasText("guide.md") {
		t.Fatal("results not shown")
	}
	saveTaskShot(t, tt, "file-search.png")

	// A line opens its file with the match selected.
	click(t, tt, "Line 4: And another needle.")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	if got := a.preview.Doc.state.SelectedText(); got != "needle" {
		t.Fatalf("selected %q", got)
	}
	if pos := a.preview.Doc.state.CursorPos(); pos.Line != 3 {
		t.Fatalf("caret on line %d", pos.Line+1)
	}

	// Folding a file hides its lines.
	before := len(a.searchRows())
	head, ok := tt.AccessByRole(ui.RoleButton, "docs/guide.md")
	if !ok {
		t.Fatal("file heading missing")
	}
	tt.ClickAt(ui.Point{X: head.Bounds.X + head.Bounds.W/2, Y: head.Bounds.Y + head.Bounds.H/2})
	if after := len(a.searchRows()); after != before-2 {
		t.Fatalf("rows %d -> %d", before, after)
	}

	click(t, tt, "Match case")
	waitUI(t, tt, func() bool { return !a.fsearch.busy && a.fsearch.res.Matches == 2 })

	click(t, tt, "Regular expression")
	typeField(t, tt, "Search in files", "(")
	waitUI(t, tt, func() bool { return a.fsearch.err != "" })

	click(t, tt, "Clear")
	publishFrame(tt)
	if a.fsearch.Query != "" || len(a.fsearch.res.Files) != 0 {
		t.Fatal("clear left results")
	}
	if _, ok := tt.Find("main.go"); !ok {
		t.Fatal("the tree did not come back")
	}
}
