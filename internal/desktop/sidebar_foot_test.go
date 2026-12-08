package desktop

import (
	"math"
	"testing"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// The buttons at the sidebar's foot keep as far from the rule above them as
// from the window's edge below.
func TestSidebarFootIsEvenlySpaced(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	const height = 600
	tt := newTester(t, a.view, 1000, float32(height))
	b, ok := tt.AccessByRole(ui.RoleButton, T("Settings")+" · "+cmdShortcut(","))
	if !ok {
		t.Fatal("no settings button")
	}
	img := tt.Image()
	x := int(b.Bounds.X + b.Bounds.W/2)
	ground := img.RGBAAt(x, int(b.Bounds.Y)-2)
	rule := -1
	for y := int(b.Bounds.Y) - 2; y > int(b.Bounds.Y)-40; y-- {
		if img.RGBAAt(x, y) != ground {
			rule = y
			break
		}
	}
	if rule < 0 {
		t.Fatal("no rule above the foot")
	}
	above := float64(b.Bounds.Y) - float64(rule+1)
	below := float64(height) - float64(b.Bounds.Y+b.Bounds.H)
	if math.Abs(above-below) > .5 {
		t.Fatalf("%v above the buttons, %v below", above, below)
	}
}
