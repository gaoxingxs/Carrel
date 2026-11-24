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
// Carrel's own scales follow Lody's palette. Light, the gray is neutral:
// the canvas #f9f9f9 (2), the sidebar and window #f0f0f0 (3), the
// separators #dadada (6), the text #1c1c1c (12) and #767676 (11); the
// primary is Lody's blue, #5b8def. Dark, the gray is Lody's deep-sea
// graphite, a faint cool cast: the canvas #131416 (1), the sidebar #191a1d
// (2), cards and fields #1e2023 (3), hover and selection #25272b (4); the
// primary is its jellyfish cyan, #7cc4e8, light enough that text on it is
// dark. Red, amber and green are Radix's own.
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
	gray:    hexScale("#ffffff", "#f9f9f9", "#f0f0f0", "#e8e8e8", "#e0e0e0", "#dadada", "#d0d0d0", "#bcbcbc", "#9e9e9e", "#8e8e8e", "#767676", "#1c1c1c"),
	primary: hexScale("#fbfcff", "#f5f8fe", "#ebf1fd", "#dfe8fc", "#d0defb", "#bdd0f8", "#a4bdf4", "#84a6f1", "#5b8def", "#4f81e3", "#3f6fd0", "#1c2f5a"),
	red:     hexScale("#fffcfc", "#fff7f7", "#feebec", "#ffdbdc", "#ffcdce", "#fdbdbe", "#f4a9aa", "#eb8e90", "#e5484d", "#dc3e42", "#ce2c31", "#641723"),
	amber:   hexScale("#fefdfb", "#fefbe9", "#fff7c2", "#ffee9c", "#fbe577", "#f3d673", "#e9c162", "#e2a336", "#ffc53d", "#ffba18", "#ab6400", "#4f3422"),
	green:   hexScale("#fbfefc", "#f4fbf6", "#e6f6eb", "#d6f1df", "#c4e8d1", "#adddc0", "#8eceaa", "#5bb98b", "#30a46c", "#2b9a66", "#218358", "#193b2d"),
}

