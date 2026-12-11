package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) view() {
	c := ui.Current()
	model := currentModel()
	a.uiModel = model
	a.uiContext.Store(c)
	model.prepare = a.prepareView
	ui.OnCleanup(func() {
		if a.uiModel == model {
			a.uiModel = nil
			a.uiContext.Store(nil)
		}
	})
	a.drainUpdates()
	a.prepareView()
	vibrant := c.Vibrancy()
	vibrancyActive = vibrant.Peek()
	ui.Watch(vibrant.Get, func(on, prev bool) {
		if on != prev {
			vibrancyActive = on
			model.appearance.Set(appearance())
		}
	})
	c.Root().Style(style.Dynamic(func() style.Attr {
		if vibrant.Get() {
			return style.Background(style.Transparent)
		}
		return style.Attr{}
	}))
	if a.win != nil {
		ui.OnCleanup(mygo.Theme.OnUpdated(func() { c.Post(model.publish) }))
	}
	a.shortcuts()
	ui.Watch(modelValue(func() [2]float32 { return [2]float32{a.state.SidebarWidth, a.state.CenterPercent} }).Get, func(v, prev [2]float32) {
		if v != prev {
			a.save()
		}
	})
	modelDynamic(i18n.Lang, func(string) {
		ui.Column().Key("app").Style(style.Width(style.Fill), style.Height(style.Fill), style.Dynamic(func() style.Attr {
			currentModel().appearance.Get()
			if vibrant.Get() {
				return style.Background(backdropVeil(backdropMode, dark))
			}
			return style.Background(bg)
		})).Children(func() {
			a.titleBar()
			ui.Box().Key("body").Style(style.Grow(1), style.MinHeight(0), style.Dynamic(func() style.Attr {
				if vibrant.Get() {
					return style.Padding(0, 4, 4, gutter)
				}
				return style.Padding(0, gutter, gutter, gutter)
			})).Children(func() {
				ui.Show(modelValue(func() bool { return a.focusMode }), func() {
					ui.Column().Key("focus").Style(style.Width(style.Fill), style.Height(style.Fill), paneEnter).Children(func() { a.workspaceContent(true) })
				}, func() {
					ui.Split(bindField(&a.state.SidebarWidth), a.sidebar, func() { a.workspaceContent(false) }).Gap(4).Reset(252).Key("workspace-split").Style(style.Width(style.Fill), style.Height(style.Fill))
				})
			})
		})
		a.dialogs()
		ui.Show(modelValue(func() bool { return a.devices.selected == "" }), a.lightboxView)
	})
	// Components can acquire a chat reader during mounting. Publish once after
	// mounting so newly visible readers start without waiting for another event.
	model.schedule()
}

func (a *App) workspaceContent(focus bool) {
	key := modelValue(func() string {
		if v := a.deviceView(); v != nil {
			return "device:" + a.devices.selected
		}
		if a.usage.Open {
			return "usage"
		}
		if a.tasks.Open {
			return "tasks"
		}
		return "workspace"
	})
	ui.DynamicOn(key.Get, func(key string) {
		switch {
		case strings.HasPrefix(key, "device:"):
			a.deviceCenterAndInspector(a.deviceView())
		case key == "usage":
			ui.Column().Key("usage-in").Style(style.Width(style.Fill), style.Height(style.Fill), paneEnter).Children(a.usageView)
		case key == "tasks":
			ui.Column().Key("tasks-in").Style(style.Width(style.Fill), style.Height(style.Fill), paneEnter).Children(a.tasksView)
		case focus:
			a.center()
		default:
			a.centerAndInspector()
		}
	})
}

// panelSlide is how the inspector comes and goes.
var panelSlide = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}

// centerAndInspector: the center, and the inspector beside it when shown.
// The inspector slides in and out over the center, which keeps one width
// while it does: a terminal resized every frame would have its program
// draw itself again each time. The split comes back once it is open.
func (a *App) centerAndInspector() {
	m := currentModel()
	shown := modelValue(func() bool { return a.showRight })
	progress := ui.AnimateTo(func() float32 { return openness(shown.Get()) }, panelSlide)
	initial := float32(100)
	if a.showRight {
		initial = a.state.CenterPercent
	}
	splitSize := ui.NewSignal(initial)
	host := ui.Box().Key("center-host").Style(style.Width(style.Fill), style.Height(style.Fill))
	hostSize := host.Size()
	host.Children(func() {
		split := ui.SplitPercent(splitSize, a.center, func() {}).Reset(70)
		split.Key("inspector-split").Style(style.Width(style.Fill), style.Height(style.Fill))
		ui.Watch(func() bool { return shown.Get() && progress.Settled() }, func(ready, _ bool) {
			if ready {
				split.Gap(paneGap)
				splitSize.Set(a.state.CenterPercent)
			} else {
				split.Gap(0)
				splitSize.Set(100)
			}
		})
		ui.Watch(splitSize.Get, func(v, _ float32) {
			if a.showRight && progress.Settled() && v < 100 && a.state.CenterPercent != v {
				a.state.CenterPercent = v
				m.schedule()
			}
		})
		width := modelValue(func() float32 { return (100 - a.state.CenterPercent) / 100 })
		ui.Show(func() bool { return progress.Get() > .001 }, func() {
			w := func() float32 { return hostSize.Get().Width * width.Get() }
			ui.Box().Key("inspector-slide").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(0), style.Width(func() float32 { return w() * min(1, max(0, progress.Get())) }), style.Overflow(style.ClipX)).IgnoreInput(func() bool { return !shown.Get() }).Children(func() {
				ui.Box().Key("inspector-pane").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Right(0), style.Width(w)).Children(a.inspector)
			})
		})
	})
}

// titleBarHeight is the title bar's, which the window's own buttons fill:
// as high as the bar, their glyphs line up with its buttons.
const titleBarHeight = 42

// gutter is the ground around the cards; paneGap is the open space between
// split panes where the unseen resize handle sits.
const gutter, paneGap = 8, 7

// vibrancyActive mirrors ui.Current().Vibrancy() via a single root watch in
// a.view() so rebuilt child cards/tabs do not accumulate signal subscriptions.
var vibrancyActive bool

// card is a panel lying on the ground: rounded, edged with a translucent
// hairline, its content kept clear of the corners.
func card(e ui.Element, ground *style.Color) ui.Element {
	e.Style(themeStyle(func() style.Attr {
		c := *ground
		if vibrancyActive && (ground == &bgCenter || ground == &bgSide) {
			if dark {
				c = c.Alpha(.78)
			} else {
				c = c.Alpha(.72)
			}
		}
		return style.Background(c)
	})).Style(style.Radius(cardRadius)).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	})).Style(style.Padding(cardInset, 0))
	e.Style(themeStyle(func() style.Attr {
		if !dark {
			return style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 10, Spread: -2, Color: style.RGBA(15, 23, 42, .065)})
		}
		return style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: -4, Color: style.RGBA(0, 0, 0, .34)})
	}))
	return e
}

