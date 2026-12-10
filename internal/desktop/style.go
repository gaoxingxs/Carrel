package desktop

import (
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	menuIcons     sync.Map
	menuIconNames sync.Map
)

// menuIcon is an icon for the window's menus, drawn in the muted text
// color: on the menus' soft highlight it keeps its color.
func menuIcon(name string) *mygo.MenuIcon {
	hex := fmt.Sprintf("#%02x%02x%02x", muted.R, muted.G, muted.B)
	key := name + "|" + hex
	if icon, ok := menuIcons.Load(key); ok {
		return icon.(*mygo.MenuIcon)
	}
	source, ok := iconPaths[icons[name]]
	if !ok {
		return nil
	}
	pic, err := mygo.NewMenuIconSVG(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="`+hex+`" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">`+source+`</svg>`)), false)
	if err != nil {
		return nil
	}
	icon, _ := menuIcons.LoadOrStore(key, pic)
	menuIconNames.Store(icon, name)
	return icon.(*mygo.MenuIcon)
}

// Surfaces, as Lody lays them: the sidebar lies flat on the window's
// ground, and the center and the inspector are panels on it, a shade apart
// and edged with a hairline; dialogs and menus are raised above. One
// primary marks only what is in front or needs the person. Every color is
// a step of a scale (colors.go).
var (
	bg, bgSide, bgCenter, bgRaised, bgElevated, border, fg, muted, faint style.Color
	// accent fills (step 9); accentInk is text and icons in the primary
	// (step 11), which reads on every ground; onAccent is text on a fill.
	accent, accentHover, accentPressed, accentInk, onAccent style.Color
	green, red, yellow                                      style.Color
	// lamp is the one warm light in the window, the lamp of the app's
	// mark: an agent waiting on the person. It is a mark, never a ground,
	// a tinted row or a border round a card, so that it stands alone.
	lamp style.Color
	// edge is the hairline round the cards: the text, faint, so that it
	// lets the ground through.
	edge style.Color
	dark bool
)

// Shared transitions retain their explicit timings across the 1.0 default change.
var (
	fade      = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})
	easeFluid = ui.CubicBezier(.32, .72, 0, 1)
	slide     = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: .12}}
	paneEnter = style.Of(style.Enter(style.Opacity(0)), ui.Animate(&ui.Transition{
		Opacity: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}}))
	tabMotion = style.Of(style.Enter(style.Width(0), style.Opacity(0)),
		style.Exit(style.Width(0), style.Opacity(0)), ui.Animate(&ui.Transition{
			Colors: true, Width: true, Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}}))
)

// The marks under the tab in front: one each, sliding from tab to tab.
type tabMark struct{}
type panelMark struct{}
type scopeMark struct{}

func init() { usePalette(true) }

// paletteID is the preset in use (themePresets).
var paletteID string

// backdropMode is the active window vibrancy preference ("", "frosted", "off").
var backdropMode string

var backdropValues = []string{"", "frosted", "off"}

func backdropVibrancy(mode string) mygo.Vibrancy {
	switch mode {
	case "off":
		return mygo.VibrancyNone
	case "frosted":
		return mygo.VibrancyAcrylic
	default:
		// Soft, restrained system backdrop: Windows 11 Tabbed (Mica Alt)
		// designed for tabbed titlebar + sidebar apps, and macOS under-window
		// vibrancy. Gracefully falls back to opaque on Linux or Reduce Transparency.
		return mygo.VibrancyTabbed
	}
}

