package desktop

import (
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
	if v := a.chats[a.state.ActiveSession]; v != nil && !v.terminal && !a.overview && !a.tasks.Open && !a.usage.Open && a.preview == nil {
		if c.Shortcut(appMod, ui.KeyF) {
			v.showAnchors()
		}
	}
	keys := []struct {
		mods ui.Modifiers
		key  ui.Key
		fn   func()
	}{
		{appMod, ui.KeyP, a.openPalette},
		{appMod, ui.KeyK, a.openPalette},
		{appMod, ui.KeyT, a.createTerminal},
		{appMod, ui.KeyN, a.openWorktrees},
		{appMod, ui.KeyO, func() { a.editProject("") }},
		{appMod, ui.KeyW, a.closeFrontTerminal},
		{appMod, ui.KeyB, func() { a.focusMode = !a.focusMode }},
		{appMod, ui.KeyR, func() { a.refreshCatalog(); a.refresh() }},
		{appMod, ui.KeyJ, a.nextAttention},
		{appMod, ui.KeyA, a.toggleOverview},
		{appMod, ui.KeyD, a.toggleTasks},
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
	if p := a.frontDocument(); p != nil && c.Shortcut(ui.Cmd, ui.KeyS) {
		a.saveDocument(p.Doc, false)
	}
	for i, key := range digitKeys {
		if c.Shortcut(tabMod, key) {
			a.tabAt(i)
		}
	}
}

// frontDocument is the file in front: in the popup, else in the center.
func (a *App) frontDocument() *preview {
	if a.popup != nil {
		return a.popup
	}
	if a.preview != nil && a.preview.Doc != nil {
		return a.preview
	}
	return nil
}

// tabRef is a tab: a terminal's, or a file's.
type tabRef struct {
	ID   string
	File *preview
}

// allTabs are the project's tabs in the order the title bar shows them.
func (a *App) allTabs() []tabRef {
	var tabs []tabRef
	for _, id := range a.projectTabs() {
		tabs = append(tabs, tabRef{ID: id})
	}
	for _, p := range a.fileTabs {
		if p.ProjectID == a.state.ActiveProject && p.Worktree == a.selectedWorktree() {
			tabs = append(tabs, tabRef{File: p})
		}
	}
	return tabs
}

func (a *App) selectRef(t tabRef) {
	a.hideUsage()
	a.tasks.Open = false
	if t.File != nil {
		a.preview = t.File
		return
	}
	a.selectTab(t.ID)
}

func (a *App) projectTabs() []string {
	var ids []string
	for _, t := range a.terminals {
		if t.ProjectID == a.state.ActiveProject && a.inCurrentWorktree(t) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

func (a *App) cycleTab(step int) {
	tabs := a.allTabs()
	if len(tabs) == 0 {
		return
	}
	i := 0
	for j, t := range tabs {
		if t.File != nil && t.File == a.preview || t.File == nil && a.preview == nil && t.ID == a.state.ActiveSession {
			i = j + step
		}
	}
	a.selectRef(tabs[(i%len(tabs)+len(tabs))%len(tabs)])
}

func (a *App) tabAt(i int) {
	if tabs := a.allTabs(); i < len(tabs) {
		a.selectRef(tabs[i])
	}
}

// closeFrontTerminal closes the terminal in front, asking first when an
// agent runs in it.
func (a *App) closeFrontTerminal() {
	if a.usage.Open {
		a.hideUsage()
		return
	}
	if a.tasks.Open {
		a.hideUsage()
		a.tasks.Open = false
		return
	}
	if p := a.preview; p != nil && slices.Contains(a.fileTabs, p) {
		a.closeFileTab(p)
		return
	}
	id := a.state.ActiveSession
	l := a.live[id]
	if l == nil || !slices.Contains(a.projectTabs(), id) {
		return
	}
	if l.Running && l.Detected.Name != "" {
		a.ask(Tf("Close the terminal and stop %s?", l.Detected.Name), func() { a.closeTerminal(id) })
		return
	}
	a.closeTerminal(id)
}