// flat is a pane lying on the ground itself, as Lody's sidebar: no face,
// no edge, its content as far in as a card's.
func flat(e ui.Element) ui.Element {
	return e.Style(style.Background(style.Transparent)).Style(style.Padding(cardInset, 0))
}

// The corners of the cards, and how far their content keeps from the edge
// to stay inside them.
const cardRadius, cardInset = radiusSurface, 3

// titleBar: the project's tabs on the left, the window's toggles on the
// right; the room between drags the window.

func (a *App) titleBar() {
	modelDynamic(func() string { return a.devices.selected }, func(string) {
		c := ui.Current()
		if v := a.deviceView(); v != nil {
			a.deviceTitle(v)
			return
		}
		bar := c.TitleBar()
		// The mark lines up with the sidebar's content under it: the search
		// field's edge, a card's hairline, inset and padding in from the ground.
		left := func() float32 { return bar.Get().Left + gutter + 1 + cardInset + 6 }
		ui.Row().Key("titlebar").Style(style.Height(func() float32 { return max(bar.Get().Height, titleBarHeight) }), style.NoShrink(true), style.Dynamic(func() style.Attr { return style.Padding(0, bar.Get().Right+8, 0, left()) }), style.Gap(2), style.Align(style.Center)).DragWindow().Children(func() {
			ui.Image(func() ui.ImageSource {
				currentModel().appearance.Get()
				return carrelMarkImage()
			}).Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Margin(0, 10, 0, 0))
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Shrink(1), style.MinWidth(0), style.Height(titleBarHeight)).Key("tabs").Children(func() {
				ui.Row().Style(style.Height(titleBarHeight), style.Gap(2)).Children(func() { a.tabs() })
			})
			modelShow(func() bool {
				return a.sessionProject(a.state.ActiveProject) != nil
			}, func() {
				iconButton("new", "plus", T("New terminal")+" · "+shortcut("T")).OnClick(modelAction(a.createTerminal))
				iconButton("agent", "spark", T("Start agent…")).OnClick(modelAction(a.newSessionForm))
			})
			ui.Box().Style(style.Grow(1), style.MinWidth(24))
			modelDynamic(a.attentionCount, func(n int) {
				if n > 0 {
					label := Tf("%d need you", n)
					e := ui.ButtonBase().Key("attention").Label(label).Tooltip(T("Next")+" · "+shortcut("J")).Style(style.Height(24), style.Padding(0, 10, 0, 2), style.Gap(3), style.Radius(12), style.Margin(0, 6, 0, 0), themeStyle(func() style.Attr {
						return style.Background(fillHover)
					}), style.BorderWidth(1), themeStyle(func() style.Attr {
						return style.BorderColor(edge)
					}), themeStyle(func() style.Attr {
						return style.TextColor(fg)
					}))

					e.Style(themeStyle(func() style.Attr {
						return style.Hover(style.Background(fillSelected), style.BorderWidth(1), style.BorderColor(fg.Alpha(.14)))
					}), themeStyle(func() style.Attr {
						return style.Pressed(style.Background(fillPressed))
					}))

					e.Style(fade).Children(func() {
						activityMark(markPulsing, lamp, 8)
						ui.Text(label).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.FontWeight(500)).ContentTransition(ui.ContentTransition{Numeric: true})
					}).OnClick(modelAction(a.nextAttention))
				}
			})
			a.dailyButton()
			modelSection(func() any { return []any{a.chosenOpeners(), a.state.ActiveProject} }, func() {
				if list := a.chosenOpeners(); len(list) > 0 && a.state.Project(a.state.ActiveProject) != nil {
					a.openButton(list)
				}
			})
			iconButton("search", "search", T("Command palette")+" · "+map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac]).OnClick(modelAction(a.openPalette))
			ui.Box().Style(style.Width(1), style.Height(14), themeStyle(func() style.Attr {
				return style.Background(edge)
			}), style.Margin(0, 4), style.NoShrink(true))
			modelShow(func() bool {
				return a.live[a.state.ActiveSession] != nil
			}, func() {
				iconButton("split", "split", T("Split")+" · "+shortcut("\\")).OnClick(modelAction(a.toggleSplit))
			})
			iconButton("focus", "focus", T("Focus mode")+" · "+shortcut("B")).OnClick(modelAction(func() { a.focusMode = !a.focusMode }))
			iconButton("right", "panel", T("Show or hide the file panel")).OnClick(modelAction(func() { a.showRight = !a.showRight }))
		})
	})
}

// branch is the current branch's name, without its upstream.
func (a *App) branch() string {
	if a.gitError != "" {
		return ""
	}
	b, _, _ := strings.Cut(a.git.Branch, "...")
	return b
}

type sidebarItem struct {
	row        sidebarRow
	key        string
	spaced     bool
	state      any
	chatHeader bool
	chatItem   *workspace.Session
	chatMore   int // >0 = remaining count ("Show more · N"), <0 = "Show less"
}

func (a *App) sidebarItems() []sidebarItem {
	rows := a.sidebarRows()
	items := make([]sidebarItem, len(rows), len(rows)+8)
	parent := ""
	for i, r := range rows {
		r = cloneSidebarRow(r)
		id := ""
		switch {
		case r.Group != nil:
			id = "g-" + r.Group.ID
			parent = id
		case r.Ungrouped:
			id = "g-ungrouped"
			parent = id
		case r.Project != nil:
			id = "p-" + r.Project.ID
			parent = id
		case r.Checkout != nil:
			id = "w-" + r.Checkout.MoreKey
			parent = id
		case r.Session != nil:
			id = "s-" + r.Session.ID
		case r.Of != nil:
			id = "more-" + r.Of.ID
			if r.Scope != nil {
				id = "more-" + r.Scope.MoreKey
			}
		default:
			id = "empty-" + parent
		}
		items[i] = sidebarItem{row: r, key: id, spaced: i > 0, state: a.sidebarRowState(r)}
	}
	// Chats share the project's scroll surface and fold row-by-row via foldingList.
	items = append(items, sidebarItem{key: "general-chats-heading", chatHeader: true})
	if chats := a.generalSessions(); len(chats) > 0 && !a.generalCollapsed {
		limit := len(chats)
		if !a.showAll[workspace.GeneralProjectID] && limit > sessionsShown {
			limit = sessionsShown
		}
		for i := 0; i < limit; i++ {
			s := chats[i]
			items = append(items, sidebarItem{key: "gc-" + s.ID, chatItem: &s})
		}
		if len(chats) > sessionsShown {
			more := len(chats) - limit
			if a.showAll[workspace.GeneralProjectID] {
				more = -1
			}
			items = append(items, sidebarItem{key: "general-chats-more", chatMore: more})
		}
	}
	return items
}

