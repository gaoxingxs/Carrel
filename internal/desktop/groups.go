package desktop

import (
	"slices"
	"strings"

	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type groupForm struct {
	Open            bool
	ID, Name, Error string
}

// groupDrag is a project group dragged by its header to reorder groups.
type groupDrag string

// openGroupForm opens the create (id == "") or rename group dialog.
func (a *App) openGroupForm(id string) {
	a.groupForm = groupForm{Open: true, ID: id}
	if g := a.state.ProjectGroup(id); g != nil {
		a.groupForm.Name = g.Name
	}
}

func (a *App) saveGroup() {
	name := strings.TrimSpace(a.groupForm.Name)
	if name == "" {
		a.groupForm.Error = T("Enter a group name")
		return
	}
	for _, g := range a.state.ProjectGroups {
		if g.ID != a.groupForm.ID && strings.EqualFold(g.Name, name) {
			a.groupForm.Error = T("A group with this name already exists")
			return
		}
	}
	if g := a.state.ProjectGroup(a.groupForm.ID); g != nil {
		g.Name = name
	} else {
		a.state.ProjectGroups = append(a.state.ProjectGroups, workspace.ProjectGroup{
			ID:   workspace.ID(),
			Name: name,
		})
	}
	a.groupForm.Open = false
	a.save()
}

func (a *App) removeGroup(id string) {
	g := a.state.ProjectGroup(id)
	if g == nil {
		return
	}
	a.ask(Tf("Remove group “%s”? Its projects stay ungrouped.", g.Name), func() {
		for i := range a.state.Projects {
			if a.state.Projects[i].GroupID == id {
				a.state.Projects[i].GroupID = ""
			}
		}
		a.state.ProjectGroups = slices.DeleteFunc(a.state.ProjectGroups, func(item workspace.ProjectGroup) bool {
			return item.ID == id
		})
		a.save()
	})
}

func (a *App) toggleGroup(id string) {
	if g := a.state.ProjectGroup(id); g != nil {
		g.Collapsed = !g.Collapsed
		a.save()
	}
}

func (a *App) moveProjectToGroup(projectID, groupID string) {
	p := a.state.Project(projectID)
	if p == nil {
		return
	}
	if groupID != "" && a.state.ProjectGroup(groupID) == nil {
		groupID = ""
	}
	if p.GroupID == groupID {
		return
	}
	p.GroupID = groupID
	if groupID != "" {
		if g := a.state.ProjectGroup(groupID); g != nil && g.Collapsed {
			g.Collapsed = false
		}
	}
	a.save()
}

func (a *App) groupIndex(id string) int {
	return slices.IndexFunc(a.state.ProjectGroups, func(g workspace.ProjectGroup) bool { return g.ID == id })
}

func (a *App) moveGroup(fromID, toID string) {
	i, j := a.groupIndex(fromID), a.groupIndex(toID)
	if i < 0 || j < 0 || i == j {
		return
	}
	g := a.state.ProjectGroups[i]
	a.state.ProjectGroups = slices.Insert(slices.Delete(a.state.ProjectGroups, i, i+1), j, g)
	a.save()
}

// groupActivity aggregates running/waiting/done/failed counts across all
// projects in a group so collapsed groups still surface agent status.
func (a *App) groupActivity(groupID string) activity {
	var total activity
	for _, p := range a.state.Projects {
		if p.GroupID == groupID {
			total = total.plus(a.activity[p.ID])
		}
	}
	return total
}

func (a *App) groupDialog() {
	modal("group-dialog", &a.groupForm.Open, 430, func() {
		f := &a.groupForm
		title := T("New group")
		if f.ID != "" {
			title = T("Rename group")
		}
		dialogTitle(title)
		ui.TextInput(bindField(&f.Name)).Placeholder(T("e.g. Work, Personal, Open Source")).OnSubmit(modelAction(a.saveGroup)).Key("group-name").Label(T("Group name")).Style(s.Height(heightControl)).AutoFocus()
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), themeStyle(func() s.Attr {
					return s.TextColor(red)
				}))
			})
		ui.Row().Style(s.Justify(s.End), s.Gap(10), s.Margin(6, 0, 0, 0)).Children(func() {
			button("cancel", T("Cancel")).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("save-group", T("Save")).Disabled(modelValue(func() bool {
				return strings.TrimSpace(f.Name) == ""
			})).OnClick(modelAction(a.saveGroup))
		})
	})
}

