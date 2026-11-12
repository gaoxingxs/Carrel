package desktop

import (
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// Surfaces as Tern draws them: a cool blue-black ground, the terminal a
// tile one step lighter, hairlines of white, and one cyan accent that marks
// only what is in front or needs the person.
type palette struct {
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected ui.Color
	green, red, yellow, hover, accentHover, accentPressed, accentText, termFg  ui.Color
}

var darkPalette = palette{
	bg: ui.Hex("#0b0e16"), bgSide: ui.Hex("#0b0e16"), bgCenter: ui.Hex("#131620"), bgRaised: ui.Hex("#1b1f2a"),
	border: ui.Hex("#1e222c"), fg: ui.Hex("#e6e8ec"), muted: ui.Hex("#979ca7"), faint: ui.Hex("#636975"),
	accent: ui.Hex("#1ba6e0"), selected: ui.Hex("#1b2030"), green: ui.Hex("#4ade80"), red: ui.Hex("#f4644a"),
	yellow: ui.Hex("#f5b04a"), hover: ui.Hex("#151924"), accentHover: ui.Hex("#44b8e8"), accentPressed: ui.Hex("#1690c4"),
	accentText: ui.Hex("#03121b"), termFg: ui.Hex("#c8cad0"),
}

var lightPalette = palette{
	bg: ui.Hex("#f2f3f6"), bgSide: ui.Hex("#f2f3f6"), bgCenter: ui.Hex("#ffffff"), bgRaised: ui.Hex("#e6e8ed"),
	border: ui.Hex("#dfe2e8"), fg: ui.Hex("#151820"), muted: ui.Hex("#5d6371"), faint: ui.Hex("#989eaa"),
	accent: ui.Hex("#0a85c2"), selected: ui.Hex("#e1e6ee"), green: ui.Hex("#16884f"), red: ui.Hex("#d2452f"),
	yellow: ui.Hex("#b7791f"), hover: ui.Hex("#e9ebf0"), accentHover: ui.Hex("#1494d0"), accentPressed: ui.Hex("#0872a7"),
	accentText: ui.Hex("#ffffff"), termFg: ui.Hex("#1f232c"),
}

// The colors in use, read as the view builds; usePalette switches them.
var (
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected ui.Color
	green, red, yellow, hover                                                  ui.Color
	current                                                                    palette
	dark                                                                       bool
)

// Motion shared by the whole window: hovers fade, things that move spring.
var (
	fade      = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond}
	slide     = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.12}}
	tabMotion = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond,
		Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}
)

// The marks under the tab in front: one each, sliding from tab to tab.
type tabMark struct{}
type panelMark struct{}

func init() { usePalette(true) }

func usePalette(isDark bool) {
	p := lightPalette
	if isDark {
		p = darkPalette
	}
	current, dark = p, isDark
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected = p.bg, p.bgSide, p.bgCenter, p.bgRaised, p.border, p.fg, p.muted, p.faint, p.accent, p.selected
	green, red, yellow, hover = p.green, p.red, p.yellow, p.hover
}

func makeTheme(font string) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Background = bg
	t.Surface = bgRaised
	t.SurfaceHover = current.hover
	// A step from the surface toward the text: pressed buttons, and the
	// segment chosen, which lies on the surface.
	t.SurfacePressed = bgRaised.Mix(fg, .12)
	t.Border = border
	t.Text = fg
	t.TextMuted = muted
	t.Accent = accent
	t.AccentHover = current.accentHover
	t.AccentPressed = current.accentPressed
	t.AccentText = current.accentText
	t.InactiveAccent = accent
	t.Selection = selected
	t.Focus = accent
	t.Danger = red
	t.Success = green
	t.Radius = 6
	t.FontSize = 13
	t.Font = font
	t.Spacing = 4
	return t
}

func terminalTheme() *terminal.Theme {
	t := terminal.LightTheme()
	if dark {
		t = terminal.DarkTheme()
	}
	t.Background = bgCenter
	t.Foreground = current.termFg
	t.Cursor = accent
	t.Selection = bgCenter.Mix(accent, .32)
	return t
}

// minContrast keeps program colors chosen for a dark terminal readable on
// a light one (bright green on white), and dark blue readable on black.
func minContrast() float32 {
	if dark {
		return 1.5
	}
	return 3
}

// isDarkColor: a background dark enough for light text.
func isDarkColor(c ui.Color) bool {
	return 0.2126*float64(c.R)+0.7152*float64(c.G)+0.0722*float64(c.B) < 128
}

func svg(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
}