func cloneSidebarRow(r sidebarRow) sidebarRow {
	if r.Group != nil {
		value := *r.Group
		r.Group = &value
	}
	if r.Project != nil {
		value := *r.Project
		r.Project = &value
	}
	if r.Session != nil {
		value := *r.Session
		r.Session = &value
	}
	if r.Of != nil {
		value := *r.Of
		r.Of = &value
	}
	if r.Checkout != nil {
		value := *r.Checkout
		value.Sessions = slices.Clone(value.Sessions)
		r.Checkout = &value
	}
	if r.Scope != nil {
		value := *r.Scope
		value.Sessions = slices.Clone(value.Sessions)
		r.Scope = &value
	}
	return r
}
func (a *App) sidebarRowState(r sidebarRow) any {
	if p := r.Project; p != nil {
		return []any{p.ID == a.state.ActiveProject, a.open[p.ID], a.activity[p.ID], a.mainBranches[p.ID]}
	}
	if s := r.Session; s != nil {
		_, l := a.sessionTerminal(s.ID)
		var status agentStatus
		running := false
		if l != nil {
			status = l.Status
			running = l.Running
		}
		return []any{a.sessionSelected(s.ID), a.sessionCollapsed[s.ID], a.sessionBranches[s.ID], running, status}
	}
	if w := r.Checkout; w != nil {
		return []any{a.state.ActiveProject == w.Key.project, a.selectedWorktree() == w.Key.cwd, a.checkoutCollapsed[w.Key], a.checkoutActivity[w.Key]}
	}
	return nil
}

func (a *App) sidebar() {
	// Nothing under the foot: the window's gutter is its margin.
	flat(ui.Column().Key("sidebar").Style(style.Width(style.Fill), style.Height(style.Fill))).Style(style.Padding(cardInset, 0, 0, 0)).Children(func() {
		ui.Column().Key("sidebar-nav").Style(style.NoShrink(true), style.Padding(6, 6, 4, 6), style.Gap(2)).Children(func() {
			a.devicePicker()
			modelShow(func() bool { return a.deviceView() == nil }, func() {
				a.newChatButton()
				a.searchEntry()
				a.tasksButton()
			}, func() {
				modelDynamic(func() *deviceView { return a.deviceView() }, func(v *deviceView) {
					if v == nil {
						return
					}
					a.deviceNewChatButton(v)
					a.deviceSearchEntry(v)
				})
			})
		})
		modelDynamic(func() string { return a.devices.selected }, func(string) {
			if v := a.deviceView(); v != nil {
				a.deviceSidebar(v)
				return
			}
			modelShow(func() bool { return strings.TrimSpace(a.search) != "" }, func() { a.sidebarSearchResults() }, func() {
				a.runningAgentsSection()
				a.projectsHeading()

				foldingList("projects:"+a.search, &a.sideList, a.sidebarItems, func(it sidebarItem) any { return it.key }, func(it sidebarItem) float32 {
					switch {
					case it.chatHeader:
						return heightRow + 10
					case it.chatItem != nil:
						return heightRow
					case it.chatMore != 0:
						return heightSmall
					case it.row.Group != nil, it.row.Ungrouped:
						if it.spaced {
							return groupHeaderHeight + 6
						}
						return groupHeaderHeight
					case it.row.Project != nil:
						if it.spaced {
							return projectHeight + projectSpacing
						}
						return projectHeight
					case it.row.Checkout != nil:
						return heightRow
					case it.row.Session != nil:
						return heightRow
					case it.row.Of != nil:
						return heightSmall
					default:
						return heightRow
					}
				}, func(it sidebarItem) {
					ui.Box().Style(style.Width(style.Fill), style.Padding(0, barRoom, 0, 0)).Children(func() {
						r := it.row
						if it.chatHeader {
							a.generalChatsHeading()
						} else if it.chatItem != nil {
							a.generalChatItemRow(*it.chatItem)
						} else if it.chatMore != 0 {
							a.generalChatsMoreRow(it.chatMore)
						} else if r.Group != nil {
							a.groupHeader(*r.Group, r.Count, it.spaced)
						} else if r.Ungrouped {
							a.ungroupedHeader(r.Count, it.spaced)
						} else if r.Project != nil {
							a.projectHeader(*r.Project, r.Count, it.spaced, a.frontSession())
						} else if r.Checkout != nil {
							a.checkoutHeader(r.Checkout, r.Count)
						} else if r.Session != nil {
							a.sessionRow(*r.Session, r.Nth, r.Depth)
						} else if r.Of != nil {
							a.moreRow(r)
						} else {
							ui.Text(T("No sessions")).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}), style.Padding(6, 0, 6, float32(sessionIndent+8+r.Depth*sessionIndent)))
						}
					})
				}).Style(style.Grow(1), style.Padding(0, 0, 6, 4), style.Gap(1)).Children(func() {
					modelShow(
						func() bool {
							return a.search != "" && len(a.sidebarRows()) == 0
						}, func() {
							ui.Text(T("No matching projects or sessions")).Style(themeStyle(func() style.Attr {
								return style.FontSize(textBody)
							}), themeStyle(func() style.Attr {
								return style.TextColor(muted)
							}), style.Padding(14, 8))
						})
				})
			})
			a.sidebarFoot()
		})
	})
}

// navButton is one of the sidebar's places: a mark and its name, lit while
// it is open.
func navButton(key, label string, active bool) ui.Element {
	b := ui.ButtonBase().Key(key).Label(label).Style(style.Height(heightRow), style.NoShrink(true), style.Justify(style.Start), style.Padding(0, 9), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.TextColor(muted)
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(border.Alpha(0))
	}))
	if active {
		b.Style(themeStyle(func() style.Attr {
			return style.Background(fillActive)
		})).Style(themeStyle(func() style.Attr {
			return style.TextColor(accentInk)
		}))
	} else {
		b.Style(themeStyle(func() style.
			Attr {
			return style.Hover(

				style.Background(fillHover), style.TextColor(fg))
		}))
	}

	return b.Style(fade)
}

