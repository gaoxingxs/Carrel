package desktop

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) toggleKeysDialog() { a.keysOpen = !a.keysOpen }

// keysButton opens the list of shortcuts, at the sidebar's foot.
func (a *App) keysButton(c *ui.Context) {
	b := iconButton(c, "keys-button", "keyboard", T("Keyboard shortcuts")+" · "+shortcut("/"))
	if a.keysOpen {
		b.Background(fillActive).TextColor(accentInk)
	}
	b.OnClick(a.toggleKeysDialog)
}

// keysDialog lists every shortcut by group: its name, then its keys.
func (a *App) keysDialog(c *ui.Context) {
	modal(c, "keys-dialog", &a.keysOpen, 520, func() {
		dialogTitle(c, T("Keyboard shortcuts"))
		ui.Scroll(c.Key("keys-body")).Grow(1).MinHeight(0).Margin(0, -24, 0, 0).Padding(0, 24, 0, 0).Children(func() {
			bindings := a.keyBindings()
			group := ""
			for i := 0; i < len(bindings); {
				k := bindings[i]
				if k.group != group {
					group = k.group
					top := float32(14)
					if i == 0 {
						top = 0
					}
					ui.Text(c, T(group)).FontSize(textSmall).FontWeight(600).TextColor(faint).Margin(top, 0, 4, 0)
				}
				// The keys sharing its name.
				j := i + 1
				for j < len(bindings) && bindings[j].name == k.name {
					j++
				}
				same := bindings[i:j]
				ui.Row(c.Key("keys-" + k.name)).Height(34).Gap(12).Children(func() {
					ui.Text(c, T(k.name)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
					for n, b := range same {
						if n > 0 {
							ui.Text(c, "/").FontSize(textSmall).TextColor(faint)
						}
						ui.Row(c.Key(n)).Gap(4).Shrink(0).Children(func() {
							for _, cap := range keyCaps(b.mods, b.keyName) {
								keyCap(c, cap)
							}
						})
					}
				})
				i = j
			}
		})
		ui.Row(c).Justify(ui.End).Margin(6, 0, 0, 0).Shrink(0).Children(func() {
			primaryButton(c, "keys-done", T("Done")).OnClick(func() { a.keysOpen = false })
		})
	})
}

// keyCap is a key, raised as on a keyboard.
func keyCap(c *ui.Context, name string) {
	ui.Box(c).Height(22).MinWidth(22).Padding(0, 6).Center().Radius(radiusSmall).Background(fg.Alpha(.05)).Border(1, edge).Children(func() {
		ui.Text(c, name).FontSize(textSmall).TextColor(muted).SingleLine()
	})
}
