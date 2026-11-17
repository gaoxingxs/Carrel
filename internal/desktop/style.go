package desktop

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

var menuIcons sync.Map

func menuIcon(name string) *mygo.MenuIcon {
	if icon, ok := menuIcons.Load(name); ok {
		return icon.(*mygo.MenuIcon)
	}
	pic, err := mygo.NewMenuIconSVG(icons[name], true)
	if err != nil {
		return nil
	}
	icon, _ := menuIcons.LoadOrStore(name, pic)
	return icon.(*mygo.MenuIcon)
}

// Surfaces: the window is a ground on which the panels lie as cards, each
// edged with a hairline and rounded; one cyan accent marks only what is in
// front or needs the person.
type palette struct {
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected ui.Color
	green, red, yellow, hover, accentHover, accentPressed, accentText, termFg  ui.Color
}

var darkPalette = palette{
	bg: ui.Hex("#0b0e16"), bgSide: ui.Hex("#11141d"), bgCenter: ui.Hex("#141721"), bgRaised: ui.Hex("#1c202b"),
	border: ui.Hex("#222632"), fg: ui.Hex("#e6e8ec"), muted: ui.Hex("#979ca7"), faint: ui.Hex("#636975"),
	accent: ui.Hex("#1ba6e0"), selected: ui.Hex("#1e2331"), green: ui.Hex("#4ade80"), red: ui.Hex("#f4644a"),
	yellow: ui.Hex("#f5b04a"), hover: ui.Hex("#181c27"), accentHover: ui.Hex("#44b8e8"), accentPressed: ui.Hex("#1690c4"),
	accentText: ui.Hex("#03121b"), termFg: ui.Hex("#c8cad0"),
}

// Light, the panels are cards a shade off white on a cool grey ground.
var lightPalette = palette{
	bg: ui.Hex("#e9ebef"), bgSide: ui.Hex("#f6f7f9"), bgCenter: ui.Hex("#f9fafb"), bgRaised: ui.Hex("#e6e9ee"),
	border: ui.Hex("#dcdfe5"), fg: ui.Hex("#161a22"), muted: ui.Hex("#5b6170"), faint: ui.Hex("#979daa"),
	accent: ui.Hex("#0a85c2"), selected: ui.Hex("#e4e8ee"), green: ui.Hex("#16884f"), red: ui.Hex("#d2452f"),
	yellow: ui.Hex("#b7791f"), hover: ui.Hex("#eceef2"), accentHover: ui.Hex("#1494d0"), accentPressed: ui.Hex("#0872a7"),
	accentText: ui.Hex("#ffffff"), termFg: ui.Hex("#1f232c"),
}