// searchEntry is a button until it is chosen, then the field that filters
// projects and sessions, in the same place.
func (a *App) searchEntry() {
	modelSection(func() any { return !a.searchOpen && a.search == "" }, func() {
		label := T("Search projects and conversations")
		if !a.searchOpen && a.search == "" {
			navButton("filter-button", label, false).Children(func() {
				icon("search").Style(style.Width(15), style.Height(15))
				ui.Text(T("Search")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textLabel)
				}))
			}).OnClick(modelAction(func() { a.searchOpen, a.searchFocus = true, true }))
			return
		}
		field := ui.Row().Key("filter").Style(style.Height(heightRow), style.NoShrink(true), style.Padding(0, 4, 0, 9), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(controlFace)
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(controlBorder)
		}))
		field.Style(themeStyle(func() style.Attr { return style.FocusWithin(style.BorderColor(accent)) }))
		model := currentModel()
		ui.Watch(field.FocusWithin, func(focused, _ bool) {
			if focused {
				a.searchFocused = true
			} else if a.searchFocused && a.search == "" {
				a.searchOpen, a.searchFocused = false, false
				model.schedule()
			}
		})

		field.Style(fade).Children(func() {
			icon("search").Style(style.Width(15), style.Height(15), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))

			input := ui.TextInputBase(bindField(&a.search)).Placeholder(T("Search")).OnTextKey(modelTextKey(a.sidebarSearchKey)).Key("session-filter").Label(label).Style(style.Grow(1), themeStyle(func() style.Attr {
				return style.FontSize(textLabel)
			}))
			if a.searchFocus {
				input.Focus()
				a.searchFocus = false
			}
			modelShow(func() bool {
				return a.search != ""
			}, func() {
				iconButton("clear-filter", "close", T("Clear")).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { a.search = "" }))
			})
		})
	})
}

// sidebarFoot keeps what is visited now and then under a rule at the foot
// of the sidebar, its buttons as far under the rule as the window's edge is
// under them: the gutter.
func (a *App) sidebarFoot() {
	paneBar("sidebar-foot").Style(style.Height(1+gutter+heightRow), style.Padding(gutter, 6, 0, 6)).Children(func() {
		iconButton("settings", "settings", T("Settings")+" · "+cmdShortcut(",")).OnClick(modelAction(a.openSettings))
		a.keysButton()
		a.usageButton()
	})
}

// projectsHeading names the list of projects, with what acts on all of
// them: unfolding or folding every one, and adding another.
func (a *App) projectsHeading() {
	modelSection(func() any { return []any{len(a.state.Projects), a.anyOpen()} }, func() {
		row := ui.Row().Key("projects-heading").Style(style.Height(heightRow), style.NoShrink(true), style.Padding(0, 6, 0, 14), style.Gap(2))
		row.Children(func() {
			ui.Text(T("Projects")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.FontWeight(600), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), style.SingleLine(true))
			if n := len(a.state.Projects); n > 0 {
				ui.Box().Style(style.Height(16), style.Padding(0, 5), style.Radius(8), themeStyle(func() style.Attr {
					return style.Background(fg.Alpha(.06))
				}), style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, 0, 4)).Children(func() {
					ui.Textf("%d", n).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					})).ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
			ui.Box().Style(style.Grow(1))
			// Quiet until the pointer is over the heading.
			tone := &faint
			row.Group()
			if len(a.state.Projects) > 0 {
				name, label := "unfold", T("Expand all")
				if a.anyOpen() {
					name, label = "fold", T("Collapse all")
				}
				toneButton("fold-all", label, tone, func() {
					icon(name).Style(style.Width(14), style.Height(14)).ContentTransition(ui.ContentTransition{})
				}).Style(style.Width(24), style.Height(24), themeStyle(func() style.Attr {
					return style.GroupHover(style.TextColor(muted))
				})).OnClick(modelAction(func() { a.foldAll(name == "fold") }))
			}
			toneButton("add-group", T("New group"), tone, func() { icon("folder-plus").Style(style.Width(14), style.Height(14)) }).Style(style.Width(24), style.Height(24), themeStyle(func() style.Attr {
				return style.GroupHover(style.TextColor(muted))
			})).OnClick(modelAction(func() { a.openGroupForm("") }))
			toneButton("add-project", T("Add project"), tone, func() { icon("plus").Style(style.Width(14), style.Height(14)) }).Style(style.Width(24), style.Height(24), themeStyle(func() style.Attr {
				return style.GroupHover(style.TextColor(muted))
			})).OnClick(modelAction(func() { a.editProject("") }))
		})
	})
}

// anyOpen: some project lists its sessions, or some group is expanded.
func (a *App) anyOpen() bool {
	for _, p := range a.state.Projects {
		if a.open[p.ID] {
			return true
		}
	}
	return false
}

// foldAll folds every project, or unfolds them all (expanding groups too).
func (a *App) foldAll(fold bool) {
	groupChanged := false
	if !fold {
		for i := range a.state.ProjectGroups {
			if a.state.ProjectGroups[i].Collapsed {
				a.state.ProjectGroups[i].Collapsed = false
				groupChanged = true
			}
		}
	}
	for _, p := range a.state.Projects {
		if fold {
			delete(a.open, p.ID)
		} else if !a.open[p.ID] {
			a.unfold(p.ID)
		}
	}
	if groupChanged {
		a.save()
	}
}

// unfold lists a project's sessions, which come in one after another.
func (a *App) unfold(id string) {
	a.open[id] = true
	a.unfolded[id] = time.Now()
}

func (a *App) toggleOpen(id string) {
	if a.open[id] {
		delete(a.open, id)
	} else {
		a.unfold(id)
	}
}

// sessionIndent is how far a project's sessions sit in from it: their
// marks under its name, its guide line under its chevron.
const sessionIndent = 18

type sidebarRow struct {
	Group     *workspace.ProjectGroup
	Ungrouped bool
	Checkout  *checkoutGroup
	Scope     *checkoutGroup
	Depth     int
	Project   *workspace.Project
	Session   *workspace.Session
	Count     int
	// Nth is a session's place under its project, from 0.
	Nth int
	// More counts a project's sessions folded away, or Less folds them
	// again; Of is that project.
	More int
	Less bool
	Of   *workspace.Project
}

// sessionsShown is how many sessions a project lists before "show more".
const sessionsShown = 5

// keepShown: a session never folded away, as the one in front or one whose
// agent runs.
func (a *App) keepShown(s *workspace.Session) bool {
	if a.sessionSelected(s.ID) {
		return true
	}
	return a.running[s.ID]
}

