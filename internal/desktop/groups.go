package desktop

import (
	"slices"
	"strings"

	"carrel/internal/workspace"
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

func (a *App) groupDialog(c *ui.Context) {
	modal(c, "group-dialog", &a.groupForm.Open, 430, func() {
		f := &a.groupForm
		title := T("New group")
		if f.ID != "" {
			title = T("Rename group")
		}
		dialogTitle(c, title)
		ui.TextInput(c.Key("group-name"), &f.Name).Label(T("Group name")).Placeholder(T("e.g. Work, Personal, Open Source")).Height(heightControl).AutoFocus().OnSubmit(a.saveGroup)
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(textBody).TextColor(red)
		}
		ui.Row(c).Justify(ui.End).Gap(10).Margin(6, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { f.Open = false })
			primaryButton(c, "save-group", T("Save")).Disabled(strings.TrimSpace(f.Name) == "").OnClick(a.saveGroup)
		})
	})
}

const groupHeaderHeight = 26

// groupHeader renders a collapsible project group header row in the sidebar.
func (a *App) groupHeader(c *ui.Context, g workspace.ProjectGroup, count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 6
	}
	row := ui.Row(c.Key("g-"+g.ID)).Height(groupHeaderHeight).Margin(top, 0, 0, 0).Padding(0, 2, 0, 4).Radius(radiusControl).Background(fillHover.Alpha(0))
	if from, ok := ui.Drop[projectDrag](row); ok {
		a.post(func() { a.moveProjectToGroup(string(from), g.ID) })
	}
	if from, ok := ui.Drop[groupDrag](row); ok {
		a.post(func() { a.moveGroup(string(from), g.ID) })
	}
	dropProject := false
	if _, ok := ui.DragOver[projectDrag](row); ok {
		dropProject = true
		row.Background(fillActive)
	}
	mark := 0
	if from, ok := ui.DragOver[groupDrag](row); ok && string(from) != g.ID {
		mark = 1
		if a.groupIndex(string(from)) < a.groupIndex(g.ID) {
			mark = 2
		}
	}
	if !dropProject && row.Hovered() {
		row.Background(fillHover)
	}
	row.Transition(fade).Children(func() {
		foldLabel := Tf("Collapse %s", g.Name)
		turn := float32(90)
		if g.Collapsed {
			foldLabel, turn = Tf("Expand %s", g.Name), 0
		}
		e := ui.ButtonBase(c.Key("group-toggle")).Label(foldLabel).Height(groupHeaderHeight).Grow(1).MinWidth(0).Padding(0, 4).Gap(5).Justify(ui.Start).TextColor(muted)
		e.Drag(groupDrag(g.ID))
		if row.Hovered() {
			e.TextColor(fg)
		}
		if e.Dragging() {
			row.Opacity(.4)
		}
		e.Children(func() {
			ic := icon(c, "chevron").Size(11, 11).TextColor(faint)
			ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
			icon(c, "folder").Size(13, 13).TextColor(faint)
			ui.Text(c, g.Name).SingleLine().Shrink(1).MinWidth(24).FontSize(textSmall).FontWeight(600).Tooltip(g.Name)
			if count > 0 {
				ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
			}
			ui.Box(c).Grow(1)
			if g.Collapsed {
				activityMarks(c, a.groupActivity(g.ID))
			}
		}).OnClick(func() { a.toggleGroup(g.ID) })

		contextMenu(e, func(m *ui.Menu) {
			if m.Item(T("Add project")).Icon(menuIcon("plus")).Chosen() {
				a.editProjectInGroup(g.ID)
			}
			if m.Item(T("Rename group")).Icon(menuIcon("edit")).Chosen() {
				a.openGroupForm(g.ID)
			}
			m.Separator()
			if m.Item(T("Remove group")).Icon(menuIcon("trash")).Chosen() {
				a.removeGroup(g.ID)
			}
		})

		if row.Hovered() && mark == 0 {
			toneButton(c, "add-in-group-"+g.ID, T("Add project"), muted, func() {
				icon(c, "plus").Size(13, 13)
			}).Size(22, 22).OnClick(func() { a.editProjectInGroup(g.ID) })
		}
		if mark != 0 {
			line := ui.Box(c.Key("drop-mark")).Absolute().Left(4).Right(4).Height(2).Radius(1).Background(accent).IgnoreInput(true)
			if mark == 1 {
				line.Top(-2)
			} else {
				line.Bottom(-2)
			}
		}
	})
}

// ungroupedHeader renders a lightweight drop-target heading for ungrouped
// projects when at least one project group exists.
func (a *App) ungroupedHeader(c *ui.Context, count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 6
	}
	row := ui.Row(c.Key("g-ungrouped")).Height(groupHeaderHeight).Margin(top, 0, 0, 0).Padding(0, 6, 0, 10).Radius(radiusControl).Gap(5).AlignItems(ui.Center)
	if from, ok := ui.Drop[projectDrag](row); ok {
		a.post(func() { a.moveProjectToGroup(string(from), "") })
	}
	if _, ok := ui.DragOver[projectDrag](row); ok {
		row.Background(fillActive)
	}
	row.Children(func() {
		ui.Text(c, T("Ungrouped")).FontSize(textMicro).FontWeight(600).TextColor(faint).SingleLine()
		if count > 0 {
			ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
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
			if m.Item(label).Icon(menuIcon("folder")).Disabled(p.GroupID == g.ID).Chosen() {
				a.moveProjectToGroup(p.ID, g.ID)
			}
		}
		if p.GroupID != "" {
			if m.Item(T("Remove from group")).Icon(menuIcon("close")).Chosen() {
				a.moveProjectToGroup(p.ID, "")
			}
		}
	}
}