const groupHeaderHeight = 26

// groupHeader renders a collapsible project group header row in the sidebar.
func (a *App) groupHeader(g workspace.ProjectGroup, count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 6
	}
	row := ui.Row().Key("g-"+g.ID).Style(s.Height(groupHeaderHeight), s.Margin(top, 0, 0, 0), s.Padding(0, 2, 0, 4), s.Radius(radiusControl), themeStyle(func() s.Attr {
		return s.Background(fillHover.Alpha(0))
	}))

	row.OnDrop(func(from projectDrag, _ ui.Point) { a.post(func() { a.moveProjectToGroup(string(from), g.ID) }) })

	row.OnDrop(func(from groupDrag, _ ui.Point) { a.post(func() { a.moveGroup(string(from), g.ID) }) })
	hovered := hoverSignal(row)
	dragging := ui.NewSignal(false)
	dropProject, mark := ui.NewSignal(false), ui.NewSignal(0)
	row.OnDragOver(func(_ projectDrag, over bool) { dropProject.Set(over) })
	row.OnDragOver(func(from groupDrag, over bool) {
		value := 0
		if over && string(from) != g.ID {
			value = 1
			if a.groupIndex(string(from)) < a.groupIndex(g.ID) {
				value = 2
			}
		}
		mark.Set(value)
	})
	row.Style(s.Background(func() s.Color {
		if dropProject.Get() {
			return fillActive
		}
		if hovered.Get() {
			return fillHover
		}
		return s.Transparent
	}), s.Opacity(func() float32 {
		if dragging.Get() {
			return .4
		}
		return 1
	}))
	row.Style(fade).Children(func() {
		foldLabel := Tf("Collapse %s", g.Name)

		if g.Collapsed {
			foldLabel = Tf("Expand %s", g.Name)
		}
		e := ui.ButtonBase().Key("group-toggle").Label(foldLabel).Style(s.Height(groupHeaderHeight), s.Grow(1), s.MinWidth(0), s.Padding(0, 4), s.Gap(5), s.Justify(s.Start), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}))
		e.Drag(groupDrag(g.ID))

		row.Group()
		e.Style(themeStyle(func() s.Attr {
			return s.GroupHover(s.TextColor(fg))
		}))

		e.OnDragging(dragging.Set)
		e.Children(func() {
			ic := icon("chevron").Style(s.Width(11), s.Height(11), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))

			foldChevron(ic, func() bool {
				return func() bool {
					for _, group := range a.state.ProjectGroups {
						if group.ID == g.ID {
							return !group.Collapsed
						}
					}
					return false
				}()
			})
			icon("folder").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
			ui.Text(g.Name).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(24), themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), s.FontWeight(600)).Tooltip(g.Name)
			if count > 0 {
				ui.Textf("%d", count).Style(themeStyle(func() s.Attr {
					return s.FontSize(textMicro)
				}), themeStyle(func() s.Attr {
					return s.TextColor(faint)
				})).ContentTransition(ui.ContentTransition{Numeric: true})
			}
			ui.Box().Style(s.Grow(1))
			if g.Collapsed {
				activityMarks(a.groupActivity(g.ID))
			}
		}).OnClick(modelAction(func() { a.toggleGroup(g.ID) }))

		contextMenu(e, func(m *ui.Menu) {
			m.Item(T("Add project")).Icon(menuIcon("plus")).OnClick(modelAction(func() {
				a.editProjectInGroup(g.ID)
			}))
			m.Item(T("Rename group")).Icon(menuIcon("edit")).OnClick(modelAction(func() {
				a.openGroupForm(g.ID)
			}))
			m.Separator()
			m.Item(T("Remove group")).Icon(menuIcon("trash")).OnClick(modelAction(func() {
				a.removeGroup(g.ID)
			}))
		})

		ui.Show(func() bool { return hovered.Get() && mark.Get() == 0 }, func() {
			toneButton("add-in-group-"+g.ID, T("Add project"), muted, func() {
				icon("plus").Style(s.Width(13), s.Height(13))
			}).Style(s.Width(22), s.Height(22)).OnClick(modelAction(func() { a.editProjectInGroup(g.ID) }))
		})
		ui.Show(func() bool { return mark.Get() != 0 }, func() {
			ui.Box().Key("drop-mark").Style(s.Position(s.Absolute), s.Left(4), s.Right(4), s.Height(2), s.Radius(1), themeStyle(func() s.Attr {
				return s.Background(accent)
			}), s.Dynamic(func() s.Attr {
				if mark.Get() == 1 {
					return s.Top(-2)
				}
				return s.Bottom(-2)
			})).IgnoreInput(true)
		})

	})
}