// sidebarRows lists projects and their sessions, most recent first. It runs
// every frame, so it reuses its buffers and points into the state.
func (a *App) sidebarRows() []sidebarRow {
	a.countActivity()
	if a.sessionBranches == nil {
		a.sessionBranches = map[string]bool{}
	}
	clear(a.sessionBranches)
	a.ensureCheckoutGroups()
	query := strings.ToLower(a.search)
	sessions := a.state.Sessions
	newest := func(x, y int) int { return sessions[y].Updated.Compare(sessions[x].Updated) }
	order := a.sessionOrder
	// Last frame's order mostly holds: checking it is linear, sorting not.
	if len(order) != len(sessions) || !slices.IsSortedFunc(order, newest) {
		order = order[:0]
		for i := range sessions {
			order = append(order, i)
		}
		slices.SortStableFunc(order, newest)
		a.sessionOrder = order
	}
	// One pass puts each session under its project, newest first, in
	// buffers kept from frame to frame.
	projects := a.state.Projects
	if a.slots == nil {
		a.slots = map[string]int{}
	}
	clear(a.slots)
	for i := range projects {
		a.slots[projects[i].ID] = i
	}
	buckets := a.buckets[:min(len(a.buckets), len(projects))]
	for len(buckets) < len(projects) {
		buckets = append(buckets, nil)
	}
	for i := range buckets {
		buckets[i] = buckets[i][:0]
	}
	for _, j := range order {
		// Plain terminal snapshots remain durable in state for remote access,
		// but should not clutter the desktop sidebar conversation list
		// (whether running or stopped).
		if s := &sessions[j]; s.Origin == "terminal" && s.Agent == "Shell" {
			continue
		}
		if k, ok := a.slots[sessions[j].ProjectID]; ok {
			buckets[k] = append(buckets[k], j)
		}
	}
	a.buckets = buckets
	rows := a.rows[:0]
	appendProject := func(i int) bool {
		p := &projects[i]
		all := query == "" || strings.Contains(strings.ToLower(p.Name), query)
		// A search lists every match, folded or not.
		open := a.open[p.ID] || query != ""
		header := len(rows)
		rows = append(rows, sidebarRow{Project: p})
		if len(a.checkoutGroups[p.ID]) > 0 {
			var count int
			rows, count = a.checkoutRows(rows, p, buckets[i], query, all, open)
			if count == 0 && !all && len(rows) == header+1 {
				rows = rows[:header]
				return false
			}
			rows[header].Count = count
			return true
		}
		count, hidden := 0, 0
		fold := query == "" && !a.showAll[p.ID]
		rows, count, hidden = a.sessionTreeRows(rows, buckets[i], query, all, open, fold, 0)
		if count == 0 && !all {
			rows = rows[:header]
			return false
		}
		rows[header].Count = count
		switch {
		case !open:
		case count == 0:
			rows = append(rows, sidebarRow{})
		case hidden > 0:
			rows = append(rows, sidebarRow{More: hidden, Of: p})
		case query == "" && a.showAll[p.ID] && count > sessionsShown:
			rows = append(rows, sidebarRow{Less: true, Of: p})
		}
		return true
	}
	if len(a.state.ProjectGroups) == 0 {
		for i := range projects {
			appendProject(i)
		}
	} else {
		validGroups := make(map[string]bool, len(a.state.ProjectGroups))
		for gi := range a.state.ProjectGroups {
			g := &a.state.ProjectGroups[gi]
			validGroups[g.ID] = true
			var members []int
			for i := range projects {
				if projects[i].GroupID == g.ID {
					members = append(members, i)
				}
			}
			if query != "" && len(members) == 0 {
				continue
			}
			gHeader := len(rows)
			rows = append(rows, sidebarRow{Group: g, Count: len(members)})
			if g.Collapsed && query == "" {
				continue
			}
			shown := 0
			for _, idx := range members {
				if appendProject(idx) {
					shown++
				}
			}
			if query != "" && shown == 0 {
				rows = rows[:gHeader]
			}
		}
		var ungrouped []int
		for i := range projects {
			if projects[i].GroupID == "" || !validGroups[projects[i].GroupID] {
				ungrouped = append(ungrouped, i)
			}
		}
		if len(ungrouped) > 0 {
			uHeader := len(rows)
			rows = append(rows, sidebarRow{Ungrouped: true, Count: len(ungrouped)})
			shown := 0
			for _, idx := range ungrouped {
				if appendProject(idx) {
					shown++
				}
			}
			if query != "" && shown == 0 {
				rows = rows[:uHeader]
			}
		}
	}
	a.rows = rows
	return rows
}

// moreRow unfolds a project's older sessions, or folds them again.
func (a *App) moreRow(r sidebarRow) {
	id := r.Of.ID
	if r.Scope != nil {
		id = r.Scope.MoreKey
	}
	label := Tf("Show more · %d", r.More)
	if r.Less {
		label = T("Show less")
	}
	indent := float32(r.Depth * sessionIndent)
	ui.Row().Key("more-row-" + id).Style(style.Padding(0, 0, 0, sessionIndent+indent)).Children(func() {
		ui.Box().Key("guide").Style(style.Position(style.Absolute), style.Left(guideX+indent), style.Top(-1), style.Bottom(13), style.Width(1), themeStyle(func() style.Attr {
			return style.Background(fg.Alpha(.08))
		})).IgnoreInput(true)
		e := ui.ButtonBase().Key("more-"+id).Label(label).Style(style.Height(heightSmall), style.Padding(0, 8), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}))
		e.Style(themeStyle(func() style.
			Attr {
			return style.Hover(

				style.Background(fillHover), style.TextColor(muted))
		}))

		e.Style(fade).Children(func() {
			ui.Text(label).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			})).ContentTransition(ui.ContentTransition{Numeric: true})
		}).OnClick(modelAction(func() { a.showAll[id] = !r.Less }))
	})
}

// projectDrag is a project dragged by its header to another place in the
// list.
type projectDrag string

// frontSession is the session the sidebar marks as in front, or nil.
func (a *App) frontSession() *workspace.Session {
	id := a.state.ActiveSession
	if l := a.live[id]; l != nil && l.SessionID != "" {
		id = l.SessionID
	}
	return a.state.Session(id)
}

// A project's header, and the room above it from the one before.
const projectHeight, projectSpacing = heightRow, 2

