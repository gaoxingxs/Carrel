package desktop

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appMenu collects items for a Carrel context or popover menu rendered through
// MyGo's unstyled menu bases so hover, focus, shortcut, and danger colors follow
// Carrel's own surface hierarchy instead of the window's saturated accent fill.
type appMenu struct {
	items []*appMenuItem
}

type appMenuItem struct {
	label    string
	sep      bool
	iconName string
	disabled bool
	danger   bool
	check    bool
	radio    bool
	checked  bool
	mods     ui.Modifiers
	key      ui.Key
	onClick  func()
	sub      *appMenu
	content  func(disabled bool)
}

func (m *appMenu) Item(label string) *appMenuItem {
	it := &appMenuItem{label: label}
	m.items = append(m.items, it)
	return it
}

func (m *appMenu) Separator() {
	m.items = append(m.items, &appMenuItem{sep: true})
}

func (m *appMenu) Submenu(label string, build func(m *appMenu)) *appMenuItem {
	sub := &appMenu{}
	build(sub)
	it := &appMenuItem{label: label, sub: sub}
	m.items = append(m.items, it)
	return it
}

func (it *appMenuItem) Icon(ic *mygo.MenuIcon) *appMenuItem {
	if ic == nil {
		it.iconName = ""
		return it
	}
	if name, ok := menuIconNames.Load(ic); ok {
		it.iconName = name.(string)
	}
	return it
}

func (it *appMenuItem) OnClick(fn func()) *appMenuItem {
	it.onClick = fn
	return it
}

func (it *appMenuItem) Disabled(d bool) *appMenuItem {
	it.disabled = d
	return it
}

func (it *appMenuItem) Checked(on bool) *appMenuItem {
	it.check, it.radio, it.checked = true, false, on
	return it
}

func (it *appMenuItem) Radio(on bool) *appMenuItem {
	it.radio, it.check, it.checked = true, false, on
	return it
}

func (it *appMenuItem) Shortcut(mods ui.Modifiers, key ui.Key) *appMenuItem {
	it.mods, it.key = mods, key
	return it
}

func (it *appMenuItem) Danger() *appMenuItem {
	it.danger = true
	return it
}

func (it *appMenuItem) Content(fn func(disabled bool)) *appMenuItem {
	it.content = fn
	return it
}

// contextMenu attaches a Carrel-styled context menu to e.
func contextMenu(e ui.Element, build func(m *appMenu)) ui.Element {
	open := ui.NewSignal(false)
	mp := ui.ContextMenuBase(e, open)
	renderAppMenu(mp, open, build)
	return e
}

// popoverMenu creates a MenuBase trigger backed by open and renders build when opened.
func popoverMenu(open *ui.Signal[bool], build func(m *appMenu), place ...ui.Placement) ui.Element {
	if open == nil {
		open = ui.NewSignal(false)
	}
	mb := ui.MenuBase(open)
	renderAppMenu(mb, open, build, place...)
	return mb.Trigger
}

// iconMenuButton returns a toolbar/row icon button that opens a Carrel-styled popover menu.
func iconMenuButton[V ui.StringValue](key, name string, label V, build func(m *appMenu), place ...ui.Placement) ui.Element {
	trigger := popoverMenu(nil, build, place...)
	return styleToneButton(trigger, key, label, &muted, func() { icon(name) })
}

func menuPanelStyle() style.Attr {
	return style.Of(
		popoverStyle(),
		style.Padding(4),
		style.MinWidth(160),
		style.Overflow(style.Scroll),
		style.Enter(style.Y(-6), style.Scale(.94), style.Opacity(0)),
		style.Exit(style.Y(-4), style.Scale(.96), style.Opacity(0)),
		ui.Animate(&ui.Transition{
			Pose: true, Opacity: true,
			Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: easeFluid},
			ExitDuration: 140 * time.Millisecond, ExitEase: easeFluid,
		}),
	)
}

