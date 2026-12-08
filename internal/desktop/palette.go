package desktop

import (
	"carrel/internal/conversationsearch"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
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

func searchRowMotion() style.Attr {
	c := ui.Current()
	if ui.Untrack(c.Preferences).ReduceMotion {
		return style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Colors: true,

			ExitDuration: 150 * time.Millisecond, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}))

	}
	return style.Of(style.Enter(style.Opacity(0), style.Y(6)), style.Exit(style.Opacity(0)), ui.Animate(

		// The command palette finds an action, a session, a terminal or a project
		// by name and runs it, all from the keyboard.
		&ui.Transition{Position: true,
			Colors: true,

			ExitDuration: 120 * time.Millisecond,
			ExitEase:     ui.EaseInOut, Animation: ui.Animation{Duration: 180 * time.Millisecond,
				Ease: ui.EaseInOut}, Opacity: true, Pose: true}))

}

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

func (a *App) paletteView() {
	c := ui.Current()
	p := &a.palette
	if p.Open && p.search.query != strings.TrimSpace(p.Query) {
		a.updatePaletteSearch()
	}
	ui.DialogBase(bindField(&p.Open), func(backdrop, panel ui.Element) {
		panel.
			// Held near the top, so that the list shrinking as one types does
			// not move the field.
			Key(

				// The highlight slides from row to row as the selection moves.
				// with a bar of the primary at its start.

				"palette")
		backdrop.Style(style.Justify(style.Start)).Style(style.Padding(96, 0, 0, 0))
		dialogLook(backdrop, panel)

		panelMotion := style.Of(style.Enter(style.Opacity(0), style.Y(-10), style.Scale(.98)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: easeFluid}, Opacity: true, Pose: true}))
		if ui.Untrack(c.Preferences).ReduceMotion {
			panelMotion = style.Of(style.Enter(style.Opacity(0)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}))
		}

		panel.Style(style.Width(620)).Style(style.MaxWidth(style.Percent(90))).Style(style.Overflow(style.Clip)).Style(panelMotion)
		move := func(step int) func() {
			return func() {
				if n := len(a.paletteRows()); n > 0 {
					p.Selected = (p.Selected + step + n) % n
					a.paletteList.ScrollIntoView(p.Selected)
				}
			}
		}
		ui.Row().Style(style.Height(52), style.Padding(0, 14, 0, 16), style.Gap(10), themeStyle(func() style.Attr {
			return style.BorderColor(edge)
		}), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			icon("search").Style(style.Width(17), style.Height(17), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))

			ui.TextInputBase(bindField(&p.Query)).Placeholder(T("Search commands, projects and conversations")).
				OnSubmit(modelAction(func() { a.runPalette(p.Selected) })).Key("palette-query").Label(T("Command palette")).Style(style.Grow(1), themeStyle(func() style.Attr {
				return style.FontSize(textTitle)
			})).AutoFocus().
				OnChange(modelAction(a.updatePaletteSearch)).
				OnShortcut(0, ui.KeyDown, move(1)).OnShortcut(0, ui.KeyUp, move(-1))
			kbd("esc")
		})
		p.filter()
		modelShow(func() bool {
			return strings.TrimSpace(p.Query) != ""
		}, func() {
			ui.Row().Style(style.Padding(4, 12), style.Gap(4)).Children(func() { a.searchScope(&p.search, p.Query, nil) })
			a.searchStatus(&p.search)
		})
		defer paletteFoot()
		modelSection(func() any { return []any{p.Query, p.search.version} }, func() {
			items := a.paletteRows()

			if len(items) == 0 {
				ui.Text(T("No matches")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.Padding(18, 18))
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
			rowMotion := searchRowMotion()
			indexedList(
				&a.paletteList, func() int {
					return len(items)
				}, func(i int) {
					item := items[i]

					if item.Hit != nil && (i == 0 || items[i-1].Hit == nil) {
						ui.Text(T("Conversation content")).Style(themeStyle(func() style.Attr {
							return style.FontSize(textMicro)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}), style.Padding(6, 10, 3, 10))
					}
					height := float32(40)
					if item.Hit != nil {
						height = 76
					}
					e := ui.ButtonBase().Key(keys[i]).Label(item.Title).Style(style.Height(height), style.Padding(0, 10), style.Gap(12), style.Radius(radiusControl)).Style(rowMotion)

					if i != p.Selected {
						e.Style(themeStyle(func() style.Attr {
							return style.Hover(style.Background(fillHover))
						}))
					}
					e.Children(func() {
						modelShow(func() bool {
							return i == p.Selected
						}, func() {

							ui.Box().Key("sel").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(radiusControl), themeStyle(func() style.Attr {
								return style.Background(fillSelected)
							}), style.ZIndex(-1), ui.Animate(&ui.Transition{Animation: ui.Snappy, Position: true, Size: true, Colors: true, Shadow: true, Match: paletteMark{}})).IgnoreInput(true).
								Children(func() {
									ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(10), style.Bottom(10), style.Width(2), style.Radius(1), themeStyle(func() style.Attr {
										return style.Background(accent)
									}))
								})
						})
						if item.Agent {
							agentIcon(item.Icon, 26)
						} else {
							iconTile(item.Icon, muted)
						}

						if item.Hit != nil {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
								ui.Row().Style(style.Gap(10)).Children(func() {
									ui.Text(item.Title).Style(themeStyle(func() style.Attr {
										return style.FontSize(textSmall)
									}), style.SingleLine(true), style.Grow(1))
									ui.Text(item.Hint).Style(themeStyle(func() style.Attr {
										return style.FontSize(textMicro)
									}), themeStyle(func() style.Attr {
										return style.TextColor(faint)
									}), style.SingleLine(true), style.MaxWidth(180))
								})
								highlightedText(item.Hit.Snippet, p.search.query).Style(themeStyle(func() style.Attr {
									return style.FontSize(textBody)
								}), style.MaxHeight(38), style.Overflow(style.Clip))
							})
							return
						}
						ui.Text(item.Title).Style(themeStyle(func() style.Attr {
							return style.FontSize(textLabel)
						}), style.SingleLine(true), style.Grow(1))

						switch {
						case strings.HasPrefix(item.Hint, "Ctrl") || strings.HasPrefix(item.Hint, "⌘"):
							kbd(item.Hint)
						case item.Hint != "":
							ui.Text(item.Hint).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}), style.SingleLine(true), style.MaxWidth(180))
						}
					}).OnClick(modelAction(func() { a.runPalette(i) }))
				}).Key("palette-items").
				Style(style.Height(min(440, listHeight)), style.Padding(6))
			modelShow(func() bool {
				return p.search.offset > 0 || p.search.result.More
			}, func() {
				ui.Row().Style(style.Padding(4, 12), style.Gap(8)).Children(func() {
					button("palette-search-prev", T("Previous")).Style(style.Height(26)).Disabled(modelValue(func() bool {
						return p.search.offset == 0 || p.search.busy
					})).OnClick(modelAction(func() {
						p.Selected = 0
						a.globalSearch(&p.search, p.Query, max(0, p.search.offset-globalSearchPage), nil)
					}))
					button("palette-search-next", T("Next")).Style(style.Height(26)).Disabled(modelValue(func() bool {
						return !p.search.result.More || p.search.busy
					})).OnClick(modelAction(func() {
						p.Selected = 0
						a.globalSearch(&p.search, p.Query, p.search.offset+len(p.search.result.Hits), nil)
					}))
				})
			})
		})
	})

}

// paletteFoot names the keys that work the palette.
func paletteFoot() {
	ui.Row().Key("palette-foot").Style(style.Height(40), style.Padding(0, 14), style.Gap(14), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	}), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		hint := func(keys, label string) {
			ui.Row().Key(label).Style(style.Gap(6)).Children(func() {
				for _, k := range strings.Fields(keys) {
					kbd(k)
				}
				ui.Text(label).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.SingleLine(true))
			})
		}
		hint("↑ ↓", T("navigate"))
		hint("↵", T("run"))
		ui.Spacer()
		hint("esc", T("close"))
	})
}

// paletteMark is the highlight of the palette's selected row.
type paletteMark struct{}
