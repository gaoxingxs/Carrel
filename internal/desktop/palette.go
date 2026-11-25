package desktop

import (
	"sort"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// The command palette finds an action, a session, a terminal or a project
// by name and runs it, all from the keyboard.

type paletteItem struct {
	Title, Hint string
	Icon        string // an icon name, or an agent's name for its icon
	Agent       bool
	Run         func()
}

type commandPalette struct {
	Open     bool
	Query    string
	Selected int
	items    []paletteItem
	shown    []paletteItem
	shownFor string
}

func (a *App) openPalette() {
	a.palette = commandPalette{Open: true, items: a.paletteItems()}
	a.palette.filter()
}

func (a *App) paletteItems() []paletteItem {
	var items []paletteItem
	action := func(title, hint, icon string, run func()) {
		items = append(items, paletteItem{Title: title, Hint: hint, Icon: icon, Run: run})
	}
	action(T("New terminal"), shortcut("T"), "plus", a.createTerminal)
	action(T("Start agent…"), "", "spark", a.newSessionForm)
	action(T("Worktrees"), shortcut("N"), "branch", a.openWorktrees)
	action(T("Add project"), shortcut("O"), "folder", func() { a.editProject("") })
	action(T("All agents"), shortcut("A"), "grid", a.showOverview)
	action(T("Tasks"), shortcut("D"), "check", a.showTasks)
	action(T("Usage"), "", "usage", a.showUsage)
	if a.attentionCount() > 0 {
		action(T("Next agent that needs you"), shortcut("J"), "spark", a.nextAttention)
	}
	action(T("Split"), shortcut("\\"), "panel", a.toggleSplit)
	action(T("Focus mode"), shortcut("B"), "terminal", func() { a.focusMode = !a.focusMode })
	action(T("Show or hide the file panel"), "", "panel", func() { a.showRight = !a.showRight })
	for _, panel := range panelIcons {
		action(Tf("Open the %s panel", T(panel.name)), "", map[string]string{panelFiles: "file", panelChanges: "branch", panelGraph: "branch"}[panel.id], func() {
			a.panel, a.showRight, a.focusMode = panel.id, true, false
		})
	}
	action(T("Refresh files and Git"), shortcut("R"), "refresh", func() { a.refreshCatalog(); a.fsearch.stale = true; a.refresh() })
	if s := a.reviewSession(); s != nil {
		action(T("Review this session's changes"), "", "branch", func() { a.reviewChanges(s.ID) })
	}
	action(T("Settings"), cmdShortcut(","), "settings", a.openSettings)
	action(T("Keyboard shortcuts"), shortcut("/"), "keyboard", a.toggleKeysDialog)
	if dark {
		action(T("Switch to the light theme"), "", "settings", func() { a.state.Theme = "light"; a.save() })
	} else {
		action(T("Switch to the dark theme"), "", "settings", func() { a.state.Theme = "dark"; a.save() })
	}
	if a.core == nil && !a.coreRunning && !a.install.Running {
		action(T("Install herdr-core"), "", "plus", a.installCore)
	}
	for i, id := range a.projectTabs() {
		name := a.terminalTitle(id, T("Terminal"))
		if t := a.terminalInfo(id); t != nil && t.Agent == "Shell" && name == T("Terminal") {
			name = Tf("Terminal %d", i+1)
		}
		items = append(items, paletteItem{Title: name, Hint: T("Tab"), Icon: "terminal", Run: func() { a.selectTab(id) }})
	}
	for _, p := range a.state.Projects {
		items = append(items, paletteItem{Title: p.Name, Hint: T("Project"), Icon: "folder", Run: func() { a.selectProject(p.ID) }})
	}
	sessions := a.sessionOrder
	if len(sessions) != len(a.state.Sessions) {
		a.sidebarRows()
		sessions = a.sessionOrder
	}
	for _, j := range sessions {
		s := a.state.Sessions[j]
		hint := ""
		if p := a.state.Project(s.ProjectID); p != nil {
			hint = p.Name
		}
		items = append(items, paletteItem{Title: s.Name, Hint: hint, Icon: s.Agent, Agent: true, Run: func() { a.selectSession(s.ID) }})
	}
	return items
}

// match scores how well query fits text: its letters in order, best when
// together and early; -1 when they are not all there.
func match(text, query string) int {
	if query == "" {
		return 0
	}
	t, q := []rune(strings.ToLower(text)), []rune(strings.ToLower(query))
	if i := strings.Index(string(t), string(q)); i >= 0 {
		return 1000 - len([]rune(string(t)[:i]))
	}
	score, run, k := 0, 0, 0
	for i, r := range t {
		if k < len(q) && r == q[k] {
			k++
			run++
			score += run * 2
			if i == 0 || !unicode.IsLetter(t[i-1]) && !unicode.IsDigit(t[i-1]) {
				score += 3
			}
		} else {
			run = 0
		}
	}
	if k < len(q) {
		return -1
	}
	return score
}

func (p *commandPalette) filter() {
	if p.shownFor == p.Query && p.shown != nil {
		return
	}
	p.shownFor = p.Query
	type scored struct {
		item  paletteItem
		score int
		order int
	}
	var found []scored
	for i, item := range p.items {
		if s := max(match(item.Title, p.Query), match(item.Hint, p.Query)-200); s >= 0 {
			found = append(found, scored{item, s, i})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	p.shown = p.shown[:0]
	for _, f := range found {
		p.shown = append(p.shown, f.item)
	}
	p.Selected = 0
}

func (a *App) runPalette(i int) {
	if i < 0 || i >= len(a.palette.shown) {
		return
	}
	run := a.palette.shown[i].Run
	a.palette.Open = false
	run()
}

func (a *App) paletteView(c *ui.Context) {
	p := &a.palette
	ui.DialogBase(c.Key("palette"), &p.Open, func(backdrop, panel ui.Element) {
		// Held near the top, so that the list shrinking as one types does
		// not move the field.
		backdrop.Justify(ui.Start).Padding(96, 0, 0, 0)
		dialogLook(c, backdrop, panel)
		panel.Width(620).MaxWidthPercent(90).Clip()
		move := func(step int) func() {
			return func() {
				if n := len(p.shown); n > 0 {
					p.Selected = (p.Selected + step + n) % n
					a.paletteList.ScrollIntoView(p.Selected)
				}
			}
		}
		ui.Row(c).Height(52).Padding(0, 14, 0, 16).Gap(10).BorderWidth(0, 0, 1, 0).BorderColor(edge).Children(func() {
			icon(c, "search").Size(17, 17).TextColor(muted)
			ui.TextInputBase(c.Key("palette-query"), &p.Query).Label(T("Command palette")).Placeholder(T("Type a command, session or project")).Grow(1).FontSize(textTitle).AutoFocus().
				OnChange(p.filter).OnSubmit(func() { a.runPalette(p.Selected) }).
				OnShortcut(0, ui.KeyDown, move(1)).OnShortcut(0, ui.KeyUp, move(-1))
			kbd(c, "esc")
		})
		p.filter()
		defer paletteFoot(c)
		if len(p.shown) == 0 {
			ui.Text(c, T("No matches")).FontSize(textBody).TextColor(muted).Padding(18, 18)
			return
		}
		rows := min(len(p.shown), 10)
		ui.List(c.Key("palette-items"), &a.paletteList, len(p.shown), func(i int) {
			item := p.shown[i]
			e := ui.ButtonBase(c.Key(i)).Label(item.Title).Height(40).Padding(0, 10).Gap(12).Radius(radiusControl)
			if i != p.Selected && e.Hovered() {
				e.Background(fillHover)
			}
			e.Children(func() {
				if i == p.Selected {
					// The highlight slides from row to row as the selection moves.
					// with a bar of the primary at its start.
					ui.Box(c.Key("sel")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(radiusControl).Background(fillSelected).ZIndex(-1).IgnoreInput(true).
						Transition(ui.ElementTransition{Animation: &ui.Snappy, Match: paletteMark{}}).Children(func() {
						ui.Box(c).Absolute().Left(0).Top(10).Bottom(10).Width(2).Radius(1).Background(accent)
					})
				}
				if item.Agent {
					agentIcon(c, item.Icon, 26)
				} else {
					iconTile(c, item.Icon, muted)
				}
				ui.Text(c, item.Title).FontSize(textLabel).SingleLine().Grow(1)
				switch {
				case strings.HasPrefix(item.Hint, "Ctrl") || strings.HasPrefix(item.Hint, "⌘"):
					kbd(c, item.Hint)
				case item.Hint != "":
					ui.Text(c, item.Hint).FontSize(textSmall).TextColor(faint).SingleLine().MaxWidth(180)
				}
			}).OnClick(func() { a.runPalette(i) })
		}).Height(float32(rows)*40 + 12).Padding(6)
	})
}

// paletteFoot names the keys that work the palette.
func paletteFoot(c *ui.Context) {
	ui.Row(c.Key("palette-foot")).Height(40).Padding(0, 14).Gap(14).BorderWidth(1, 0, 0, 0).BorderColor(edge).Children(func() {
		hint := func(keys, label string) {
			ui.Row(c.Key(label)).Gap(6).Children(func() {
				for _, k := range strings.Fields(keys) {
					kbd(c, k)
				}
				ui.Text(c, label).FontSize(textSmall).TextColor(muted).SingleLine()
			})
		}
		hint("↑ ↓", T("navigate"))
		hint("↵", T("run"))
		ui.Spacer(c)
		hint("esc", T("close"))
	})
}

// paletteMark is the highlight of the palette's selected row.
type paletteMark struct{}
