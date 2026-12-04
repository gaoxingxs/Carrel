package desktop

import (
	"carrel/internal/conversationsearch"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

func paletteItemKeys(items []paletteItem) []string {
	keys := make([]string, len(items))
	seen := make(map[string]int, len(items))
	for i, it := range items {
		base := it.Icon + "\x1f" + it.Label + "\x1f" + it.Title + "\x1f" + it.Hint
		if it.Hit != nil {
			base = "hit\x1f" + it.Title + "\x1f" + it.Hint + "\x1f" + it.Hit.Snippet
		}
		n := seen[base]
		seen[base] = n + 1
		if n == 0 {
			keys[i] = base
		} else {
			keys[i] = fmt.Sprintf("%s#%d", base, n)
		}
	}
	return keys
}

func searchRowMotion(c *ui.Context) ui.ElementTransition {
	if c.Preferences().ReduceMotion {
		return ui.ElementTransition{
			Colors:       true,
			Duration:     150 * time.Millisecond,
			ExitDuration: 150 * time.Millisecond,
			Enter:        &ui.Motion{},
			Exit:         &ui.Motion{},
		}
	}
	return ui.ElementTransition{
		Position:     true,
		Colors:       true,
		Duration:     180 * time.Millisecond,
		Ease:         ui.EaseInOut,
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Enter:        &ui.Motion{Y: 6},
		Exit:         &ui.Motion{},
	}
}

// The command palette finds an action, a session, a terminal or a project
// by name and runs it, all from the keyboard.

type paletteItem struct {
	Label       string
	Title, Hint string
	Icon        string // an icon name, or an agent's name for its icon
	Agent       bool
	Depth       int // descendant depth for sidebar name matches
	Run         func()
	Hit         *conversationsearch.Hit
}

type commandPalette struct {
	rows        []paletteItem
	rowsQuery   string
	rowsVersion uint64
	search      contentSearch
	Open        bool
	Query       string
	Selected    int
	items       []paletteItem
	shown       []paletteItem
	shownFor    string
}

func (a *App) openPalette() {
	a.palette.search.stop()
	a.palette = commandPalette{Open: true, items: a.paletteItems()}
	a.palette.filter()
}

func (a *App) updatePaletteSearch() {
	a.palette.filter()
	a.globalSearch(&a.palette.search, a.palette.Query, 0, nil)
}

func (a *App) paletteRows() []paletteItem {
	p := &a.palette
	if p.rows != nil && p.rowsQuery == p.Query && p.rowsVersion == p.search.version {
		return p.rows
	}
	n := len(p.shown)
	if strings.TrimSpace(p.Query) != "" {
		n = min(n, 6)
	}
	rows := append([]paletteItem(nil), p.shown[:n]...)
	for _, hit := range p.search.result.Hits {
		h := hit
		if s := a.state.Session(h.Source); s != nil {
			hint := s.Agent
			if project := a.state.Project(s.ProjectID); project != nil {
				hint = project.Name + " · " + hint
			}
			query := p.search.query
			rows = append(rows, paletteItem{Title: s.Name, Hint: hint, Icon: s.Agent, Agent: true, Hit: &h, Run: func() { a.openSearchHit(h, query) }})
		}
	}
	rows = append(rows, p.shown[n:]...)
	p.rows, p.rowsQuery, p.rowsVersion = rows, p.Query, p.search.version
	return rows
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
	action(T("New conversation"), shortcut("L"), "new-chat", a.openNewChat)
	action(T("New group"), "", "folder-plus", func() { a.openGroupForm("") })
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
	lowerText, lowerQuery := strings.ToLower(text), strings.ToLower(query)
	if i := strings.Index(lowerText, lowerQuery); i >= 0 {
		return 1000 - utf8.RuneCountInString(lowerText[:i])
	}
	t, q := []rune(lowerText), []rune(lowerQuery)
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
	rows := a.paletteRows()
	if i < 0 || i >= len(rows) {
		return
	}
	run := rows[i].Run
	a.palette.Open = false
	a.palette.search.stop()
	run()
}

func (a *App) paletteView(c *ui.Context) {
	p := &a.palette
	if p.Open && p.search.query != strings.TrimSpace(p.Query) {
		a.updatePaletteSearch()
	}
	ui.DialogBase(c.Key("palette"), &p.Open, func(backdrop, panel ui.Element) {
		// Held near the top, so that the list shrinking as one types does
		// not move the field.
		backdrop.Justify(ui.Start).Padding(96, 0, 0, 0)
		dialogLook(c, backdrop, panel)
		panelMotion := ui.ElementTransition{Colors: true, Duration: 200 * time.Millisecond, Ease: easeFluid, Enter: &ui.Motion{Y: -10, Scale: .98}}
		if c.Preferences().ReduceMotion {
			panelMotion = ui.ElementTransition{Colors: true, Duration: 150 * time.Millisecond, Enter: &ui.Motion{}}
		}
		panel.Width(620).MaxWidthPercent(90).Clip().Transition(panelMotion)
		move := func(step int) func() {
			return func() {
				if n := len(a.paletteRows()); n > 0 {
					p.Selected = (p.Selected + step + n) % n
					a.paletteList.ScrollIntoView(p.Selected)
				}
			}
		}
		ui.Row(c).Height(52).Padding(0, 14, 0, 16).Gap(10).BorderWidth(0, 0, 1, 0).BorderColor(edge).Children(func() {
			icon(c, "search").Size(17, 17).TextColor(muted)
			ui.TextInputBase(c.Key("palette-query"), &p.Query).Label(T("Command palette")).Placeholder(T("Search commands, projects and conversations")).Grow(1).FontSize(textTitle).AutoFocus().
				OnChange(a.updatePaletteSearch).OnSubmit(func() { a.runPalette(p.Selected) }).
				OnShortcut(0, ui.KeyDown, move(1)).OnShortcut(0, ui.KeyUp, move(-1))
			kbd(c, "esc")
		})
		p.filter()
		if strings.TrimSpace(p.Query) != "" {
			ui.Row(c).Padding(4, 12).Gap(4).Children(func() { a.searchScope(c, &p.search, p.Query, nil) })
			a.searchStatus(c, &p.search)
		}
		defer paletteFoot(c)
		items := a.paletteRows()
		if len(items) == 0 {
			ui.Text(c, T("No matches")).FontSize(textBody).TextColor(muted).Padding(18, 18)
			return
		}
		rows := min(len(items), 8)
		listHeight := float32(12)
		for i, item := range items[:rows] {
			if item.Hit != nil {
				listHeight += 76
				if i == 0 || items[i-1].Hit == nil {
					listHeight += 28
				}
			} else {
				listHeight += 40
			}
		}
		keys := paletteItemKeys(items)
		a.paletteList.Key = func(i int) any { return keys[i] }
		rowMotion := searchRowMotion(c)
		ui.List(c.Key("palette-items"), &a.paletteList, len(items), func(i int) {
			item := items[i]
			if item.Hit != nil && (i == 0 || items[i-1].Hit == nil) {
				ui.Text(c, T("Conversation content")).FontSize(textMicro).TextColor(faint).Padding(6, 10, 3, 10)
			}
			height := float32(40)
			if item.Hit != nil {
				height = 76
			}
			e := ui.ButtonBase(c.Key(keys[i])).Label(item.Title).Height(height).Padding(0, 10).Gap(12).Radius(radiusControl).Transition(rowMotion)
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
				if item.Hit != nil {
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Row(c).Gap(10).Children(func() {
							ui.Text(c, item.Title).FontSize(textSmall).SingleLine().Grow(1)
							ui.Text(c, item.Hint).FontSize(textMicro).TextColor(faint).SingleLine().MaxWidth(180)
						})
						highlightedText(c, item.Hit.Snippet, p.search.query).FontSize(textBody).MaxHeight(38).Clip()
					})
					return
				}
				ui.Text(c, item.Title).FontSize(textLabel).SingleLine().Grow(1)
				switch {
				case strings.HasPrefix(item.Hint, "Ctrl") || strings.HasPrefix(item.Hint, "⌘"):
					kbd(c, item.Hint)
				case item.Hint != "":
					ui.Text(c, item.Hint).FontSize(textSmall).TextColor(faint).SingleLine().MaxWidth(180)
				}
			}).OnClick(func() { a.runPalette(i) })
		}).Height(min(440, listHeight)).Padding(6)
		if p.search.offset > 0 || p.search.result.More {
			ui.Row(c).Padding(4, 12).Gap(8).Children(func() {
				button(c, "palette-search-prev", T("Previous")).Height(26).Disabled(p.search.offset == 0 || p.search.busy).OnClick(func() {
					p.Selected = 0
					a.globalSearch(&p.search, p.Query, max(0, p.search.offset-globalSearchPage), nil)
				})
				button(c, "palette-search-next", T("Next")).Height(26).Disabled(!p.search.result.More || p.search.busy).OnClick(func() {
					p.Selected = 0
					a.globalSearch(&p.search, p.Query, p.search.offset+len(p.search.result.Hits), nil)
				})
			})
		}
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
