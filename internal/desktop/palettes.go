package desktop

import (
	"github.com/egoist/mygo/ui"
)

// paletteSetting offers the theme presets as a gallery: each a swatch of
// its ground, its text and its colors, in the light or dark shown now; a
// click keeps one.
func (a *App) paletteSetting(c *ui.Context) {
	label := T("Palette")
	if !a.settingShown(label) {
		return
	}
	ui.Column(c.Key("setting-"+label)).Padding(8, 0).Gap(10).Children(func() {
		ui.Text(c, label).FontSize(textBody).TextColor(muted)
		ui.Grid(c.Key("palettes")).Columns(4).Gap(8).FillWidth().Children(func() {
			for _, p := range themePresets {
				a.paletteCard(c, p)
			}
		})
	})
}

func (a *App) paletteCard(c *ui.Context, p themePreset) {
	sc := p.scalesFor(dark)
	on := presetFor(a.state.Palette).ID == p.ID
	e := ui.ButtonBase(c.Key("palette-"+p.Name)).Label(p.Name).MinWidth(0).Padding(6).Radius(radiusSurface).
		Background(fillHover.Alpha(0)).Border(1, edge).AlignItems(ui.Stretch)
	switch {
	case on:
		e.Border(1.5, accent)
	case e.Hovered():
		e.Background(fillHover).Border(1, controlBorder)
	}
	e.Transition(fade).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Column(c.Key("swatch")).Height(54).Padding(7, 9).Gap(9).Radius(radiusControl).
				Background(sc.gray.step(2)).Border(1, sc.gray.step(6)).Children(func() {
				ui.Text(c, "Aa").Font(a.monoFont()).FontSize(textBody).FontWeight(600).TextColor(sc.gray.step(12))
				ui.Row(c).Gap(4).Children(func() {
					for _, col := range []ui.Color{sc.primary.step(9), sc.primary.step(11), sc.green.step(9), sc.amber.step(9), sc.red.step(9), sc.gray.step(9)} {
						ui.Box(c).Size(8, 8).Radius(4).Background(col).Shrink(0)
					}
				})
			})
			ui.Row(c).Height(18).Padding(0, 3).Gap(4).Children(func() {
				t := ui.Text(c, p.Name).FontSize(textBody).SingleLine().Shrink(1).MinWidth(0)
				if on {
					t.FontWeight(500)
					icon(c, "check").Size(13, 13).TextColor(accentInk)
				}
			})
		})
	}).OnClick(func() {
		a.state.Palette = p.ID
		a.save()
	})
}
