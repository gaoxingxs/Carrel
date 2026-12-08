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

// keyBinding is one of the app's shortcuts, as it works and as the
// shortcut list shows it, under group.
type keyBinding struct {
	group, name string // English, as T translates them
	mods        ui.Modifiers
	key         ui.Key
	keyName     string
	// fn runs on the key anywhere; nil for a key taken only in some
	// places, which shortcuts handles itself.
	fn func()
}

// keyBindings are every shortcut of the app, in the order the list shows
// them. Two in a row with one name are two keys for it.
func (a *App) keyBindings() []keyBinding {
	if a.cachedKeyBindings != nil {
		return a.cachedKeyBindings
	}
	a.cachedKeyBindings = []keyBinding{
		{"General", "Command palette", appMod, ui.KeyP, "P", a.openPalette},
		{"General", "Command palette", appMod, ui.KeyK, "K", a.openPalette},
		{"General", "Settings", ui.Cmd, ui.KeyComma, ",", a.openSettings},
		{"General", "Keyboard shortcuts", appMod, ui.KeySlash, "/", a.toggleKeysDialog},
		{"General", "New conversation", appMod, ui.KeyL, "L", a.openNewChat},
		{"General", "Add project", appMod, ui.KeyO, "O", func() { a.editProject("") }},
		{"General", "Refresh files and Git", appMod, ui.KeyR, "R", func() { a.refreshCatalog(); a.fsearch.stale = true; a.refresh() }},
		{"Tabs", "New terminal", appMod, ui.KeyT, "T", a.createTerminal},
		{"Tabs", "Close tab", appMod, ui.KeyW, "W", a.closeFrontTerminal},
		{"Tabs", "Next tab", ui.Ctrl, ui.KeyTab, "Tab", func() { a.cycleTab(1) }},
		{"Tabs", "Previous tab", ui.Ctrl | ui.Shift, ui.KeyTab, "Tab", func() { a.cycleTab(-1) }},
		{"Tabs", "Go to tab 1–9", tabMod, 0, "1–9", nil},
		{"Tabs", "Split", appMod, ui.KeyBackslash, "\\", a.toggleSplit},
		{"Views", "Next agent that needs you", appMod, ui.KeyJ, "J", a.nextAttention},
		{"Views", "All agents", appMod, ui.KeyA, "A", a.toggleOverview},
		{"Views", "Tasks", appMod, ui.KeyD, "D", a.toggleTasks},
		{"Views", "Worktrees", appMod, ui.KeyN, "N", a.openWorktrees},
		{"Views", "Focus mode", appMod, ui.KeyB, "B", func() { a.focusMode = !a.focusMode }},
		{"Files and chat", "Save", ui.Cmd, 0, "S", nil},
		{"Files and chat", "Search in files", appMod, 0, "F", nil},
		{"Files and chat", "Search conversation", appMod, 0, "F", nil},
	}
	return a.cachedKeyBindings
}

// keyCaps are the keys of a shortcut, one cap each: modifiers in the
// platform's order, then the key.
func keyCaps(mods ui.Modifiers, key string) []string {
	var caps []string
	add := func(m ui.Modifiers, macName, name string) {
		if mods&m == 0 {
			return
		}
		if mac {
			name = macName
		}
		caps = append(caps, name)
	}
	if mac {
		add(ui.Ctrl, "⌃", "")
		add(ui.Alt, "⌥", "")
		add(ui.Shift, "⇧", "")
		add(ui.Super, "⌘", "")
	} else {
		add(ui.Ctrl, "", "Ctrl")
		add(ui.Alt, "", "Alt")
		add(ui.Shift, "", "Shift")
		add(ui.Super, "", "Win")
	}
	return append(caps, key)
}

func (a *App) shortcuts() {
	if !mac {
		ui.Shortcut(ui.Ctrl, ui.KeyK, modelAction(func() {
			if a.devices.selected == "" && (a.live[a.state.ActiveSession] == nil || a.chats[a.state.ActiveSession] != nil && !a.chats[a.state.ActiveSession].terminal) {
				a.openPalette()
			}
		}))
	}
	search := modelAction(func() {
		if a.devices.selected != "" || a.palette.Open {
			return
		}
		if v := a.chats[a.state.ActiveSession]; v != nil && !v.terminal && !a.overview && !a.tasks.Open && !a.usage.Open && a.preview == nil {
			v.showAnchors()
		} else {
			a.openFileSearch()
		}
	})
	ui.Shortcut(appMod, ui.KeyF, search)
	if !mac {
		ui.Shortcut(ui.Ctrl, ui.KeyF, modelAction(func() {
			if v := a.chats[a.state.ActiveSession]; a.devices.selected == "" && v != nil && !v.terminal && !a.overview && !a.tasks.Open && !a.usage.Open && a.preview == nil && !a.palette.Open {
				v.showAnchors()
			}
		}))
	}
	ui.Shortcut(0, ui.KeyEscape, modelAction(func() {
		if v := a.chats[a.state.ActiveSession]; v != nil && v.outline {
			v.closeSearch()
		}
	}))
	for _, k := range a.keyBindings() {
		if k.fn == nil {
			continue
		}
		ui.Shortcut(k.mods, k.key, modelAction(func() {
			if a.devices.selected == "" || k.key == ui.KeyComma || k.key == ui.KeyB {
				k.fn()
			}
		}))
	}
	ui.Shortcut(ui.Cmd, ui.KeyS, modelAction(func() {
		if a.devices.selected == "" {
			if p := a.frontDocument(); p != nil {
				a.saveDocument(p.Doc, false)
			}
		}
	}))
	for i, key := range digitKeys {
		ui.Shortcut(tabMod, key, modelAction(func() {
			if a.devices.selected == "" {
				a.tabAt(i)
			}
		}))
	}
}

// The terminal receives keys before window shortcuts in MyGo 1.x. Consume
// only Carrel bindings here; ordinary Ctrl/Alt input remains the CLI's.
func (a *App) terminalKey(mods ui.Modifiers, key ui.Key) (handled bool) {
	defer func() {
		if handled && a.uiModel != nil {
			a.uiModel.publish()
		}
	}()
	remote := a.devices.selected != ""
	for _, binding := range a.keyBindings() {
		if binding.fn != nil && binding.mods == mods && binding.key == key && (!remote || key == ui.KeyComma || key == ui.KeyB) {
			binding.fn()
			return true
		}
	}
	if remote {
		return false
	}
	if mods == appMod && key == ui.KeyF {
		a.openFileSearch()
		return true
	}
	if mods == ui.Cmd && key == ui.KeyS {
		if p := a.frontDocument(); p != nil {
			a.saveDocument(p.Doc, false)
			return true
		}
	}
	if mods == tabMod {
		for i, digit := range digitKeys {
			if key == digit {
				a.tabAt(i)
				return true
			}
		}
	}
	return false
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
	if v := a.deviceView(); v != nil {
		v.session = ""
		a.syncDeviceConversation()
		return
	}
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
		a.ask(Tf("Close the terminal and stop %s?", l.Detected.Name), func() { a.stopLocalTerminal(id, false) })
		return
	}
	a.stopLocalTerminal(id, false)
}