// ungroupedHeader renders a lightweight drop-target heading for ungrouped
// projects when at least one project group exists.
func (a *App) ungroupedHeader(count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 6
	}
	row := ui.Row().Key("g-ungrouped").Style(s.Height(groupHeaderHeight), s.Margin(top, 0, 0, 0), s.Padding(0, 6, 0, 10), s.Radius(radiusControl), s.Gap(5), s.Align(s.Center))

	row.OnDrop(func(from projectDrag, _ ui.Point) { a.post(func() { a.moveProjectToGroup(string(from), "") }) })

	over := ui.NewSignal(false)
	row.OnDragOver(func(_ projectDrag, on bool) { over.Set(on) })
	row.Style(s.Background(func() s.Color {
		if over.Get() {
			return fillActive
		}
		return s.Transparent
	}))
	row.Children(func() {
		ui.Text(T("Ungrouped")).Style(themeStyle(func() s.Attr {
			return s.FontSize(textMicro)
		}), s.FontWeight(600), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}), s.SingleLine(true))
		if count > 0 {
			ui.Textf("%d", count).Style(themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			})).ContentTransition(ui.ContentTransition{Numeric: true})
		}
	})
}

// editProjectInGroup opens the Add project dialog pre-assigned to groupID.
func (a *App) editProjectInGroup(groupID string) {
	a.editProject("")
	a.projectForm.GroupID = groupID
}

// groupMenuItems appends group assignment actions to a project's context menu.
func (a *App) groupMenuItems(m *ui.Menu, p workspace.Project) {
	if len(a.state.ProjectGroups) > 0 {
		m.Separator()
		for _, g := range a.state.ProjectGroups {
			label := Tf("Move to %s", g.Name)
			if p.GroupID == g.ID {
				label = "✓ " + g.Name
			}
			m.Item(label).Icon(menuIcon("folder")).Disabled(p.GroupID == g.ID).OnClick(modelAction(func() {
				a.moveProjectToGroup(p.ID, g.ID)
			}))
		}
		if p.GroupID != "" {
			m.Item(T("Remove from group")).Icon(menuIcon("close")).OnClick(modelAction(func() {
				a.moveProjectToGroup(p.ID, "")
			}))
		}
	}
}