func renderAppMenu(mp *ui.MenuParts, open *ui.Signal[bool], build func(m *appMenu), place ...ui.Placement) {
	mp.Popup(func(panel ui.Element) {
		m := &appMenu{}
		build(m)
		if len(m.items) == 0 {
			// Close after constructing the popup, while this popup still owns it.
			mounted := true
			ui.OnCleanup(func() { mounted = false })
			ui.Current().Post(func() {
				if mounted {
					open.Set(false)
				}
			})
			return
		}
		renderAppMenuPanel(mp, panel, m)
	}, place...)
}

func renderAppMenuPanel(mp *ui.MenuParts, panel ui.Element, m *appMenu) {
	panel.Style(menuPanelStyle())
	marks, hasIcons := false, false
	for _, it := range m.items {
		if it.sep {
			continue
		}
		marks = marks || it.check || it.radio
		hasIcons = hasIcons || it.iconName != ""
	}
	for _, it := range m.items {
		if it.sep {
			mp.Separator().Style(
				style.Height(1), style.Margin(4, 0), style.NoShrink(true),
				themeStyle(func() style.Attr { return style.Background(border) }),
			)
			continue
		}
		var el ui.Element
		if it.sub != nil {
			sub := mp.Submenu()
			el = sub.Trigger
			subSpec := it.sub
			sub.Popup(func(subPanel ui.Element) {
				renderAppMenuPanel(sub, subPanel, subSpec)
			})
		} else {
			el = mp.Item()
			switch {
			case it.check:
				el.Role(ui.RoleMenuItemCheckBox).Checked(it.checked)
			case it.radio:
				el.Role(ui.RoleMenuItemRadio).Checked(it.checked)
			}
		}
		el.Label(it.label).FocusRing(false).KeyShortcuts(it.mods, it.key)
		el.Style(
			style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(8),
			style.Padding(4, 8), style.MinHeight(heightRow), style.Radius(radiusControl),
			style.Background(style.Transparent),
		)
		if it.disabled {
			el.Disabled(true).Style(themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		} else if it.danger {
			el.Style(themeStyle(func() style.Attr {
				return style.Of(
					style.TextColor(red),
					style.Hover(style.Background(fillHover), style.TextColor(red)),
					style.Focused(style.Background(fillHover), style.TextColor(red)),
				)
			}))
		} else {
			el.Style(themeStyle(func() style.Attr {
				return style.Of(
					style.TextColor(fg),
					style.Hover(style.Background(fillHover), style.TextColor(fg)),
					style.Focused(style.Background(fillHover), style.TextColor(fg)),
				)
			}))
		}
		if it.onClick != nil && !it.disabled && it.sub == nil {
			el.OnClick(it.onClick)
		}
		el.Children(func() {
			if marks {
				mark := ""
				switch {
				case it.checked && it.radio:
					mark = "•"
				case it.checked && it.check:
					mark = "✓"
				}
				ui.Text(mark).Style(style.Width(12), style.NoShrink(true))
			}
			if hasIcons {
				ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					if it.iconName != "" {
						ic := icon(it.iconName).Style(style.Width(15), style.Height(15))
						if it.danger && !it.disabled {
							ic.Style(themeStyle(func() style.Attr { return style.TextColor(red) }))
						} else {
							ic.Style(themeStyle(func() style.Attr { return style.TextColor(muted) }))
						}
					}
				})
			}
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				if it.content != nil {
					it.content(it.disabled)
					return
				}
				ui.Text(it.label).Style(style.SingleLine(true))
			})
			if sc := ui.ShortcutText(it.mods, it.key); sc != "" {
				ui.Text(sc).Style(
					style.NoShrink(true),
					themeStyle(func() style.Attr {
						return style.Of(style.TextColor(muted), style.FontSize(textSmall))
					}),
				)
			}
			if it.sub != nil {
				ui.Text("›").Style(
					style.NoShrink(true),
					themeStyle(func() style.Attr { return style.TextColor(muted) }),
				)
			}
		})
	}
}