func (a *App) projectHeader(p workspace.Project, count int, spaced bool, front *workspace.Session) {
	top := float32(0)
	if spaced {
		top = projectSpacing
	}
	// The row is lit as a whole: the button that adds a terminal lies in it.
	row := ui.Row().Key(p.ID).Style(style.Height(projectHeight), style.Margin(top, 0, 0, 0), style.Padding(0, 2, 0, 0), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))

	row.Group()
	hovered, dragging, mark := hoverSignal(row), ui.NewSignal(false), ui.NewSignal(0)
	row.OnDrop(func(from projectDrag, _ ui.Point) { a.post(func() { a.moveProject(string(from), p.ID) }) })
	row.OnDragOver(func(from projectDrag, over bool) {
		value := 0
		if over && string(from) != p.ID {
			value = 1
			if a.projectIndex(string(from)) < a.projectIndex(p.ID) {
				value = 2
			}
		}
		mark.Set(value)
	})
	row.Style(style.Opacity(func() float32 {
		if dragging.Get() {
			return .4
		}
		return 1
	}))
	active := p.ID == a.state.ActiveProject
	// One selection in the sidebar: the project only when the session in
	// front is not listed under it.
	listed := len(a.checkoutGroups[p.ID]) > 0 || front != nil && front.ProjectID == p.ID
	if active && (!a.open[p.ID] || !listed) {

		row.Style(themeStyle(func() style.Attr {
			return style.Background(fillSelected)
		}))
	}

	row.Style(themeStyle(func() style.Attr {
		return style.Hover(

			style.Background(fillHover))
	}))

	row.Style(fade).Children(func() {
		e := ui.ButtonBase().Key("project").Label(modelValue(func() string {
			return Tf("Project %s", p.Name)
		})).Style(style.Height(projectHeight), style.Grow(1), style.MinWidth(0), style.Padding(0, 6), style.Gap(6), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		e.Drag(projectDrag(p.ID))

		e.Style(themeStyle(func() style.Attr {
			return style.GroupHover(style.TextColor(fg))
		}))
		if active {

			e.Style(themeStyle(func() style.Attr {
				return style.TextColor(fg)
			}))
		}

		e.OnDragging(dragging.Set)
		e.Style(fade).Children(func() {
			// The chevron only folds: the rest of the header selects.
			fold := Tf("Collapse %s", p.Name)

			if !a.open[p.ID] {
				fold = Tf("Expand %s", p.Name)
			}
			chevron := ui.ButtonBase().Key("fold").Label(fold).Style(style.Width(18), style.Height(18), style.Margin(0, -3, 0, -3), style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusSmall), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), themeStyle(func() style.Attr {
				return style.Background(fillHover.Alpha(0))
			}))

			chevron.Style(themeStyle(func() style.Attr {
				return style.Hover(

					style.TextColor(fg))
			}))

			chevron.Children(func() {
				ic := icon("chevron").Style(style.Width(12), style.Height(12))

				foldChevron(ic, func() bool { return a.open[p.ID] })
			}).OnClick(modelAction(func() { a.toggleOpen(p.ID) }))
			ui.Text(modelValue(func() string {
				return p.Name
			})).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(32), themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.FontWeight(600)).Tooltip(modelValue(func() string {
				return p.Name
			}))
			a.projectBranch(p)
			ui.Box().Style(style.Grow(1))
			if !a.open[p.ID] {
				a.projectActivity(p.ID)
			}
		})
		e.OnClick(modelAction(func() {
			if p.ID != a.state.ActiveProject {
				a.selectProject(p.ID)
			}
		}))
		contextMenu(e, func(m *appMenu) {
			m.Item(T("Worktrees")).Icon(menuIcon("branch")).OnClick(modelAction(func() {
				a.selectProject(p.ID)
				a.openWorktrees()
			}))
			{

				files := fileManager()
				m.Item(openLabel(files)).Icon(menuIcon("folder")).OnClick(modelAction(func() {
					a.openProjectIn(p, files)
				}))
			}
			a.groupMenuItems(m, p)
			m.Separator()
			m.Item(T("Edit project")).Icon(menuIcon("settings")).OnClick(modelAction(func() {
				a.editProject(p.ID)
			}))
			m.Item(T("Remove project")).Icon(menuIcon("trash")).OnClick(modelAction(func() {
				a.removeProject(p.ID)
			}))
		})
		// One slot at the end: the sessions folded away, or under the
		// pointer the button that adds one.

		addKey := "new-in-project-" + p.ID
		menuOpen := modelValue(func() bool { return a.addMenuShown(addKey) })
		ui.Show(func() bool { return (hovered.Get() || menuOpen.Get()) && mark.Get() == 0 }, func() {
			a.addButton(addKey, p.Name, 24, func() bool {
				if p.ID != a.state.ActiveProject {
					a.selectProject(p.ID)
				}
				return a.state.ActiveProject == p.ID
			})
		}, func() {
			ui.Box().Key("new-in-project-space").Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				modelShow(func() bool {
					return !a.open[p.ID] && count > 0
				}, func() {
					ui.Textf("%d", count).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					})).ContentTransition(ui.ContentTransition{Numeric: true})
				})
			})
		})
		ui.DynamicOn(mark.Get, func(at int) {
			if at != 0 {
				line := ui.Box().Key("drop-mark").Style(style.Position(style.Absolute), style.Left(4), style.Right(4), style.Height(2), style.Radius(1), themeStyle(func() style.Attr {
					return style.Background(accent)
				})).IgnoreInput(true)
				if at == 1 {

					line.Style(style.Top(-2))
				} else {

					line.Style(style.Bottom(-2))
				}
			}
		})
	})
}

// activity is what a project's agents are doing: at work, waiting on the
// person, or finished or failed unseen.
type activity struct{ working, waiting, done, failed int }

// countActivity counts what each project's agents are doing, once a frame,
// for the projects folded, and notes the sessions running.

func (a *App) countActivity() {
	if a.activity == nil {
		a.activity, a.running = map[string]activity{}, map[string]bool{}
	}
	if a.checkoutActivity == nil {
		a.checkoutActivity = map[checkoutKey]activity{}
	}
	clear(a.activity)
	clear(a.checkoutActivity)
	clear(a.running)
	for id, l := range a.live {
		if !l.Running {
			continue
		}
		if l.SessionID != "" {
			a.running[l.SessionID] = true
		}
		t := a.terminalInfo(id)
		if t == nil {
			continue
		}
		var add activity
		switch st := l.Status; {
		case st.waits():
			add.waiting = 1
		case st.State == "working":
			add.working = 1
		case st.State == "done" && !st.Seen:
			add.done = 1
		case st.State == "error" && !st.Seen:
			add.failed = 1
		default:
			continue
		}
		a.activity[t.ProjectID] = a.activity[t.ProjectID].plus(add)
		// The checkout too, for a worktree folded in the sidebar.
		key := checkoutKey{t.ProjectID, a.checkoutFor(*t)}
		a.checkoutActivity[key] = a.checkoutActivity[key].plus(add)
	}
}

