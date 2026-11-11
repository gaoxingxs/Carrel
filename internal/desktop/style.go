package desktop

import (
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

type palette struct {
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, accent, selected ui.Color
	green, red, yellow, hover, accentHover, accentPressed               ui.Color
}

var darkPalette = palette{
	bg: ui.Hex("#14161b"), bgSide: ui.Hex("#191c23"), bgCenter: ui.Hex("#101217"), bgRaised: ui.Hex("#222630"),
	border: ui.Hex("#2a2f3a"), fg: ui.Hex("#e4e7ef"), muted: ui.Hex("#8c95a8"), accent: ui.Hex("#a5b4fc"),
	selected: ui.Hex("#2c334d"), green: ui.Hex("#8bd5b3"), red: ui.Hex("#f19ca6"), yellow: ui.Hex("#ebcb8b"),
	hover: ui.Hex("#2a303d"), accentHover: ui.Hex("#bcc7ff"), accentPressed: ui.Hex("#929fe0"),
}

var lightPalette = palette{
	bg: ui.Hex("#f6f7f9"), bgSide: ui.Hex("#eff1f4"), bgCenter: ui.Hex("#ffffff"), bgRaised: ui.Hex("#e6e9ee"),
	border: ui.Hex("#dadee5"), fg: ui.Hex("#1c2028"), muted: ui.Hex("#636b7a"), accent: ui.Hex("#4b55c8"),
	selected: ui.Hex("#e1e5fb"), green: ui.Hex("#18805a"), red: ui.Hex("#c93a4b"), yellow: ui.Hex("#a26a10"),
	hover: ui.Hex("#dde1e8"), accentHover: ui.Hex("#5d67d8"), accentPressed: ui.Hex("#3d46ad"),
}

// The colors in use, read as the view builds; usePalette switches them.
var (
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, accent, selected ui.Color
	green, red, yellow                                                  ui.Color
	current                                                             palette
	dark                                                                bool
)

func init() { usePalette(true) }

func usePalette(isDark bool) {
	p := lightPalette
	if isDark {
		p = darkPalette
	}
	current, dark = p, isDark
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, accent, selected = p.bg, p.bgSide, p.bgCenter, p.bgRaised, p.border, p.fg, p.muted, p.accent, p.selected
	green, red, yellow = p.green, p.red, p.yellow
}

func makeTheme() *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Background = bg
	t.Surface = bgRaised
	t.SurfaceHover = current.hover
	t.SurfacePressed = selected
	t.Border = border
	t.Text = fg
	t.TextMuted = muted
	t.Accent = accent
	t.AccentHover = current.accentHover
	t.AccentPressed = current.accentPressed
	t.AccentText = bgCenter
	if !dark {
		t.AccentText = ui.Hex("#ffffff")
	}
	t.InactiveAccent = accent
	t.Selection = selected
	t.Focus = accent
	t.Danger = red
	t.Success = green
	t.Radius = 7
	t.FontSize = 13
	t.Font = uiFont
	t.Spacing = 4
	return t
}

func terminalTheme() *terminal.Theme {
	t := terminal.LightTheme()
	if dark {
		t = terminal.DarkTheme()
	}
	t.Background = bgCenter
	t.Foreground = fg
	t.Cursor = accent
	t.Selection = selected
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
	"stop":     svg(`<rect x="6" y="6" width="12" height="12" rx="2"/>`),
	"play":     svg(`<path d="m8 4 12 8-12 8Z"/>`),
	"more":     svg(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`),
	"arrow":    svg(`<path d="M5 12h14m-6-6 6 6-6 6"/>`),
	"check":    svg(`<path d="m5 12 4 4L19 6"/>`),
	"spark":    svg(`<path d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5Z"/>`),
	"claude":   svg(`<path d="M12 2v20M2 12h20M5 5l14 14M5 19 19 5M3 8l18 8M8 3l8 18M3 16l18-8M8 21l8-18"/>`),
	"codex":    svg(`<path d="m8 5-6 7 6 7m8-14 6 7-6 7m-3-12-2 10"/>`),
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
	e := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).Size(28, 28).Center().Radius(6).TextColor(muted)
	if e.Hovered() {
		e.Background(bgRaised).TextColor(fg)
	}
	e.Children(func() { icon(c, name) })
	return e
}
func button(c *ui.Context, key, text string) ui.Element {
	return ui.Button(c.Key(key), text).Height(32).FontSize(12).NoShadow()
}
func agentIcon(c *ui.Context, name string, size float32) {
	ic, col := "terminal", muted
	switch name {
	case "Claude Code":
		ic, col = "claude", ui.Hex("#dca887")
	case "Codex":
		ic, col = "codex", ui.Hex("#a5d9c9")
	case "Gemini CLI":
		ic, col = "spark", ui.Hex("#aab8fc")
	case "OpenCode":
		ic, col = "opencode", fg
	case "自定义":
		ic, col = "terminal", yellow
	}
	if !dark {
		// The brand tints are pale; on a light ground they need depth.
		col = col.Mix(ui.Hex("#000000"), .38)
	}
	ui.Box(c).Size(size, size).Center().Radius(6).Background(bgRaised).Children(func() { icon(c, ic).Size(size-10, size-10).TextColor(col) })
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
	a.theme = makeTheme()
	for _, l := range a.live {
		l.Term.SetTheme(terminalTheme(), nil)
		l.Term.SetMinimumContrast(minContrast())
	}
}