// runningAgentsSection renders the Running Agents panel in the sidebar above
// Projects (replacing the fixed Agents tab on the left of the tab bar).
func (a *App) runningAgentsSection(c *ui.Context) {
	cards := a.agentCards()
	running, waiting := a.agentCounts()
	ui.Column(c.Key("running-agents")).Shrink(0).Padding(2, 4, 4, 4).Gap(1).Children(func() {
		front := a.overviewShown()
		row := ui.Row(c.Key("running-agents-head")).Height(heightRow).Shrink(0).Padding(0, 2, 0, 0).Radius(radiusControl).Background(fillHover.Alpha(0))
		if front {
			row.Background(fillActive)
		} else if row.Hovered() {
			row.Background(fillHover)
		}
		row.Transition(fade).Children(func() {
			btn := ui.ButtonBase(c.Key("running-agents-board")).Label(T("Agents")).Tooltip(T("Agents") + " · " + shortcut("A")).
				Height(heightRow).Grow(1).MinWidth(0).Justify(ui.Start).Padding(0, 8).Gap(8).TextColor(muted)
			if front {
				btn.TextColor(accentInk)
			} else if row.Hovered() {
				btn.TextColor(fg)
			}
			btn.Children(func() {
				icon(c, "grid").Size(15, 15)
				ui.Text(c, T("Running agents")).FontSize(textLabel).FontWeight(500).SingleLine()
				ui.Box(c).Grow(1)
				if waiting > 0 {
					ui.Row(c.Key("running-waiting")).Height(16).Padding(0, 5).Gap(3).Radius(8).Background(lamp.Alpha(.18)).AlignItems(ui.Center).Children(func() {
						activityMark(c, markPulsing, lamp, 6)
						ui.Textf(c, "%d", waiting).FontSize(textMicro).FontWeight(600).TextColor(fg).ContentTransition(ui.ContentTransition{Numeric: true})
					})
				}
				if running > 0 {
					col, ground := faint, fg.Alpha(.07)
					if front {
						col, ground = accentInk, accent.Alpha(.14)
					}
					ui.Box(c.Key("running-count")).Height(16).MinWidth(16).Padding(0, 5).Radius(8).Background(ground).Center().Children(func() {
						ui.Textf(c, "%d", running).FontSize(textMicro).FontWeight(600).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
					})
				}
			}).OnClick(a.showOverview)

			if len(cards) > 0 {
				turn := float32(90)
				foldLabel := T("Collapse running agents")
				if a.runningCollapsed {
					turn = 0
					foldLabel = T("Expand running agents")
				}
				toneButton(c, "running-fold", foldLabel, faint, func() {
					ic := icon(c, "chevron").Size(12, 12)
					ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
				}).Size(22, 22).OnClick(func() { a.runningCollapsed = !a.runningCollapsed })
			}
		})

		if len(cards) == 0 || a.runningCollapsed || front {
			return
		}
		listContent := func() {
			ui.Column(c.Key("running-list-items")).FillWidth().Gap(1).Children(func() {
				for _, card := range cards {
					a.runningAgentRow(c, card)
				}
			})
		}
		if len(cards) > 5 {
			ui.Scroll(c.Key("running-list-scroll")).MaxHeight(160).FillWidth().Children(listContent)
		} else {
			listContent()
		}
	})
}

func (a *App) runningAgentRow(c *ui.Context, card agentCard) {
	selected := !a.overviewShown() && !a.newChatShown() && !a.tasks.Open && !a.usage.Open && a.preview == nil && a.state.ActiveSession == card.ID
	e := ui.ButtonBase(c.Key("run-"+card.ID)).Label(Tf("Running agent %s", card.Name)).
		Height(heightRow).FillWidth().Padding(0, 6, 0, 10).Gap(7).Radius(radiusControl).Background(fillHover.Alpha(0))
	if selected {
		e.Background(fillSelected)
	} else if e.Hovered() {
		e.Background(fillHover)
	}
	e.Transition(fade).Children(func() {
		agentIcon(c, card.Agent, 16)
		name := ui.Text(c, card.Name).SingleLine().FontSize(textBody).Grow(1).MinWidth(0)
		if selected {
			name.FontWeight(500)
		}
		if card.Project != "" {
			ui.Text(c, card.Project).SingleLine().FontSize(textMicro).TextColor(faint).MaxWidth(64).Shrink(0)
		}
		if _, ok := card.Status.color(); ok {
			statusDot(c, card.Status, 7)
		} else {
			ui.Box(c).Size(5, 5).Radius(3).Background(green.Alpha(.8)).Shrink(0).Tooltip(T("Running"))
		}
	}).OnClick(func() { a.reveal(card.ID) })
	contextMenu(e, func(m *ui.Menu) {
		if m.Item(T("Open")).Icon(menuIcon("arrow")).Chosen() {
			a.reveal(card.ID)
		}
		m.Separator()
		if m.Item(T("Stop process")).Icon(menuIcon("stop")).Chosen() {
			a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(card.ID, true) })
		}
	})
}