// The colors in use, read as the view builds; usePalette switches them.
var (
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected ui.Color
	green, red, yellow, hover                                                  ui.Color
	// edge is the hairline round the cards: the text, faint, so that it
	// lets the ground through.
	edge    ui.Color
	current palette
	dark    bool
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
type scopeMark struct{}

func init() { usePalette(true) }

func usePalette(isDark bool) {
	p := lightPalette
	if isDark {
		p = darkPalette
	}
	current, dark = p, isDark
	bg, bgSide, bgCenter, bgRaised, border, fg, muted, faint, accent, selected = p.bg, p.bgSide, p.bgCenter, p.bgRaised, p.border, p.fg, p.muted, p.faint, p.accent, p.selected
	green, red, yellow, hover = p.green, p.red, p.yellow, p.hover
	edge = p.fg.Alpha(.07)
	if !isDark {
		edge = p.fg.Alpha(.09)
	}
}

// scrollbarWidth is the scroll bars' thumb, which lies over a list 3 DIPs
// in from its edge; barRoom keeps a list's buttons at the end of its rows
// clear of it.
const scrollbarWidth, barRoom = 4, 8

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
	// Text selection must stand out from both the input and panel surfaces.
	t.Selection = accent.Alpha(.38)
	t.Focus = accent
	t.Danger = red
	t.Success = green
	// Scroll bars are slim and faint: they say where a list is, and stay
	// out of the way of what it shows (6 DIPs and 32% black by default).
	t.ScrollbarWidth = scrollbarWidth
	t.Scrollbar = fg.Alpha(.18)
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
	"usage":    svg(`<path d="M4 20h16M6 16v-5M12 16V4M18 16V8"/>`),
	"copy":     svg(`<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V3H3v13h5"/>`),
	"edit":     svg(`<path d="m15 4 5 5M4 20l5-1L21 7l-5-5L4 14Z"/>`),
	"trash":    svg(`<path d="M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7M14 10v7"/>`),
	"image":    svg(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8" cy="8" r="2"/><path d="m3 17 5-5 4 4 4-6 5 7"/>`),
	"folder":   svg(`<path d="M3 7V5h6l2 2h10v12H3Z"/>`),
	"plus":     svg(`<path d="M12 5v14M5 12h14"/>`),
	"terminal": svg(`<path d="m5 6 5 6-5 6m8 0h6"/>`),
	"chevron":  svg(`<path d="m9 5 7 7-7 7"/>`),
	"unfold":   svg(`<path d="m7 15 5 4 5-4M7 9l5-4 5 4"/>`),
	"fold":     svg(`<path d="m7 20 5-4 5 4M7 4l5 4 5-4"/>`),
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
	"down":     svg(`<path d="m7 10 5 5 5-5"/>`),
	"up":       svg(`<path d="m7 14 5-5 5 5"/>`),
	"vscode":   svg(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m10 9.5-2.5 2.5 2.5 2.5m4-5 2.5 2.5-2.5 2.5"/>`),
	"cursor":   svg(`<path d="M12 2 3 7v10l9 5 9-5V7Z"/><path d="m3 7 9 5 9-5M12 12v10"/>`),
	"windsurf": svg(`<path d="M3 15c3-1 4-6 8-6s4 4 7 4 3-2 3-2M3 19c3-1 4-4 8-4s4 3 7 3"/>`),
	"files":    svg(`<path d="M9 3h7l4 4v11H9Z"/><path d="M16 3v4h4M5 7v14h11"/>`),
	"changes":  svg(`<path d="M12 4v8M8 8h8M8 19h8"/>`),
	"back":     svg(`<path d="m15 5-7 7 7 7"/>`),
	"list":     svg(`<path d="M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01"/>`),
	"app":      svg(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 9h18"/>`),
	"eye":      svg(`<path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>`),
	"code":     svg(`<path d="m8 7-5 5 5 5m8-10 5 5-5 5"/>`),
	"grid":     svg(`<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>`),
	"tree":     svg(`<path d="M21 12h-8M21 6H8M21 18h-8M3 6v4a2 2 0 0 0 2 2h3M3 10v6a2 2 0 0 0 2 2h3"/>`),
}

func icon(c *ui.Context, name string) ui.Element {
	i := icons[name]
	if i == nil {
		i = icons["file"]
	}
	return ui.Icon(c, i).Size(16, 16).Shrink(0)
}
func iconButton(c *ui.Context, key, name, label string) ui.Element {
	return iconButtonWith(c, key, label, func() { icon(c, name) })
}

// iconButtonWith is an icon button showing what pic builds.
func iconButtonWith(c *ui.Context, key, label string, pic func()) ui.Element {
	return toneButton(c, key, label, muted, pic)
}

// toneButton is an icon button in tone at rest, in the text's color under
// the pointer.
func toneButton(c *ui.Context, key, label string, tone ui.Color, pic func()) ui.Element {
	e := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).Size(28, 28).Center().Radius(6).TextColor(tone).Background(fg.Alpha(0))
	// A tint of the text shows on the ground and on any card alike.
	if e.Pressed() {
		e.Background(fg.Alpha(.1)).TextColor(fg)
	} else if e.Hovered() {
		e.Background(fg.Alpha(.06)).TextColor(fg)
	}
	e.Transition(fade).Children(pic)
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

// brand is an agent's mark and tint: the color of its mark, or the text's
// for a mark in black and white.
func brand(name string) (*ui.SVG, ui.Color) {
	mark, col := logos[name], fg
	switch name {
	case "Claude Code":
		col = ui.Hex("#d97757")
	case "Gemini CLI", "Antigravity CLI":
		col = ui.Hex("#4893fc")
	case "CodeBuddy Code":
		col = ui.Hex("#7b61ff")
	case agentCustom:
		mark, col = icons["terminal"], yellow
	}
	if mark == nil {
		mark, col = icons["terminal"], muted
	}
	return mark, col
}

// agentIcon is an agent's mark on a tile of its tint, or a neutral one.
func agentIcon(c *ui.Context, name string, size float32) {
	mark, col := brand(name)
	tint := col.Alpha(.14)
	if col == muted || col == fg {
		tint = bgRaised
	}
	ui.Box(c).Size(size, size).Center().Radius(size/4 + 1).Background(tint).Shrink(0).Children(func() {
		ui.Icon(c, mark).Size(size*.6, size*.6).Shrink(0).TextColor(col)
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
	flipped := want != dark
	usePalette(want)
	a.theme = makeTheme(fontList(a.state.UIFont, uiFont))
	if flipped {
		// Not while the frame is built: it makes the terminals' views anew.
		go a.post(a.redisplayCore)
	}
	for _, l := range a.live {
		l.Term.SetTheme(terminalTheme(), nil)
		l.Term.SetMinimumContrast(minContrast())
	}
}