func themeSource(pref string) mygo.ThemeSource {
	switch pref {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

// backdropVeil softens raw DWM Mica/Acrylic bleed so the sidebar and title bar
// stay tonally cohesive with the main workspace panels in both light and dark modes.
func backdropVeil(mode string, isDark bool) style.Color {
	if mode == "frosted" {
		if isDark {
			return style.RGBA(11, 11, 14, .56)
		}
		return style.RGBA(244, 244, 247, .64)
	}
	if isDark {
		return style.RGBA(9, 9, 11, .16)
	}
	return style.RGBA(244, 244, 247, .22)
}

// usePalette uses Carrel's palette, light or dark.
func usePalette(isDark bool) { usePreset(themePresets[0], isDark) }

// usePreset uses a preset's palette, light or dark.
func usePreset(p themePreset, isDark bool) {
	sc := p.scalesFor(isDark)
	dark, paletteID = isDark, p.ID
	gray, primary, danger = sc.gray, sc.primary, sc.red
	g := gray.step
	// Light: crisp alabaster canvas/sidebar (step 3), frosted inspector (step 2),
	// pure white floating center stage and elevated overlays (step 1).
	// Dark: deep obsidian canvas/sidebar (step 1), inspector (step 2),
	// elevated center stage (step 3), and raised dialogs/popovers (step 4).
	bg, bgSide, bgCenter, bgElevated, bgRaised = g(3), g(2), g(1), g(1), g(4)
	if isDark {
		bg, bgSide, bgCenter, bgElevated, bgRaised = g(1), g(2), g(3), g(4), g(4)
	}
	border = g(6)
	fg, muted, faint = g(12), g(11), g(9)
	accent, accentHover, accentInk = primary.step(9), primary.step(10), primary.step(11)
	// Text on the primary is white, or near black on a light one, as on
	// Lody's cyan.
	onAccent = style.Hex("#ffffff")
	if 0.2126*float64(accent.R)+0.7152*float64(accent.G)+0.0722*float64(accent.B) > 160 {
		onAccent = style.Hex("#0b0c0d")
	}
	accentPressed = primary.step(11)
	if isDark {
		accentPressed = primary.step(8)
	}
	green, red, yellow = sc.green.step(11), sc.red.step(11), sc.amber.step(11)
	lamp = sc.amber.step(9)
	edge = style.RGBA(255, 255, 255, .085)
	if !isDark {
		edge = fg.Alpha(.085)
	}
	useFills(isDark)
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
	// Controls are components: their face, hovered and pressed, steps 3 to
	// 5 (light, a field lies white on its card), edged with step 7.
	t.Surface, t.SurfaceHover, t.SurfacePressed = controlFace, gray.step(3), gray.step(4)
	if dark {
		t.SurfaceHover, t.SurfacePressed = gray.step(4), gray.step(5)
	}
	t.Border = controlBorder
	t.Text = fg
	t.TextMuted = muted
	t.Accent = accent
	t.AccentHover = accentHover
	t.AccentPressed = accentPressed
	t.AccentText = onAccent
	t.InactiveAccent = accent
	// Text selection must stand out from both the input and panel surfaces.
	t.Selection = accent.Alpha(.28)
	if dark {
		t.Selection = accent.Alpha(.38)
	}
	// The focus ring is the primary itself, as Lody's.
	t.Focus = accent
	t.FocusRingWidth = 2
	t.Danger = red
	t.Warning = yellow
	t.Success = green
	// Scroll bars are slim and faint: they say where a list is, and stay
	// out of the way of what it shows (6 DIPs and 32% black by default).
	t.ScrollbarWidth = scrollbarWidth
	t.Scrollbar = fg.Alpha(.18)
	t.Radius = radiusControl
	t.FontSize = textLabel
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
	t.Foreground = gray.step(12).Mix(gray.step(11), .25)
	t.Cursor = accent
	t.Selection = bgCenter.Mix(accent, .32)
	return t
}

// panelSearchField gives panel filters the same idle and focused appearance.
func panelSearchField() ui.Element {
	e := ui.Row().Style(style.Height(heightControl), style.Padding(0, 2, 0, 9), style.Gap(4), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fg.Alpha(.04))
	}), style.BorderWidth(1), style.BorderColor(style.Transparent), style.NoShrink(true))
	e.Style(themeStyle(func() style.
		Attr {
		return style.FocusWithin(

			style.BorderWidth(1), style.BorderColor(accent), style.Background(controlFace))
	}))

	return e.Style(fade)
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
func isDarkColor(c style.Color) bool {
	return 0.2126*float64(c.R)+0.7152*float64(c.G)+0.0722*float64(c.B) < 128
}

