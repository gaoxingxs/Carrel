package desktop

import "github.com/egoist/mygo/ui"

// Color tokens follow Radix Colors: each hue is a scale of twelve steps,
// and each step has one job, alike in light and dark, so that a part of the
// window names the job and the scale gives the color.
//
//	1  app background            2  subtle background
//	3  component background      4  hovered component    5  pressed or selected component
//	6  subtle border, divider    7  component border     8  strong border, focus ring
//	9  solid fill                10 hovered solid
//	11 low-contrast text         12 high-contrast text
//
// Gray is Radix's sage, the gray tinted toward the teal primary. The
// primary scale is built round #527C7B at step 9 on the lightness and
// chroma profile of Radix's teal; red, amber and green are Radix's own.
type scale [12]ui.Color

// step is the color of step n, from 1 to 12.
func (s scale) step(n int) ui.Color { return s[n-1] }

func hexScale(steps ...string) (s scale) {
	for i, h := range steps {
		s[i] = ui.Hex(h)
	}
	return s
}

type scales struct{ gray, primary, red, amber, green scale }

var lightScales = scales{
	gray:    hexScale("#fbfdfc", "#f7f9f8", "#eef1f0", "#e6e9e8", "#dfe2e0", "#d7dad9", "#cbcfcd", "#b8bcba", "#868e8b", "#7c8481", "#5f6563", "#1a211e"),
	primary: hexScale("#fcfdfd", "#f6fafa", "#eaf4f4", "#ddedec", "#cee3e2", "#bdd5d5", "#a6c3c2", "#89adac", "#527c7b", "#497170", "#436766", "#283838"),
	red:     hexScale("#fffcfc", "#fff7f7", "#feebec", "#ffdbdc", "#ffcdce", "#fdbdbe", "#f4a9aa", "#eb8e90", "#e5484d", "#dc3e42", "#ce2c31", "#641723"),
	amber:   hexScale("#fefdfb", "#fefbe9", "#fff7c2", "#ffee9c", "#fbe577", "#f3d673", "#e9c162", "#e2a336", "#ffc53d", "#ffba18", "#ab6400", "#4f3422"),
	green:   hexScale("#fbfefc", "#f4fbf6", "#e6f6eb", "#d6f1df", "#c4e8d1", "#adddc0", "#8eceaa", "#5bb98b", "#30a46c", "#2b9a66", "#218358", "#193b2d"),
}

var darkScales = scales{
	gray:    hexScale("#101211", "#171918", "#202221", "#272a29", "#2e3130", "#373b39", "#444947", "#5b625f", "#63706b", "#717d79", "#adb5b2", "#eceeed"),
	primary: hexScale("#111414", "#161b1a", "#1e2a29", "#253636", "#2f4242", "#3b5050", "#486161", "#567574", "#527c7b", "#5a8988", "#8cc7c5", "#cae6e5"),
	red:     hexScale("#191111", "#201314", "#3b1219", "#500f1c", "#611623", "#72232d", "#8c333a", "#b54548", "#e5484d", "#ec5d5e", "#ff9592", "#ffd1d9"),
	amber:   hexScale("#16120c", "#1d180f", "#302008", "#3f2700", "#4d3000", "#5c3d05", "#714f19", "#8f6424", "#ffc53d", "#ffd60a", "#ffca16", "#ffe7b3"),
	green:   hexScale("#0e1512", "#121b17", "#132d21", "#113b29", "#174933", "#20573e", "#28684a", "#2f7c57", "#30a46c", "#33b074", "#3dd68c", "#b1f1cb"),
}

// The scales in use, which usePalette switches with the theme; danger is
// red, for what loses something.
var gray, primary, danger scale

// Chart series: four hues for the four kinds of tokens, in a fixed order
// and stepped for each ground. The primary is too quiet to tell apart from
// them, so it marks only single-series bars.
var seriesLight = [4]ui.Color{ui.Hex("#2a78d6"), ui.Hex("#eb6834"), ui.Hex("#1baf7a"), ui.Hex("#6250d6")}
var seriesDark = [4]ui.Color{ui.Hex("#3987e5"), ui.Hex("#d95926"), ui.Hex("#199e70"), ui.Hex("#9085e9")}

func series() [4]ui.Color {
	if dark {
		return seriesDark
	}
	return seriesLight
}
