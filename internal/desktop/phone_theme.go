package desktop

import (
	"fmt"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

// Called on the main thread. Cache the encoding: syncPhone also runs on paints.
func (a *App) phoneTerminalTheme() remote.TerminalTheme {
	p := &a.phone
	colors := [4]ui.Color{bgCenter, gray.step(12), gray.step(11), accent}
	if p.terminalColors == colors && p.terminalDark == dark {
		return p.terminalTheme
	}
	t := terminalTheme()
	hex := func(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	out := remote.TerminalTheme{Foreground: hex(t.Foreground), Background: hex(t.Background), Cursor: hex(t.Cursor), Selection: hex(t.Selection), MinimumContrast: minContrast()}
	for i, color := range t.Palette {
		out.Palette[i] = hex(color)
	}
	p.terminalColors, p.terminalDark, p.terminalTheme = colors, dark, out
	return out
}