// iconPaths are the icons' shapes, from which menuIcon draws them in a
// color.
var iconPaths = map[*ui.SVG]string{}

func svg(path string) *ui.SVG {
	s := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
	iconPaths[s] = path
	return s
}

// The icons follow Lucide's geometry (ISC licence): a 24-unit grid, round
// caps and joins, corners rounded rather than mitred.
var icons = map[string]*ui.SVG{
	"usage":           svg(`<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M18 17V9M13 17V5M8 17v-3"/>`),
	"daily-dashboard": svg(`<path d="M3.34 19.5a10 10 0 1 1 17.32 0"/><path d="m12 14.5 4-4.5"/><circle cx="12" cy="14.5" r="1.2"/>`),
	"copy":            svg(`<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`),
	"edit":            svg(`<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/><path d="m15 5 4 4"/>`),
	"trash":           svg(`<path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2M10 11v6M14 11v6"/>`),
	"image":           svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.09-3.09a2 2 0 0 0-2.82 0L6 21"/>`),
	"folder":          svg(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`),
	"folder-plus":     svg(`<path d="M12 10v6M9 13h6"/><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`),
	"new-chat":        svg(`<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>`),
	"plus":            svg(`<path d="M5 12h14M12 5v14"/>`),
	"terminal":        svg(`<path d="m4 17 6-6-6-6M12 19h8"/>`),
	"monitor":         svg(`<rect width="20" height="14" x="2" y="3" rx="2"/><path d="M8 21h8M12 17v4"/>`),
	"server":          svg(`<rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><path d="M6 6h.01M6 18h.01"/>`),
	"chevron":         svg(`<path d="m9 18 6-6-6-6"/>`),
	"minus":           svg(`<path d="M5 12h14"/>`),
	"fit":             svg(`<path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/>`),
	"chat":            svg(`<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>`),
	"unfold":          svg(`<path d="m7 15 5 5 5-5M7 9l5-5 5 5"/>`),
	"fold":            svg(`<path d="m7 20 5-5 5 5M7 4l5 5 5-5"/>`),
	"file":            svg(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4M16 13H8M16 17H8M10 9H8"/>`),
	"branch":          svg(`<path d="M6 3v12"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/>`),
	"refresh":         svg(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`),
	"settings":        svg(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`),
	"close":           svg(`<path d="M18 6 6 18M6 6l12 12"/>`),
	"search":          svg(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`),
	"panel":           svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>`),
	"split":           svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M12 3v18"/>`),
	"focus":           svg(`<path d="M8 3H5a2 2 0 0 0-2 2v3M21 8V5a2 2 0 0 0-2-2h-3M3 16v3a2 2 0 0 0 2 2h3M16 21h3a2 2 0 0 0 2-2v-3"/>`),
	"stop":            svg(`<rect width="12" height="12" x="6" y="6" rx="2"/>`),
	"play":            svg(`<path d="M6 4.5v15a1 1 0 0 0 1.5.86l12.5-7.5a1 1 0 0 0 0-1.72L7.5 3.64A1 1 0 0 0 6 4.5Z"/>`),
	"more":            svg(`<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>`),
	"arrow":           svg(`<path d="M5 12h14M12 5l7 7-7 7"/>`),
	"send":            svg(`<path d="M12 19V5M5 12l7-7 7 7"/>`),
	"check":           svg(`<path d="M20 6 9 17l-5-5"/>`),
	"todo":            svg(`<rect width="6" height="6" x="3" y="5" rx="1.5"/><path d="m3 17 2 2 4-4M13 6h8M13 12h8M13 18h8"/>`),
	"spark":           svg(`<path d="M9.94 15.5A2 2 0 0 0 8.5 14.06l-6.13-1.58a.5.5 0 0 1 0-.96L8.5 9.94A2 2 0 0 0 9.94 8.5l1.58-6.13a.5.5 0 0 1 .96 0l1.58 6.13a2 2 0 0 0 1.44 1.44l6.13 1.58a.5.5 0 0 1 0 .96l-6.13 1.58a2 2 0 0 0-1.44 1.44l-1.58 6.13a.5.5 0 0 1-.96 0z"/>`),
	"down":            svg(`<path d="m6 9 6 6 6-6"/>`),
	"up":              svg(`<path d="m18 15-6-6-6 6"/>`),
	"vscode":          svg(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="m10 9.5-2.5 2.5 2.5 2.5M14 9.5l2.5 2.5-2.5 2.5"/>`),
	"cursor":          svg(`<path d="M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73z"/><path d="M12 22V12M3.3 7l8.7 5 8.7-5"/>`),
	"windsurf":        svg(`<path d="M2 6c.6.5 1.2 1 2.5 1C7 7 7 5 9.5 5c2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 12c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1M2 18c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/>`),
	"files":           svg(`<path d="M20 7h-3a2 2 0 0 1-2-2V2"/><path d="M9 18a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h7l4 4v10a2 2 0 0 1-2 2Z"/><path d="M3 7.6v12.8A1.6 1.6 0 0 0 4.6 22h9.8"/>`),
	"changes":         svg(`<path d="M12 3v14M5 10h14M5 21h14"/>`),
	"back":            svg(`<path d="m15 18-6-6 6-6"/>`),
	"forward":         svg(`<path d="m9 6 6 6-6 6"/>`),
	"list":            svg(`<path d="M3 12h.01M3 18h.01M3 6h.01M8 12h13M8 18h13M8 6h13"/>`),
	"app":             svg(`<rect width="20" height="16" x="2" y="4" rx="2"/><path d="M2 8h20M6 4v4M10 4v4"/>`),
	"tag":             svg(`<path d="M12.586 2.586A2 2 0 0 0 11.172 2H4a2 2 0 0 0-2 2v7.172a2 2 0 0 0 .586 1.414l8.704 8.704a2.426 2.426 0 0 0 3.42 0l6.58-6.58a2.426 2.426 0 0 0 0-3.42z"/><circle cx="7.5" cy="7.5" r="1"/>`),
	"cloud":           svg(`<path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z"/>`),
	"locate":          svg(`<path d="M2 12h3M19 12h3M12 2v3M12 19v3"/><circle cx="12" cy="12" r="7"/><circle cx="12" cy="12" r="3"/>`),
	"cloud-download":  svg(`<path d="M12 13v8l-4-4M12 21l4-4"/><path d="M4.393 15.269A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.436 8.284"/>`),
	"pull":            svg(`<path d="M12 17V3M6 11l6 6 6-6M19 21H5"/>`),
	"push":            svg(`<path d="M12 3v14M6 9l6-6 6 6M19 21H5"/>`),
	"keyboard":        svg(`<path d="M10 8h.01M12 12h.01M14 8h.01M16 12h.01M18 8h.01M6 8h.01M7 16h10M8 12h.01"/><rect width="20" height="16" x="2" y="4" rx="2"/>`),
	"phone":           svg(`<rect width="14" height="20" x="5" y="2" rx="2" ry="2"/><path d="M12 18h.01"/>`),
	"palette":         svg(`<path d="M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z"/><circle cx="13.5" cy="6.5" r="1"/><circle cx="17.5" cy="10.5" r="1"/><circle cx="6.5" cy="12.5" r="1"/><circle cx="8.5" cy="7.5" r="1"/>`),
	"eye":             svg(`<path d="M2.06 12.35a1 1 0 0 1 0-.7 10.75 10.75 0 0 1 19.88 0 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-19.88 0"/><circle cx="12" cy="12" r="3"/>`),
	"code":            svg(`<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>`),
	"external":        svg(`<path d="M15 3h6v6M10 14 21 3M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"/>`),
	"info":            svg(`<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>`),
	"grid":            svg(`<rect width="7" height="7" x="3" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="3" rx="1.5"/><rect width="7" height="7" x="14" y="14" rx="1.5"/><rect width="7" height="7" x="3" y="14" rx="1.5"/>`),
	"tree":            svg(`<path d="M21 12h-8M21 6H8M21 18h-8M3 6v4c0 1.1.9 2 2 2h3M3 10v6c0 1.1.9 2 2 2h3"/>`),
	"alert":           svg(`<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4M12 17h.01"/>`),
}

func icon(name string) ui.Element {
	i := icons[name]
	if i == nil {
		i = icons["file"]
	}
	return ui.Icon(i).Style(style.Width(16), style.Height(16), style.NoShrink(true))
}
func iconButton[V ui.StringValue](key, name string, label V) ui.Element {
	return iconButtonWith(key, label, func() { icon(name) })
}

// iconButtonWith is an icon button showing what pic builds.
func iconButtonWith[V ui.StringValue](key string, label V, pic func()) ui.Element {
	return toneButton(key, label, &muted, pic)
}

// toneButton is an icon button in tone at rest, in the text's color under
// the pointer.
func toneButton[V ui.StringValue](key string, label V, tone *style.Color, pic func()) ui.Element {
	return styleToneButton(ui.ButtonBase(), key, label, tone, pic)
}

func styleToneButton[V ui.StringValue](el ui.Element, key string, label V, tone *style.Color, pic func()) ui.Element {
	return el.Key(key).Label(label).Tooltip(label).Style(
		style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.TextColor(*tone)
		}), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}), themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover), style.TextColor(fg))
		}), themeStyle(func() style.Attr {
			return style.Pressed(style.Background(fillPressed), style.TextColor(fg))
		}), fade).Children(pic)
}

