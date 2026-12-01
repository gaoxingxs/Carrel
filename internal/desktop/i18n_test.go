package desktop

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestChatContextMenusFollowLanguage(t *testing.T) {
	a, id, _ := chatFixture(t, 1)
	t.Cleanup(func() { i18n.Set("zh") })
	tt := ui.NewTester(a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 1)
	question := "Question 1: preserve the CLI and improve navigation"
	for _, code := range []string{"zh", "en", "zh"} {
		a.setLanguage(code)
		a.settingsOpen = false
		// A Tester has its own window locale, independent of mygo.App.
		tt.SetLocale(nativeLocale())
		selectAll := "Select All"
		if code == "zh" {
			selectAll = "全选"
		}
		if err := tt.RightClick(question); err != nil {
			t.Fatal(err)
		}
		assertMenuLabels(t, tt, T("Copy"), selectAll)
		if err := tt.ChooseMenuItem(selectAll); err != nil {
			t.Fatal(err)
		}
		if err := tt.RightClick(question); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(T("Copy")); err != nil || !strings.Contains(tt.Clipboard(), question) {
			t.Fatalf("translated copy failed: %v, clipboard=%q", err, tt.Clipboard())
		}
		v.draft = ""
		tt.Frame()
		tt.SetClipboard("translated paste")
		if err := tt.RightClick(T("Message")); err != nil {
			t.Fatal(err)
		}
		assertMenuLabels(t, tt, T("Copy"), T("Paste"), selectAll)
		if err := tt.ChooseMenuItem(T("Paste")); err != nil || v.draft != "translated paste" {
			t.Fatalf("translated paste failed: %v, draft=%q", err, v.draft)
		}
	}
}

func TestFileContextMenusFollowLanguage(t *testing.T) {
	a := testApp(t)
	t.Cleanup(func() { i18n.Set("zh") })
	a.state.AutoSave = false
	d := a.newDocument(workspace.File{Path: filepath.Join(t.TempDir(), "sample.go"), Text: "package sample\n"})
	a.showDocument(&preview{Title: "sample.go", Doc: d})
	tt := ui.NewTester(a.view, 1200, 900)
	for _, code := range []string{"zh", "en", "zh"} {
		a.setLanguage(code)
		a.settingsOpen = false
		tt.SetLocale(nativeLocale())
		selectAll, selection, transform, upper := "Select All", "Selection", "Transform", "Upper Case"
		if code == "zh" {
			selectAll, selection, transform, upper = "全选", "选择", "转换", "转为大写"
		}
		openMenu := func() {
			t.Helper()
			field, ok := tt.AccessByRole(ui.RoleTextField, "sample.go")
			if !ok {
				t.Fatal("file editor missing")
			}
			r := field.Bounds
			tt.RightClickAt(r.X+r.W/2, r.Y+10)
		}
		openMenu()
		assertMenuLabels(t, tt, T("Copy"), T("Paste"), selectAll, selection, transform)
		if err := tt.ChooseMenuItem(selectAll); err != nil {
			t.Fatal(err)
		}
		openMenu()
		if err := tt.ChooseMenuItem(transform, upper); err != nil || d.state.Buffer.String() != "PACKAGE SAMPLE\n" {
			t.Fatalf("translated transform submenu failed: %v", err)
		}
	}
}

func assertMenuLabels(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if !slices.Contains(tt.Menu(), label) {
			t.Fatalf("menu is missing %q: %q", label, tt.Menu())
		}
	}
}