func (n activity) plus(m activity) activity {
	return activity{n.working + m.working, n.waiting + m.waiting, n.done + m.done, n.failed + m.failed}
}

// projectActivity shows, on a folded project, what its agents are doing:
// those waiting on the person first, plainly, else those at work; then
// those finished, and those failed, the person has not looked at.
func (a *App) projectActivity(projectID string) {
	activityMarks(a.activity[projectID])
}

// activityMarks shows what folded agents are doing, as projectActivity.
func activityMarks(n activity) {
	waiting, working := n.waiting, n.working
	ended := func(key string, count int, col style.Color, label string) {
		if count == 0 {
			return
		}
		ui.Row().Key(key).Role(ui.RoleStatus).Label(label).Style(style.Height(20), style.NoShrink(true)).Tooltip(label).Children(func() {
			appear(activityMark(markStill, col, 6), style.Transform{Scale: .4})
			if count > 1 {
				ui.Textf("%d", count).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), style.TextColor(col)).ContentTransition(ui.ContentTransition{Numeric: true})
			}
		})
	}
	switch {
	case waiting > 0:
		label := Tf("%d waiting", waiting)
		ui.Row().Key("waiting").Role(ui.RoleStatus).Label(label).Style(style.Height(20), style.Gap(1), style.NoShrink(true)).Tooltip(label).Children(func() {
			activityMark(markPulsing, lamp, 7)
			ui.Text(label).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), style.FontWeight(600), themeStyle(func() style.Attr {
				return style.TextColor(fg)
			}), style.SingleLine(true)).ContentTransition(ui.ContentTransition{Numeric: true})
		})
	case working > 0:
		label := Tf("%d working", working)
		ui.Row().Key("working").Role(ui.RoleStatus).Label(label).Style(style.Height(20), style.Gap(1), style.NoShrink(true)).Tooltip(label).Children(func() {
			activityMark(markTurning, accent, 7)
			if working > 1 {
				ui.Textf("%d", working).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(accentInk)
				})).ContentTransition(ui.ContentTransition{Numeric: true})
			}
		})
	}
	ended("done", n.done, green, Tf("%d finished", n.done))
	ended("failed", n.failed, red, Tf("%d failed", n.failed))
}

func (a *App) projectIndex(id string) int {
	return slices.IndexFunc(a.state.Projects, func(p workspace.Project) bool { return p.ID == id })
}

// moveProject puts a project where another is: after it when moved down
// the list, before it when moved up.
func (a *App) moveProject(id, to string) {
	i, j := a.projectIndex(id), a.projectIndex(to)
	if i < 0 || j < 0 || i == j {
		return
	}
	p := a.state.Projects[i]
	p.GroupID = a.state.Projects[j].GroupID
	a.state.Projects = slices.Insert(slices.Delete(a.state.Projects, i, i+1), j, p)
	a.save()
}

// sessionMark is the bar beside the session in front, which slides from
// session to session.
type sessionMark struct{}

// sessionRow is a session under its project: in from it, on the project's
// guide line, which the session in front lights.
func (a *App) sessionRow(s workspace.Session, nth, depth int) {
	indent := float32(min(depth, 8) * sessionIndent)
	row := ui.Row().Key("session-" + s.ID).Style(style.Padding(0, 0, 0, sessionIndent+indent))

	row.Children(func() {
		ui.Box().Key("guide").Style(style.Position(style.Absolute), style.Left(guideX+indent), style.Top(-1), style.Bottom(0), style.Width(1), themeStyle(func() style.Attr {
			return style.Background(fg.Alpha(.08))
		})).IgnoreInput(true)
		if depth > 0 {
			ui.Box().Style(style.Position(style.Absolute), style.Left(guideX), style.Top(-1), style.Bottom(0), style.Width(1), themeStyle(func() style.Attr {
				return style.Background(fg.Alpha(.08))
			})).IgnoreInput(true)
		}
		modelShow(
			func() bool {
				return a.sessionSelected(s.ID)
			}, func() {

				ui.Box().Key("in-front").Style(style.Position(style.Absolute), style.Left(guideX+indent-.5), style.Top(8), style.Bottom(8), style.Width(2), style.Radius(1), themeStyle(func() style.Attr {
					return style.Background(accent)
				}), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Colors: true, Shadow: true, Match: sessionMark{}})).IgnoreInput(true)

			})
		a.sessionButton(s)
	})
}

// guideX is where a project's guide line runs, in its session rows: under
// the middle of its chevron.
const guideX = 11.5