var icons = map[string]*ui.SVG{
	"logo":     svg(`<path d="m5 5 7 4 7-4v14l-7-4-7 4Z"/><path d="M12 9v6"/>`),
	"folder":   svg(`<path d="M3 7V5h6l2 2h10v12H3Z"/>`),
	"plus":     svg(`<path d="M12 5v14M5 12h14"/>`),
	"terminal": svg(`<path d="m5 6 5 6-5 6m8 0h6"/>`),
	"chevron":  svg(`<path d="m9 5 7 7-7 7"/>`),
	"file":     svg(`<path d="M14 3H5v18h14V8Zm0 0v5h5M8 12h8M8 16h6"/>`),
	"branch":   svg(`<circle cx="6" cy="5" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="6" cy="19" r="2.5"/><path d="M6 7.5v9M18 8.5c0 5-12 3-12 8"/>`),
	"refresh":  svg(`<path d="M20 10a8 8 0 1 0-1 7M20 4v6h-6"/>`),
	"settings": svg(`<path d="M4 6h16M4 12h16M4 18h16"/><circle cx="9" cy="6" r="2"/><circle cx="16" cy="12" r="2"/><circle cx="8" cy="18" r="2"/>`),
	"close":    svg(`<path d="m6 6 12 12M6 18 18 6"/>`),
	"search":   svg(`<circle cx="10" cy="10" r="6"/><path d="m15 15 5 5"/>`),
	"panel":    svg(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>`),
	"split":    svg(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M12 4v16"/>`),
	"focus":    svg(`<path d="M4 9V5h4M20 9V5h-4M4 15v4h4M20 15v4h-4"/>`),
	"stop":     svg(`<rect x="6" y="6" width="12" height="12" rx="2"/>`),
	"play":     svg(`<path d="m8 4 12 8-12 8Z"/>`),
	"more":     svg(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`),
	"arrow":    svg(`<path d="M5 12h14m-6-6 6 6-6 6"/>`),
	"check":    svg(`<path d="m5 12 4 4L19 6"/>`),
	"spark":    svg(`<path d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5Z"/>`),
	"claude":   svg(`<path d="M12 2v20M2 12h20M5 5l14 14M5 19 19 5M3 8l18 8M8 3l8 18M3 16l18-8M8 21l8-18"/>`),
	"codex":    svg(`<path d="m8 5-6 7 6 7m8-14 6 7-6 7m-3-12-2 10"/>`),
	"pi":       svg(`<path d="M5 7h14M9 7v11M15 7v8.5a2.5 2.5 0 0 0 4 2"/>`),
	"opencode": svg(`<rect x="4" y="4" width="16" height="16" rx="3"/><path d="M8 9v6m4-6v6m4-6v6"/>`),
}

func icon(c *ui.Context, name string) ui.Element {
	i := icons[name]
	if i == nil {
		i = icons["file"]
	}
	return ui.Icon(c, i).Size(16, 16).Shrink(0)
}
func iconButton(c *ui.Context, key, name, label string) ui.Element {
	e := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).Size(28, 28).Center().Radius(6).TextColor(muted).Background(hover.Alpha(0))
	if e.Pressed() {
		e.Background(bgRaised).TextColor(fg)
	} else if e.Hovered() {
		e.Background(hover).TextColor(fg)
	}
	e.Transition(fade).Children(func() { icon(c, name) })
	return e
}
func button(c *ui.Context, key, text string) ui.Element {
	return ui.Button(c.Key(key), text).Height(30).FontSize(12).NoShadow()
}

// kbd shows a shortcut as a key cap.
func kbd(c *ui.Context, keys string) ui.Element {
	return ui.Box(c).Padding(1, 5).Radius(4).Border(1, border).Shrink(0).Children(func() {
		ui.Text(c, keys).FontSize(10).TextColor(faint).SingleLine()
	})
}

// appear brings an element in from a pose the first time it is built, as a
// panel rising and fading in; it rests once there.
func appear(c *ui.Context, e ui.Element, from ui.Pose) ui.Element {
	entered := ui.Local(e, "entered", func() bool { return false })
	to := ui.Pose{}
	if entered != nil && !*entered {
		to, *entered = from, true
		c.Invalidate()
	}
	return e.AnimatePose(to, ui.Snappy)
}

// brand is an agent's icon and tint.
func brand(name string) (string, ui.Color) {
	ic, col := "terminal", muted
	switch name {
	case "Claude Code":
		ic, col = "claude", ui.Hex("#e08a5f")
	case "Codex":
		ic, col = "codex", ui.Hex("#6fcfb4")
	case "Gemini CLI":
		ic, col = "spark", ui.Hex("#8fa4ff")
	case "OpenCode":
		ic, col = "opencode", fg
	case "Pi":
		ic, col = "pi", ui.Hex("#c4a7ff")
	case "自定义":
		ic, col = "terminal", yellow
	}
	if !dark && name != "OpenCode" {
		// The brand tints are light; on a light ground they need depth.
		col = col.Mix(ui.Hex("#000000"), .3)
	}
	return ic, col
}

func agentIcon(c *ui.Context, name string, size float32) {
	ic, col := brand(name)
	tint := col.Alpha(.14)
	if col == muted || col == fg {
		tint = bgRaised
	}
	ui.Box(c).Size(size, size).Center().Radius(size/4 + 1).Background(tint).Shrink(0).Children(func() {
		icon(c, ic).Size(size*.58, size*.58).TextColor(col)
	})
}

// followTheme picks the palette the setting asks for, or the system's, as
// the frame starts: before SetTheme, the context has the system's theme.
func (a *App) followTheme(c *ui.Context) {
	want := isDarkColor(c.Theme().Background)
	switch a.state.Theme {
	case "dark":
		want = true
	case "light":
		want = false
	}
	if want == dark && a.theme != nil {
		return
	}
	usePalette(want)
	a.theme = makeTheme(fontList(a.state.UIFont, uiFont))
	for _, l := range a.live {
		l.Term.SetTheme(terminalTheme(), nil)
		l.Term.SetMinimumContrast(minContrast())
	}
}
