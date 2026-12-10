package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEmptyAppMenuClosesAndReopens(t *testing.T) {
	ui.TakeTurn(t)
	for _, kind := range []string{"popover", "context"} {
		t.Run(kind, func(t *testing.T) {
			a := testApp(t)
			var open *ui.Signal[bool]
			hasItems, selected := false, false
			tt := newTester(t, func() {
				ui.Current().SetTheme(a.theme)
				open = ui.NewSignal(false)
				build := func(m *appMenu) {
					if hasItems {
						m.Item("Available action").OnClick(func() { selected = true })
					}
				}
				if kind == "context" {
					target := ui.ButtonBase().Label("Menu").Style(style.Width(120), style.Height(40))
					renderAppMenu(ui.ContextMenuBase(target, open), open, build)
				} else {
					popoverMenu(open, build).Label("Menu").Style(style.Width(120), style.Height(40))
				}
			}, 400, 300)
			show := func() {
				t.Helper()
				if kind == "context" {
					if err := tt.RightClick("Menu"); err != nil {
						t.Fatal(err)
					}
				} else {
					click(t, tt, "Menu")
				}
				tt.Advance(time.Second)
			}
			for range 2 {
				show()
				if open.Get() || len(menuItems(tt)) != 0 {
					t.Fatal("empty menu remained open")
				}
				assertReactive(t, tt)
			}
			hasItems = true
			show()
			if !open.Get() {
				t.Fatal("populated menu did not reopen")
			}
			if err := chooseMenuItem(tt, "Available action"); err != nil {
				t.Fatal(err)
			}
			if !selected || open.Get() {
				t.Fatal("menu action did not run and close the popup")
			}
			assertReactive(t, tt)
		})
	}
}
