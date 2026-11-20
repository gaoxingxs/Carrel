package desktop

import (
	"slices"
	"testing"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// The + of a project starts what Settings chose at a click; held, or
// clicked with the secondary button, it offers a terminal and each agent
// and starts nothing.
func TestPlusButtonOffersTerminalAndAgents(t *testing.T) {
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.agentsFound = map[string]bool{"Claude Code": true, "Codex": false}
	tt := ui.NewTester(a.view, 1300, 820)
	hover := func() ui.Rect {
		t.Helper()
		row, ok := tt.Find("Project carrel")
		if !ok {
			t.Fatal("no project row")
		}
		tt.Move(row.X+row.W/2, row.Y+row.H/2)
		tt.Frame()
		return row
	}
	hover()
	plus, ok := tt.Find("New terminal in carrel")
	if !ok {
		t.Fatal("no + on the row under the pointer")
	}
	x, y := plus.X+plus.W/2, plus.Y+plus.H/2
	wantMenu := func(how string) {
		t.Helper()
		menu := tt.Menu()
		if !slices.Contains(menu, "New terminal") || !slices.Contains(menu, "Claude Code") || !slices.Contains(menu, "Codex") {
			t.Fatalf("%s: menu %v", how, menu)
		}
		if !a.addMenuShown("new-in-project-" + p.ID) {
			t.Fatalf("%s: the button does not hold its menu open", how)
		}
	}

	tt.Move(x, y)
	tt.Press(x, y)
	tt.Frame()
	if tt.Menu() != nil {
		t.Fatal("the menu opened before the press was held")
	}
	tt.Advance(longPress + 100*time.Millisecond)
	tt.Frame()
	wantMenu("held")
	tt.Release(x, y)
	tt.Frame()
	if len(a.terminals) != 0 {
		t.Fatal("releasing a held + started a terminal")
	}
	wantMenu("released")
	tt.CloseMenu()
	tt.Frame()

	hover()
	tt.Move(x, y)
	tt.Frame()
	tt.RightClickAt(x, y)
	tt.Frame()
	wantMenu("right click")
	tt.CloseMenu()
	tt.Frame()

	// Set to an agent, the button says it starts that agent.
	a.state.AddAction = "Codex"
	hover()
	if _, ok := tt.Find("Start Codex in carrel"); !ok {
		t.Fatal("the + does not name the agent it starts")
	}
	a.openSettingsAt(settingsAgents)
	tt.Frame()
	if _, ok := tt.Find("Plus button"); !ok {
		t.Fatal("Settings lack the + button's choice")
	}
}

// Every preset is offered, and the one chosen colors the window.
func TestPalettePresetsApply(t *testing.T) {
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh"); usePalette(true) })
	a := testApp(t)
	a.state.Theme = "light"
	tt := ui.NewTester(a.view, 1300, 820)
	a.openSettingsAt(settingsAppearance)
	tt.Frame()
	for _, p := range themePresets {
		if _, ok := tt.Find(p.Name); !ok {
			t.Fatalf("no %s in the gallery", p.Name)
		}
	}
	if err := tt.Click("Violet"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.state.Palette != "violet" || paletteID != "violet" || accent != violetLight.step(9) {
		t.Fatalf("palette %q in use %q accent %v", a.state.Palette, paletteID, accent)
	}
}
