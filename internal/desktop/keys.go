package desktop

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

// The app's own shortcuts use Command on macOS. Elsewhere they use
// Ctrl+Shift, as terminal apps do, and leave plain Ctrl keys to the programs
// in the terminal: Ctrl+R searches shell history, Ctrl+B and Ctrl+J edit the
// line, Ctrl+\ quits.
var (
	mac    = ui.Cmd == ui.Super
	appMod = map[bool]ui.Modifiers{true: ui.Super, false: ui.Ctrl | ui.Shift}[mac]
	// Tabs by number: Ctrl+Alt elsewhere, as Windows Terminal.
	tabMod = map[bool]ui.Modifiers{true: ui.Super, false: ui.Ctrl | ui.Alt}[mac]
)

// shortcut names the app shortcut for key, as menus show it.
func shortcut(key string) string {
	if mac {
		return "⌘" + key
	}
	return "Ctrl+Shift+" + key
}

// cmdShortcut names a shortcut taken with Command, or plain Ctrl elsewhere,
// for keys no terminal program uses, such as the comma.
func cmdShortcut(key string) string {
	if mac {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

var digitKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

func (a *App) shortcuts(c *ui.Context) {
	keys := []struct {
		mods ui.Modifiers
		key  ui.Key
		fn   func()
	}{
		{appMod, ui.KeyP, a.openPalette},
		{appMod, ui.KeyK, a.openPalette},
		{appMod, ui.KeyT, a.createTerminal},
		{appMod, ui.KeyO, func() { a.editProject("") }},
		{appMod, ui.KeyW, a.closeFrontTerminal},
		{appMod, ui.KeyB, func() { a.focusMode = !a.focusMode }},
		{appMod, ui.KeyR, func() { a.refreshCatalog(); a.refresh() }},
		{appMod, ui.KeyJ, a.nextAttention},
		{appMod, ui.KeyBackslash, a.toggleSplit},
		{ui.Cmd, ui.KeyComma, a.openSettings},
		{ui.Ctrl, ui.KeyTab, func() { a.cycleTab(1) }},
		{ui.Ctrl | ui.Shift, ui.KeyTab, func() { a.cycleTab(-1) }},
	}
	for _, k := range keys {
		if c.Shortcut(k.mods, k.key) {
			k.fn()
		}
	}
	if p := a.preview; p != nil && p.Doc != nil && c.Shortcut(ui.Cmd, ui.KeyS) {
		a.saveDocument(p.Doc, false)
	}
	for i, key := range digitKeys {
		if c.Shortcut(tabMod, key) {
			a.tabAt(i)
		}
	}
}

func (a *App) projectTabs() []string {
	var ids []string
	for _, t := range a.terminals {
		if t.ProjectID == a.state.ActiveProject {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

func (a *App) cycleTab(step int) {
	ids := a.projectTabs()
	if len(ids) == 0 {
		return
	}
	i := 0
	for j, id := range ids {
		if id == a.state.ActiveSession {
			i = j + step
		}
	}
	a.selectTab(ids[(i%len(ids)+len(ids))%len(ids)])
}

func (a *App) tabAt(i int) {
	if ids := a.projectTabs(); i < len(ids) {
		a.selectTab(ids[i])
	}
}

// closeFrontTerminal closes the terminal in front, asking first when an
// agent runs in it.
func (a *App) closeFrontTerminal() {
	id := a.state.ActiveSession
	l := a.live[id]
	if l == nil || !slices.Contains(a.projectTabs(), id) {
		return
	}
	if l.Running && l.Detected.Name != "" {
		a.ask(fmt.Sprintf("关闭终端并停止正在运行的 %s？", l.Detected.Name), func() { a.closeTerminal(id) })
		return
	}
	a.closeTerminal(id)
}
