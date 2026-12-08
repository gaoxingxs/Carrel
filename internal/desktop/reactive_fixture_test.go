package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

var testViews = map[*ui.Tester]*viewModel{}

func newTester(t testing.TB, view func(), width, height float32) *ui.Tester {
	t.Helper()
	var model *viewModel
	tt := ui.NewTester(func() {
		model = currentModel()
		view()
	}, width, height)
	// Resolve layout measurements published by the initial native frame.
	tt.Frame()
	testViews[tt] = model
	t.Cleanup(func() { tt.Close(); delete(testViews, tt) })
	return tt
}

// publishFrame makes direct fixture edits visible. Native input and worker
// tests use the Tester's ordinary Frame to exercise production publication.
func publishFrame(tt *ui.Tester) {
	if model := testViews[tt]; model != nil {
		model.context.Post(model.publish)
	}
	tt.Frame()
}

// mountTestApp attaches a partial-window fixture to the same posted event loop
// as a full App.view. Background work remains event driven in these tests.
func mountTestApp(a *App) {
	m := currentModel()
	a.uiModel = m
	a.uiContext.Store(ui.Current())
	a.drainUpdates()
	ui.OnCleanup(func() {
		if a.uiModel == m {
			a.uiModel = nil
			a.uiContext.Store(nil)
		}
	})
}

func chooseMenuItem(tt *ui.Tester, path ...string) error {
	if tt.SystemMenu() != nil {
		return tt.ChooseMenuItem(path...)
	}
	for _, label := range path {
		tt.Advance(250 * time.Millisecond)
		found := false
		for _, node := range tt.AccessAll() {
			if isMenuItem(node.Role) && node.Name == label && node.Bounds.W > 0 && node.Bounds.H > 0 {
				tt.ClickAt(node.Bounds.Center())
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("no menu item %q among %v", label, menuItems(tt))
		}
	}
	return nil
}
func closeMenu(tt *ui.Tester) {
	if tt.SystemMenu() != nil {
		tt.CloseMenu()
	} else {
		tt.Key(0, ui.KeyEscape)
	}
}

// A list row can share its name with a picker option. Picker options expose
// Selectable; plain virtualized headings do not.
func comboOption(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleListItem && node.Selectable && node.Name == name {
			return node, true
		}
	}
	return ui.AccessInfo{}, false
}

// Menu returns system-menu entries only in MyGo 1.0. Styled native menus
// expose their entries in the same accessibility tree as other controls.
func menuItems(tt *ui.Tester) []string {
	if tt.SystemMenu() != nil {
		return tt.Menu()
	}
	var items []string
	for _, node := range tt.AccessAll() {
		if isMenuItem(node.Role) {
			items = append(items, node.Name)
		}
	}
	return items
}

func isMenuItem(role ui.AccessRole) bool {
	return role == ui.RoleMenuItem || role == ui.RoleMenuItemRadio || role == ui.RoleMenuItemCheckBox
}