var darkScales = scales{
	gray:    hexScale("#131416", "#191a1d", "#1e2023", "#25272b", "#2b2d31", "#303236", "#3a3c41", "#4c4f55", "#74777d", "#83868c", "#a2a5aa", "#f3f4f5"),
	primary: hexScale("#0f1619", "#121d22", "#132a34", "#153444", "#193f52", "#1f4b61", "#275b75", "#317191", "#7cc4e8", "#9ad3ef", "#8ccfee", "#d3eefa"),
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

// themePreset is a palette of the window: a gray and a primary, each in
// light and in dark; red, amber and green stay Radix's own in every one.
type themePreset struct {
	ID, Name                                       string
	lightGray, lightPrimary, darkGray, darkPrimary scale
}

// scalesFor are the preset's scales in light or in dark.
func (p themePreset) scalesFor(isDark bool) scales {
	if isDark {
		return scales{p.darkGray, p.darkPrimary, darkScales.red, darkScales.amber, darkScales.green}
	}
	return scales{p.lightGray, p.lightPrimary, lightScales.red, lightScales.amber, lightScales.green}
}

// Radix's grays and primaries the presets pair.
var (
	slateLight   = hexScale("#fcfcfd", "#f9f9fb", "#f0f0f3", "#e8e8ec", "#e0e1e6", "#d9d9e0", "#cdced6", "#b9bbc6", "#8b8d98", "#80838d", "#60646c", "#1c2024")
	slateDark    = hexScale("#111113", "#18191b", "#212225", "#272a2d", "#2e3135", "#363a3f", "#43484e", "#5a6169", "#696e77", "#777b84", "#b0b4ba", "#edeef0")
	grayLight    = hexScale("#fcfcfc", "#f9f9f9", "#f0f0f0", "#e8e8e8", "#e0e0e0", "#d9d9d9", "#cecece", "#bbbbbb", "#8d8d8d", "#838383", "#646464", "#202020")
	grayDark     = hexScale("#111111", "#191919", "#222222", "#2a2a2a", "#313131", "#3a3a3a", "#484848", "#606060", "#6e6e6e", "#7b7b7b", "#b4b4b4", "#eeeeee")
	sandLight    = hexScale("#fdfdfc", "#f9f9f8", "#f1f0ef", "#e9e8e6", "#e2e1de", "#dad9d6", "#cfceca", "#bcbbb5", "#8d8d86", "#82827c", "#63635e", "#21201c")
	sandDark     = hexScale("#111110", "#191918", "#222221", "#2a2a28", "#31312e", "#3b3a37", "#494844", "#62605b", "#6f6d66", "#7c7b74", "#b5b3ad", "#eeeeec")
	mauveLight   = hexScale("#fdfcfd", "#faf9fb", "#f2eff3", "#eae7ec", "#e3dfe6", "#dbd8e0", "#d0cdd7", "#bcbac7", "#8e8c99", "#84828e", "#65636d", "#211f26")
	mauveDark    = hexScale("#121113", "#1a191b", "#232225", "#2b292d", "#323035", "#3c393f", "#49474e", "#625f69", "#6f6d78", "#7c7a85", "#b5b2bc", "#eeeef0")
	oliveLight   = hexScale("#fcfdfc", "#f8faf8", "#eff1ef", "#e7e9e7", "#dfe2df", "#d7dad7", "#cccfcc", "#b9bcb8", "#898e87", "#7f847d", "#60655f", "#1d211c")
	oliveDark    = hexScale("#111210", "#181917", "#212220", "#282a27", "#2f312e", "#383a36", "#454843", "#5c625b", "#687066", "#767d74", "#afb5ad", "#eceeec")
	blueLight    = hexScale("#fbfdff", "#f4faff", "#e6f4fe", "#d5efff", "#c2e5ff", "#acd8fc", "#8ec8f6", "#5eb1ef", "#0090ff", "#0588f0", "#0d74ce", "#113264")
	blueDark     = hexScale("#0d1520", "#111927", "#0d2847", "#003362", "#004074", "#104d87", "#205d9e", "#2870bd", "#0090ff", "#3b9eff", "#70b8ff", "#c2e6ff")
	indigoLight  = hexScale("#fdfdfe", "#f7f9ff", "#edf2fe", "#e1e9ff", "#d2deff", "#c1d0ff", "#abbdf9", "#8da4ef", "#3e63dd", "#3358d4", "#3a5bc7", "#1f2d5c")
	indigoDark   = hexScale("#11131f", "#141726", "#182449", "#1d2e62", "#253974", "#304384", "#3a4f97", "#435db1", "#3e63dd", "#5472e4", "#9eb1ff", "#d6e1ff")
	violetLight  = hexScale("#fdfcfe", "#faf8ff", "#f4f0fe", "#ebe4ff", "#e1d9ff", "#d4cafe", "#c2b5f5", "#aa99ec", "#6e56cf", "#654dc4", "#6550b9", "#2f265f")
	violetDark   = hexScale("#14121f", "#1b1525", "#291f43", "#33255b", "#3c2e69", "#473876", "#56468b", "#6958ad", "#6e56cf", "#7d66d9", "#baa7ff", "#e2ddfe")
	orangeLight  = hexScale("#fefcfb", "#fff7ed", "#ffefd6", "#ffdfb5", "#ffd19a", "#ffc182", "#f5ae73", "#ec9455", "#f76b15", "#ef5f00", "#cc4e00", "#582d1d")
	orangeDark   = hexScale("#17120e", "#1e160f", "#331e0b", "#462100", "#562800", "#66350c", "#7e451d", "#a35829", "#f76b15", "#ff801f", "#ffa057", "#ffe0c2")
	crimsonLight = hexScale("#fffcfd", "#fef7f9", "#ffe9f0", "#fedce7", "#facedd", "#f3bed1", "#eaacc3", "#e093b2", "#e93d82", "#df3478", "#cb1d63", "#621639")
	crimsonDark  = hexScale("#191114", "#201318", "#381525", "#4d122f", "#5c1839", "#6d2545", "#873356", "#b0436e", "#e93d82", "#ee518a", "#ff92ad", "#fdd3e8")
	jadeLight    = hexScale("#fbfefd", "#f4fbf7", "#e6f7ed", "#d6f1e3", "#c3e9d7", "#acdec8", "#8bceb6", "#56ba9f", "#29a383", "#26997b", "#208368", "#1d3b31")
	jadeDark     = hexScale("#0d1512", "#121c18", "#0f2e22", "#0b3b2c", "#114837", "#1b5745", "#246854", "#2a7e68", "#29a383", "#27b08b", "#1fd8a4", "#adf0d4")
	cyanLight    = hexScale("#fafdfe", "#f2fafb", "#def7f9", "#caf1f6", "#b5e9f0", "#9ddde7", "#7dcedc", "#3db9cf", "#00a2c7", "#0797b9", "#107d98", "#0d3c48")
	cyanDark     = hexScale("#0b161a", "#101b20", "#082c36", "#003848", "#004558", "#045468", "#12677e", "#11809c", "#00a2c7", "#23afd0", "#4ccce6", "#b6ecf7")
)

// themePresets are the palettes Settings offers; the first is Carrel's.
var themePresets = []themePreset{
	{"", "Carrel", lightScales.gray, lightScales.primary, darkScales.gray, darkScales.primary},
	{"slate", "Slate", slateLight, blueLight, slateDark, blueDark},
	{"indigo", "Indigo", slateLight, indigoLight, slateDark, indigoDark},
	{"violet", "Violet", mauveLight, violetLight, mauveDark, violetDark},
	{"rose", "Rose", mauveLight, crimsonLight, mauveDark, crimsonDark},
	{"ember", "Ember", sandLight, orangeLight, sandDark, orangeDark},
	{"jade", "Jade", oliveLight, jadeLight, oliveDark, jadeDark},
	{"graphite", "Graphite", grayLight, cyanLight, grayDark, cyanDark},
}

// presetFor is the preset of id, Carrel's for one not known.
func presetFor(id string) themePreset {
	for _, p := range themePresets {
		if p.ID == id {
			return p
		}
	}
	return themePresets[0]
}
