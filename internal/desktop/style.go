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
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
}

// The icons follow Lucide's geometry (ISC licence): a 24-unit grid, round
// caps and joins, corners rounded rather than mitred.
var icons = map[string]*ui.SVG{
	"usage":    svg(`<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M18 17V9M13 17V5M8 17v-3"/>`),
	"copy":     svg(`<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`),
	"edit":     svg(`<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/><path d="m15 5 4 4"/>`),
	"trash":    svg(`<path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2M10 11v6M14 11v6"/>`),
	"image":    svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.09-3.09a2 2 0 0 0-2.82 0L6 21"/>`),
	"folder":   svg(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`),
	"plus":     svg(`<path d="M5 12h14M12 5v14"/>`),
	"terminal": svg(`<path d="m4 17 6-6-6-6M12 19h8"/>`),
	"chevron":  svg(`<path d="m9 18 6-6-6-6"/>`),
	"unfold":   svg(`<path d="m7 15 5 5 5-5M7 9l5-5 5 5"/>`),
	"fold":     svg(`<path d="m7 20 5-5 5 5M7 4l5 5 5-5"/>`),
	"file":     svg(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4M16 13H8M16 17H8M10 9H8"/>`),
	"branch":   svg(`<path d="M6 3v12"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/>`),
	"refresh":  svg(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`),
	"settings": svg(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`),
	"close":    svg(`<path d="M18 6 6 18M6 6l12 12"/>`),
	"search":   svg(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`),
	"panel":    svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>`),
	"split":    svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/>`),
	"focus":    svg(`<path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/>`),
	"stop":     svg(`<rect width="12" height="12" x="6" y="6" rx="2"/>`),
	"play":     svg(`<path d="M6 4.5v15a1 1 0 0 0 1.5.86l12.5-7.5a1 1 0 0 0 0-1.72L7.5 3.64A1 1 0 0 0 6 4.5Z"/>`),
	"more":     svg(`<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>`),
	"arrow":    svg(`<path d="M5 12h14M12 5l7 7-7 7"/>`),
	"check":    svg(`<path d="M20 6 9 17l-5-5"/>`),
	"todo":     svg(`<rect width="6" height="6" x="3" y="5" rx="1.5"/><path d="m3 17 2 2 4-4M13 6h8M13 12h8M13 18h8"/>`),
	"spark":    svg(`<path d="M9.94 15.5A2 2 0 0 0 8.5 14.06l-6.13-1.58a.5.5 0 0 1 0-.96L8.5 9.94A2 2 0 0 0 9.94 8.5l1.58-6.13a.5.5 0 0 1 .96 0l1.58 6.13a2 2 0 0 0 1.44 1.44l6.13 1.58a.5.5 0 0 1 0 .96l-6.13 1.58a2 2 0 0 0-1.44 1.44l-1.58 6.13a.5.5 0 0 1-.96 0z"/>`),
	"down":     svg(`<path d="m6 9 6 6 6-6"/>`),
	"up":       svg(`<path d="m18 15-6-6-6 6"/>`),
	"vscode":   svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="m10 9.5-2.5 2.5 2.5 2.5M14 9.5l2.5 2.5-2.5 2.5"/>`),
	"cursor":   svg(`<path d="M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73z"/><path d="M12 22V12M3.3 7l8.7 5 8.7-5"/>`),
	"windsurf": svg(`<path d="M2 6c.6.5 1.2 1 2.5 1C7 7 7 5 9.5 5c2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 12c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 18c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/>`),
	"files":    svg(`<path d="M20 7h-3a2 2 0 0 1-2-2V2"/><path d="M9 18a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h7l4 4v10a2 2 0 0 1-2 2Z"/><path d="M3 7.6v12.8A1.6 1.6 0 0 0 4.6 22h9.8"/>`),
	"changes":  svg(`<path d="M12 3v14M5 10h14M5 21h14"/>`),
	"back":     svg(`<path d="m15 18-6-6 6-6"/>`),
	"list":     svg(`<path d="M3 12h.01M3 18h.01M3 6h.01M8 12h13M8 18h13M8 6h13"/>`),
	"app":      svg(`<rect width="20" height="16" x="2" y="4" rx="2"/><path d="M2 8h20M6 4v4M10 4v4"/>`),
	"eye":      svg(`<path d="M2.06 12.35a1 1 0 0 1 0-.7 10.75 10.75 0 0 1 19.88 0 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-19.88 0"/><circle cx="12" cy="12" r="3"/>`),
	"code":     svg(`<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>`),
	"grid":     svg(`<rect width="7" height="7" x="3" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="14" rx="1.5"/><rect width="7" height="7" x="3" y="14" rx="1.5"/>`),
	"tree":     svg(`<path d="M21 12h-8M21 6H8M21 18h-8M3 6v4c0 1.1.9 2 2 2h3M3 10v6c0 1.1.9 2 2 2h3"/>`),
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
