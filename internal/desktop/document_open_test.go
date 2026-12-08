package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFilePopupOpenDefault(t *testing.T) {
	ui.TakeTurn(t)
	for _, name := range []string{"页面 #1.html", "notes.txt", "picture.png"} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			a.state.FilePopup = true
			a.state.AutoSave = false
			path := filepath.Join(t.TempDir(), name)
			body := []byte("<h1>Saved file</h1>")
			if filepath.Ext(name) == ".png" {
				body = testPNG(t, 80, 60)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			opened := make(chan string, 1)
			original := openSystem
			openSystem = func(path string) error { opened <- path; return nil }
			t.Cleanup(func() { openSystem = original })
			tt := newTester(t, a.view, 1200, 780)
			a.openDocument(path, name, nil)
			waitUI(t, tt, func() bool { return a.popup != nil })
			d := a.popup.Doc
			if d.pic == nil {
				d.state.Buffer.Edit(editor.Edit{Text: "unsaved "})
			}
			tt.Advance(time.Second)
			click(t, tt, T("Open with default app"))
			select {
			case got := <-opened:
				if got != path {
					t.Fatalf("opened %q, want %q", got, path)
				}
			case <-time.After(time.Second):
				t.Fatal("default app was not called")
			}
			if a.popup == nil || d.pic == nil && !d.dirty() {
				t.Fatal("opening externally lost the popup or unsaved edits")
			}
			if saved, err := os.ReadFile(path); err != nil || string(saved) != string(body) {
				t.Fatal("opening externally wrote the editor contents")
			}
			if filepath.Ext(name) == ".html" {
				saveShot(t, tt, "file-popup-open-default.png")
			}
		})
	}
}

func TestFilePopupOpenDefaultUnavailable(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	d := a.newDocument(workspace.File{Path: filepath.Join(t.TempDir(), "page.html"), Missing: true})
	a.state.FilePopup = true
	a.showDocument(&preview{Title: "page.html", Doc: d})
	tt := newTester(t, a.view, 1200, 780)
	tt.Advance(time.Second)
	button, ok := tt.AccessByRole(ui.RoleButton, T("Open with default app"))
	if !ok || !button.Disabled {
		t.Fatal("deleted file can be opened")
	}
	d.rev = "abc123"
	publishFrame(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, T("Open with default app")); ok {
		t.Fatal("commit snapshot offers to open the working copy")
	}
	d.rev, d.file.Missing = "", false
	original := openSystem
	openSystem = func(string) error { return errors.New("no default application") }
	t.Cleanup(func() { openSystem = original })
	publishFrame(tt)
	click(t, tt, T("Open with default app"))
	waitUI(t, tt, func() bool { return a.message == "no default application" })
}

func TestMarkdownPreviewUsesConfiguredMonoFont(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.TerminalFont = "JetBrains Mono"
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("Use `go test` here.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1000, 700)
	a.openDocument(path, "notes.md", nil)
	waitUI(t, tt, func() bool { return a.docs[path] != nil && a.docs[path].md != nil })
	d := a.docs[path]
	if d.md.Theme == nil || d.md.Theme.CodeFont != a.monoFont() {
		t.Fatalf("markdown preview CodeFont = %v, want %q", d.md.Theme, a.monoFont())
	}
	a.state.TerminalFont = "Fira Code"
	publishFrame(tt)
	if d.md.Theme.CodeFont != a.monoFont() {
		t.Fatalf("markdown preview CodeFont did not update: got %q, want %q", d.md.Theme.CodeFont, a.monoFont())
	}
}