func appear(e ui.Element, from style.Transform) ui.Element {
	return e.Style(style.Enter(style.Pose(from), style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true}))
}

// brand is an agent's mark and tint: the color of its mark, or the text's
// for a mark in black and white.
func brand(name string) (*ui.SVG, style.Color) {
	mark, col := logos[name], fg
	switch name {
	case "Claude Code":
		col = style.Hex("#d97757")
	case "Gemini CLI", "Antigravity CLI":
		col = style.Hex("#4893fc")
	case "CodeBuddy Code":
		col = style.Hex("#7b61ff")
	case agentCustom:
		mark, col = icons["terminal"], yellow
	}
	if mark == nil {
		mark, col = icons["terminal"], muted
	}
	return mark, col
}

// agentIcon is an agent's mark on a tile of its tint, or a neutral one.
func agentIcon(name string, size float32) {
	mark, _ := brand(name)
	ui.Box().Style(style.Width(size), style.Height(size), style.Align(style.Center), style.Justify(style.Center), style.Radius(size/4+1), themeStyle(func() style.Attr {
		_, col := brand(name)
		tint := col.Alpha(.14)
		if col == muted || col == fg {
			tint = bgRaised
		}
		return style.Background(tint)
	}), style.NoShrink(true)).Children(func() {
		ui.Icon(mark).Style(style.Width(size*.6), style.Height(size*.6), style.NoShrink(true), themeStyle(func() style.Attr { _, col := brand(name); return style.TextColor(col) }))
	})
}

// followTheme resolves the saved preference or system appearance before a
// model publication; mounted theme attributes subscribe to that appearance.
func (a *App) followTheme() {
	if a.win != nil {
		wantSource := themeSource(a.state.Theme)
		if mygo.Theme.Source() != wantSource {
			mygo.Theme.SetSource(wantSource)
			a.win.SetWindowButtonsTheme(wantSource)
		}
	}
	want := a.systemDark
	switch a.state.Theme {
	case "dark":
		want = true
	case "light":
		want = false
	default:
		if a.win != nil {
			want = mygo.Theme.IsDark()
		}
	}
	a.syncAppIcon(want)
	wantVibrancy := backdropVibrancy(a.state.Backdrop)
	if a.win != nil && (!a.backdropSet || a.lastBackdrop != wantVibrancy) {
		a.win.SetVibrancy(wantVibrancy)
		a.lastBackdrop, a.backdropSet = wantVibrancy, true
	}
	backdropMode = a.state.Backdrop
	preset := presetFor(a.state.Palette)
	size := snapTextSize(a.state.UIFontSize)
	if want == dark && a.theme != nil && preset.ID == paletteID && size == textBase {
		return
	}
	flipped := want != dark
	useTextSize(size)
	usePreset(preset, want)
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