func (a *App) sessionButton(s workspace.Session) {
	e := ui.ButtonBase().Key(s.ID).Label(Tf("Session %s", s.Name)).Style(style.Height(heightRow), style.Grow(1), style.MinWidth(0), style.Padding(0, 4, 0, 8), style.Radius(radiusControl), style.Gap(8), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	_, l := a.sessionTerminal(s.ID)
	running := l != nil && l.Running
	waits := running && l.Status.waits()
	selected := a.sessionSelected(s.ID)
	switch {
	case selected:
		e.Style(themeStyle(func() style.Attr {
			return style.Background(fillSelected)
		}))
	default:

		e.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}
	e.Style(fade).Children(func() {
		if selected {
			ui.Box().Key("active-bar").Style(style.Position(style.Absolute), style.Left(1), style.Top((heightRow-14)/2), style.Width(2.5), style.Height(14), style.Radius(2), themeStyle(func() style.Attr {
				return style.Background(accent)
			}))
		}
		if a.sessionBranches[s.ID] {
			label := Tf("Collapse subagents of %s", s.Name)
			if a.sessionCollapsed[s.ID] && a.search == "" {
				label = Tf("Expand subagents of %s", s.Name)
			}
			// Share the agent's slot so branches and leaves stay aligned.
			// Keep the button stable while its mark changes on row hover.
			fold := ui.ButtonBase().Key("fold-children").Label(label).Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusSmall), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
			fold.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.TextColor(fg))
			}))

			hovered := hoverSignal(e)
			fold.Children(func() {
				ui.Show(hovered, func() {
					chevron := icon("chevron").Style(style.Width(12), style.Height(12))
					foldChevron(chevron, func() bool { return !a.sessionCollapsed[s.ID] || a.search != "" })
				}, func() {
					agentIcon(s.Agent, 20)
				})
			}).OnClick(modelAction(func() {
				if a.sessionCollapsed == nil {
					a.sessionCollapsed = map[string]bool{}
				}
				a.sessionCollapsed[s.ID] = !a.sessionCollapsed[s.ID]
			}))
		} else {
			agentIcon(s.Agent, 20)
		}
		name := ui.Text(s.Name).Style(style.SingleLine(true), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.Grow(1), style.MinWidth(0))
		if selected {
			name.Style(style.FontWeight(500))
		}
		// The agent's state when it works or needs the person, else when
		// it last worked.
		if running {
			if _, ok := l.Status.color(); ok {
				e.Tooltip(modelValue(func() string {
					return l.Status.describe()
				}))
				modelShow(func() bool {
					return l.Status.needsYou()
				}, func() {
					// The mark carries the color; the words say why.
					weight, tone := 400, muted
					if waits {
						weight, tone = 600, fg
					}
					ui.Text(modelValue(func() string {
						return shortStatus(l.Status)
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), style.FontWeight(style.Weight(weight)), style.TextColor(tone), style.SingleLine(true), style.NoShrink(true))
				})
				statusDot(l.Status, 7)
				return
			}
		}
		ui.Text(humanTime(s.Updated)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true), style.NoShrink(true), style.Margin(0, 4, 0, 0))
		if running {
			ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), themeStyle(func() style.Attr {
				return style.Background(green.Alpha(.8))
			}), style.NoShrink(true), style.Margin(0, 4, 0, 0)).Tooltip(T("Running"))
		}
	})
	e.OnClick(modelAction(func() { a.selectSession(s.ID) }))
	contextMenu(e, func(m *appMenu) {
		_, running := a.sessionTerminal(s.ID)
		m.Item(T("Start subagent")).Icon(menuIcon("plus")).Disabled(a.core == nil || a.state.LocalTerminals || running == nil || !running.Running || running.Lost || running.Address == "").OnClick(modelAction(func() {
			a.newSubagentForm(s.ID)
		}))
		if s.Baseline != "" {
			m.Item(T("Review changes")).Icon(menuIcon("changes")).OnClick(modelAction(func() {
				a.reviewChanges(s.ID)
			}))
		}
		m.Item(T("Rename")).Icon(menuIcon("edit")).OnClick(modelAction(func() {
			a.renameID = s.ID
			a.renameText = s.Name
			a.renameOpen = true
		}))
		m.Item(T("Stop process")).Icon(menuIcon("stop")).Disabled(running == nil || !running.Running).OnClick(modelAction(func() {
			a.ask(sessionStopPrompt(s, a.hasSessionChildren(s.ID)), func() { a.closeSession(s.ID) })
		}))
		m.Item(resumeLabel(s)).Icon(menuIcon("play")).Disabled(running != nil && running.Running).OnClick(modelAction(func() {
			a.restartSession(s.ID)
		}))
		m.Separator()
		m.Item(T("Remove from list")).Icon(menuIcon("trash")).OnClick(modelAction(func() {
			a.askRemoveSession(s.ID)
		}))
	})
}

func (a *App) center() {
	c := ui.Current()
	card(ui.Column().Key("center").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)), &bgCenter).Children(func() {
		ui.Box().Key("stage").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
			type pageKey struct {
				name, id, split string
				live, beside    *liveSession
				preview         *preview
			}
			key := modelValue(func() pageKey {
				session := a.terminalInfo(a.state.ActiveSession)
				name := a.stageKey(session)
				id := a.state.ActiveSession
				split, beside := a.besideTerminal()
				return pageKey{name, id, split, a.live[id], beside, a.preview}
			})
			ui.DynamicOn(key.Get, func(key pageKey) {
				motion := style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true}))
				if ui.Untrack(c.Preferences).ReduceMotion {
					motion = style.Of()
				}
				ui.Column().Key(key.name).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), motion).Children(func() { a.stage(a.terminalInfo(key.id)) })
			})
		})
	})
}

// stageKey names what the center shows, so that changing it crossfades.
func (a *App) stageKey(s *workspace.Session) string {
	switch {
	case a.preview != nil:
		return "preview:" + a.preview.Title
	case a.newChat.Open:
		return "new-chat"
	case a.overview:
		return "overview"
	case s == nil:
		return "new-chat"
	}
	return "terminal"
}

func (a *App) stage(s *workspace.Session) {
	if a.preview != nil {
		a.previewView()
		return
	}
	if a.newChat.Open {
		a.newChatView()
		return
	}
	if a.overview {
		a.overviewView()
		return
	}
	if s == nil {
		a.newChatView()
		return
	}
	if l := a.live[s.ID]; l != nil {
		if id, beside := a.besideTerminal(); beside != nil {
			front := func() {
				a.frontPane(s.ID, l)
			}
			ui.SplitPercent(bindField(&a.splitPercent), front, func() { a.besidePane(id, beside) }).Reset(50).Key("terminal-split").Style(style.Grow(1), style.MinHeight(0))
		} else {
			a.terminalPane(s.ID, l, true)
		}
		return
	}
	// Read a persisted conversation without a terminal snapshot or a CLI.
	if v := a.chatFor(s.ID); v != nil && v.path != "" {
		v.terminal = false
		paneNotice("chat", T("Conversation history"), &muted, func() {
			button("resume-history", resumeLabel(*s)).Style(style.Height(heightSmall)).OnClick(modelAction(func() { a.restartSession(s.ID) }))
		})
		ui.Column().Key("history-chat").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() { a.conversationPane(s.ID, &liveSession{History: true}, v, false) })
		return
	}
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
		agentIcon(s.Agent, 44)
		text := T("This session is not running")
		if s.ExternalID != "" {
			text = T("An agent conversation on this computer")
		}
		ui.Text(text).Style(themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}), style.Margin(4, 0, 0, 0))
		primaryButton("resume", resumeLabel(*s)).Style(style.Padding(0, 18, 0, 18)).OnClick(modelAction(func() { a.restartSession(s.ID) }))
	})
}

func (a *App) previewView() {
	p := a.preview
	if p.Doc != nil {
		a.documentView(p)
		return
	}
	ui.Row().Style(style.Height(heightBar), style.NoShrink(true), style.Padding(0, 8, 0, 16), style.Gap(8), themeStyle(func() style.Attr {
		return style.BorderColor(border)
	}), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		fileGlyph(p.Title, 14)
		ui.Text(modelValue(func() string {
			return p.Title
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.Grow(1))
		iconButton("preview-close", "close", T("Back to terminal")).OnClick(modelAction(a.closePreview))
	})
	indexedList(nil, func() int {
		return len(p.Lines)
	}, func(i int) {
		ui.Row().Style(style.Height(21), style.Padding(0, 16)).Children(func() {
			ui.Text(modelValue(func() string {
				return p.Lines[i]
			})).Style(style.SingleLine(true), style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}))
		})
	}).RowStyle(style.MinWidth(1400)).Key("preview-"+p.Title).
		Style(style.Grow(1), style.Padding(8, 0))
}
