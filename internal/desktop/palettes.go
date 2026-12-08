package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paletteSetting offers the theme presets as a gallery: each a swatch of
// its ground, its text and its colors, in the light or dark shown now; a
// click keeps one.
func (a *App) paletteSetting() {
	label := T("Palette")
	if !a.settingShown(label) {
		return
	}
	ui.Column().Key("setting-"+label).Style(s.Padding(8, 0), s.Gap(10)).Children(func() {
		ui.Text(label).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}))
		ui.Box().Key("palettes").Style(s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(8), s.Width(s.Fill)).Children(func() {
			for _, p := range themePresets {
				a.paletteCard(p)
			}
		})
	})
}

func (a *App) paletteCard(p themePreset) {
	modelSection(func() any { return []any{dark, a.state.Palette} }, func() {
		sc := p.scalesFor(dark)
		on := presetFor(a.state.Palette).ID == p.ID
		e := ui.ButtonBase().Key("palette-"+p.Name).Label(modelValue(func() string {
			return p.Name
		})).Style(s.MinWidth(0), s.Padding(6), s.Radius(radiusSurface), themeStyle(func() s.Attr {
			return s.Background(fillHover.Alpha(0))
		}), s.BorderWidth(1), themeStyle(func() s.Attr {
			return s.BorderColor(edge)
		}), s.Align(s.Stretch))
		switch {
		case on:
			e.Style(s.BorderWidth(1.5), themeStyle(func() s.Attr {
				return s.BorderColor(accent)
			}))
		default:

			e.Style(themeStyle(func() s.Attr {
				return s.Hover(s.Background(fillHover), s.BorderWidth(1), s.BorderColor(controlBorder))
			}))
		}
		e.Style(fade).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Column().Key("swatch").Style(s.Height(54), s.Padding(7, 9), s.Gap(9), s.Radius(radiusControl), themeStyle(func() s.Attr {
					return s.Background(sc.gray.step(2))
				}), s.BorderWidth(1), themeStyle(func() s.Attr {
					return s.BorderColor(sc.gray.step(6))
				})).Children(func() {
					ui.Text("Aa").Style(s.Font(modelValue(a.monoFont)), themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.FontWeight(600), themeStyle(func() s.Attr {
						return s.TextColor(sc.gray.step(12))
					}))
					ui.Row().Style(s.Gap(4)).Children(func() {
						for _, col := range []s.Color{sc.primary.step(9), sc.primary.step(11), sc.green.step(9), sc.amber.step(9), sc.red.step(9), sc.gray.step(9)} {
							ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(col), s.NoShrink(true))
						}
					})
				})
				ui.Row().Style(s.Height(18), s.Padding(0, 3), s.Gap(4)).Children(func() {
					t := ui.Text(modelValue(func() string {
						return p.Name
					})).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					if on {
						t.Style(s.FontWeight(500))
						icon("check").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr {
							return s.TextColor(accentInk)
						}))
					}
				})
			})
		}).OnClick(modelAction(func() {
			a.state.Palette = p.ID
			a.save()
		}))
	})
}
