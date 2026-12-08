package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) toggleKeysDialog() { a.keysOpen = !a.keysOpen }

// keysButton opens the list of shortcuts, at the sidebar's foot.
func (a *App) keysButton() {
	b := iconButton("keys-button", "keyboard", T("Keyboard shortcuts")+" · "+shortcut("/"))
	if a.keysOpen {
		b.Style(themeStyle(func() s.Attr {
			return s.Background(fillActive)
		})).Style(themeStyle(func() s.Attr {
			return s.TextColor(accentInk)
		}))
	}
	b.OnClick(modelAction(a.toggleKeysDialog))
}

// keysDialog lists every shortcut by group: its name, then its keys.
func (a *App) keysDialog() {
	modal("keys-dialog", &a.keysOpen, 520, func() {
		dialogTitle(T("Keyboard shortcuts"))
		ui.ScrollView().Key("keys-body").Style(s.Grow(1), s.MinHeight(0), s.Margin(0, -24, 0, 0), s.Padding(0, 24, 0, 0)).Children(func() {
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
					ui.Text(T(group)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), s.FontWeight(600), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), s.Margin(top, 0, 4, 0))
				}
				// The keys sharing its name.
				j := i + 1
				for j < len(bindings) && bindings[j].name == k.name {
					j++
				}
				same := bindings[i:j]
				ui.Row().Key("keys-"+k.name).Style(s.Height(34), s.Gap(12)).Children(func() {
					ui.Text(T(k.name)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					for n, b := range same {
						if n > 0 {
							ui.Text("/").Style(themeStyle(func() s.Attr {
								return s.FontSize(textSmall)
							}), themeStyle(func() s.Attr {
								return s.TextColor(faint)
							}))
						}
						ui.Row().Key(n).Style(s.Gap(4), s.NoShrink(true)).Children(func() {
							for _, cap := range keyCaps(b.mods, b.keyName) {
								keyCap(cap)
							}
						})
					}
				})
				i = j
			}
		})
		ui.Row().Style(s.Justify(s.End), s.Margin(6, 0, 0, 0), s.NoShrink(true)).Children(func() {
			primaryButton("keys-done", T("Done")).OnClick(modelAction(func() { a.keysOpen = false }))
		})
	})
}

// keyCap is a key, raised as on a keyboard.
func keyCap(name string) {
	ui.Box().Style(s.Height(22), s.MinWidth(22), s.Padding(0, 6), s.Align(s.Center), s.Justify(s.Center), s.Radius(radiusSmall), themeStyle(func() s.Attr {
		return s.Background(fg.Alpha(.05))
	}), s.BorderWidth(1), themeStyle(func() s.Attr {
		return s.BorderColor(edge)
	})).Children(func() {
		ui.Text(name).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}), s.SingleLine(true))
	})
}