// runningAgentsSection renders the Running Agents panel in the sidebar above
// Projects (replacing the fixed Agents tab on the left of the tab bar).
func (a *App) runningAgentsSection() {
	modelSection(func() any {
		return []any{a.agentCards(), a.runningCollapsed, a.overviewShown(), a.state.ActiveSession, a.newChatShown(), a.tasks.Open, a.usage.Open, a.preview}
	}, func() {
		cards := a.agentCards()
		running, waiting := a.agentCounts()
		ui.Column().Key("running-agents").Style(s.NoShrink(true), s.Padding(2, 4, 4, 4), s.Gap(1)).Children(func() {
			front := a.overviewShown()
			row := ui.Row().Key("running-agents-head").Style(s.Height(heightRow), s.NoShrink(true), s.Padding(0, 2, 0, 0), s.Radius(radiusControl), themeStyle(func() s.Attr {
				return s.Background(fillHover.Alpha(0))
			}))
			if front {
				row.Style(themeStyle(func() s.Attr {
					return s.Background(fillActive)
				}))
			} else {
				row.Style(themeStyle(func() s.Attr {
					return s.Hover(s.
						Background(fillHover))
				}))
			}

			row.Style(fade).Children(func() {
				btn := ui.ButtonBase().Key("running-agents-board").Label(T("Agents")).Tooltip(T("Agents")+" · "+shortcut("A")).
					Style(s.Height(heightRow), s.Grow(1), s.MinWidth(0), s.Justify(s.Start), s.Padding(0, 8), s.Gap(8), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}))
				if front {
					btn.Style(themeStyle(func() s.Attr {
						return s.TextColor(accentInk)
					}))
				} else {
					row.Group()
					btn.Style(themeStyle(func() s.Attr {
						return s.GroupHover(s.TextColor(fg))
					}))
				}

				btn.Children(func() {
					icon("grid").Style(s.Width(15), s.Height(15))
					ui.Text(T("Running agents")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textLabel)
					}), s.FontWeight(500), s.SingleLine(true))
					ui.Box().Style(s.Grow(1))
					if waiting > 0 {
						ui.Row().Key("running-waiting").Style(s.Height(16), s.Padding(0, 5), s.Gap(3), s.Radius(8), themeStyle(func() s.Attr {
							return s.Background(lamp.Alpha(.18))
						}), s.Align(s.Center)).Children(func() {
							activityMark(markPulsing, lamp, 6)
							ui.Textf("%d", waiting).Style(themeStyle(func() s.Attr {
								return s.FontSize(textMicro)
							}), s.FontWeight(600), themeStyle(func() s.Attr {
								return s.TextColor(fg)
							})).ContentTransition(ui.ContentTransition{Numeric: true})
						})
					}
					if running > 0 {
						col, ground := faint, fg.Alpha(.07)
						if front {
							col, ground = accentInk, accent.Alpha(.14)
						}
						ui.Box().Key("running-count").Style(s.Height(16), s.MinWidth(16), s.Padding(0, 5), s.Radius(8), s.Background(ground), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Textf("%d", running).Style(themeStyle(func() s.Attr {
								return s.FontSize(textMicro)
							}), s.FontWeight(600), s.TextColor(col)).ContentTransition(ui.ContentTransition{Numeric: true})
						})
					}
				}).OnClick(modelAction(a.showOverview))

				if len(cards) > 0 {

					foldLabel := T("Collapse running agents")
					if a.runningCollapsed {

						foldLabel = T("Expand running agents")
					}
					toneButton("running-fold", foldLabel, faint, func() {
						ic := icon("chevron").Style(s.Width(12), s.Height(12))
						foldChevron(ic, func() bool { return !a.runningCollapsed })
					}).Style(s.Width(22), s.Height(22)).OnClick(modelAction(func() { a.runningCollapsed = !a.runningCollapsed }))
				}
			})

			if len(cards) == 0 || a.runningCollapsed || front {
				return
			}
			listContent := func() {
				ui.Column().Key("running-list-items").Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, card := range cards {
						a.runningAgentRow(card)
					}
				})
			}
			if len(cards) > 5 {
				ui.ScrollView().Key("running-list-scroll").Style(s.MaxHeight(160), s.Width(s.Fill)).Children(listContent)
			} else {
				listContent()
			}
		})
	})
}

func (a *App) runningAgentRow(card agentCard) {
	selected := !a.overviewShown() && !a.newChatShown() && !a.tasks.Open && !a.usage.Open && a.preview == nil && a.state.ActiveSession == card.ID
	e := ui.ButtonBase().Key("run-"+card.ID).Label(Tf("Running agent %s", card.Name)).
		Style(s.Height(heightRow), s.Width(s.Fill), s.Padding(0, 6, 0, 10), s.Gap(7), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(fillHover.Alpha(0))
		}))
	if selected {
		e.Style(themeStyle(func() s.Attr {
			return s.Background(fillSelected)
		}))
	} else {
		e.Style(themeStyle(func() s.Attr {
			return s.Hover(s.
				Background(fillHover))
		}))
	}

	e.Style(fade).Children(func() {
		agentIcon(card.Agent, 16)
		name := ui.Text(card.Name).Style(s.SingleLine(true), themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), s.Grow(1), s.MinWidth(0))
		if selected {
			name.Style(s.FontWeight(500))
		}
		if card.Project != "" {
			ui.Text(card.Project).Style(s.SingleLine(true), themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}), s.MaxWidth(64), s.NoShrink(true))
		}
		if _, ok := card.Status.color(); ok {
			statusDot(card.Status, 7)
		} else {
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), themeStyle(func() s.Attr {
				return s.Background(green.Alpha(.8))
			}), s.NoShrink(true)).Tooltip(T("Running"))
		}
	}).OnClick(modelAction(func() { a.reveal(card.ID) }))
	contextMenu(e, func(m *ui.Menu) {
		m.Item(T("Open")).Icon(menuIcon("arrow")).OnClick(modelAction(func() {
			a.reveal(card.ID)
		}))
		m.Separator()
		m.Item(T("Stop process")).Icon(menuIcon("stop")).OnClick(modelAction(func() {
			a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(card.ID, true) })
		}))
	})
}
