package desktop

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type taskBoard struct {
	Open, ShowDone, focusInput bool
	Draft, Query               string
	Quadrant                   int
	// Project is the project a captured task goes to, if any.
	Project          string
	View, Filter     int // tracking (default) or priorities; optional status group
	filter           int
	trackingReady    bool
	trackingCount    int
	tracked          []int
	statuses         map[string]string
	progressRows     []taskProgressRow
	progressList     ui.ListState
	ready            bool
	count, remaining int
	projects         int
	query            string
	showDone         bool
	groups           [4][]workspace.Task
	// rows are each quadrant's cards under their projects' headings.
	rows  [4][]taskRow
	lists [4]ui.ListState
}

// taskRow is a project's heading (task -1) or a card in a quadrant.
type taskRow struct {
	project string
	task    int
}

type taskEditor struct {
	Open                    bool
	ID, Title, Notes, Error string
	Quadrant                int
	ProjectID               string
}

type taskDrag string

func quadrantNames() []string {
	return []string{T("Important · Urgent"), T("Important · Not urgent"), T("Not important · Urgent"), T("Not important · Not urgent")}
}

// taskColor marks a quadrant: red does first, the primary plans, amber
// hands off, gray waits. It is a mark on the board, never a ground.
func taskColor(q int) ui.Color { return []ui.Color{red, accentInk, yellow, faint}[max(0, min(q, 3))] }

func (a *App) showTasks() {
	a.hideUsage()
	a.tasks.Open, a.focusMode, a.tasks.focusInput = true, false, true
}
func (a *App) toggleTasks() {
	if a.tasks.Open {
		a.tasks.Open = false
	} else {
		a.showTasks()
	}
}

// No sorting, filesystem calls, or task scans on unchanged frames, including
// when the board is hidden. Each quadrant renders only its visible cards.
func (a *App) taskGroups() {
	b := &a.tasks
	if b.ready && b.count == len(a.state.Tasks) && b.query == b.Query && b.showDone == b.ShowDone && b.projects == len(a.state.Projects) && b.filter == b.Filter {
		return
	}
	if b.query != b.Query || b.filter != b.Filter || b.showDone != b.ShowDone {
		b.progressList.ScrollTo(0, ui.Start)
	}
	b.ready, b.count, b.query, b.showDone, b.projects = true, len(a.state.Tasks), b.Query, b.ShowDone, len(a.state.Projects)
	b.filter = b.Filter
	a.taskTrackingRows()
	b.remaining = 0
	for q := range b.groups {
		b.groups[q] = b.groups[q][:0]
	}
	query := strings.ToLower(strings.TrimSpace(b.Query))
	// Newest notes first, completed notes after active ones.
	for _, done := range []bool{false, true} {
		for i := len(a.state.Tasks) - 1; i >= 0; i-- {
			t := a.state.Tasks[i]
			if t.Done != done {
				continue
			}
			if !done {
				b.remaining++
			}
			if done && !b.ShowDone {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(t.Title+"\n"+t.Notes+"\n"+a.taskProjectName(t.ProjectID)), query) {
				continue
			}
			q := max(0, min(t.Quadrant, 3))
			b.groups[q] = append(b.groups[q], t)
		}
	}
	// Cards gather under their projects, in the sidebar's order, those of
	// none last; each group keeps the order above.
	rank := func(t workspace.Task) int {
		if i := slices.IndexFunc(a.state.Projects, func(p workspace.Project) bool { return p.ID == t.ProjectID }); i >= 0 {
			return i
		}
		return len(a.state.Projects)
	}
	for q := range b.groups {
		g := b.groups[q]
		slices.SortStableFunc(g, func(x, y workspace.Task) int { return rank(x) - rank(y) })
		b.rows[q] = b.rows[q][:0]
		// Headings show once a quadrant has a task with a project.
		headed := len(g) > 0 && rank(g[0]) < len(a.state.Projects)
		for i, t := range g {
			if headed && (i == 0 || rank(g[i-1]) != rank(t)) {
				b.rows[q] = append(b.rows[q], taskRow{project: a.taskProjectKey(t.ProjectID), task: -1})
			}
			b.rows[q] = append(b.rows[q], taskRow{task: i})
		}
	}
}

// taskProjectKey is the project a task's card goes under: its own while it
// is in the list, else none.
func (a *App) taskProjectKey(id string) string {
	if a.state.Project(id) != nil {
		return id
	}
	return ""
}

func (a *App) taskProjectName(id string) string {
	if p := a.state.Project(id); p != nil {
		return p.Name
	}
	return ""
}

func (a *App) tasksChanged() { a.tasks.ready, a.tasks.trackingReady = false, false; a.save() }

func (a *App) addTask(title, notes string, quadrant int, project string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	if utf8.RuneCountInString(title) > 300 || utf8.RuneCountInString(notes) > 12000 {
		a.notify(T("Keep the title under 300 characters and notes under 12000 characters"))
		return ""
	}
	id := workspace.ID()
	now := time.Now()
	a.state.Tasks = append(a.state.Tasks, workspace.Task{ID: id, Title: title, Notes: strings.TrimSpace(notes), Quadrant: max(0, min(quadrant, 3)), Created: now, Updated: now, ProjectID: a.taskProjectKey(project)})
	a.tasksChanged()
	return id
}

func (a *App) quickTask() {
	if a.addTask(a.tasks.Draft, "", a.tasks.Quadrant, a.tasks.Project) != "" {
		a.tasks.Draft = ""
		a.tasks.focusInput = true
	}
}

// completeTask marks a task done once the person confirms it: the circle
// is easily clicked on the way to the card.
func (a *App) completeTask(id string) {
	t := a.state.Task(id)
	if t == nil || t.Done || t.Merge != nil || a.taskBusy(id) {
		return
	}
	a.askWarning(Tf("Complete “%s”?", t.Title), "", T("Complete"), func() { a.setTaskDone(id, true) })
}

func (a *App) setTaskDone(id string, done bool) {
	if a.taskBusy(id) {
		return
	}
	if t := a.state.Task(id); t != nil {
		if t.Merge != nil {
			return
		}
		t.Done = done
		status := "todo"
		if done {
			status = "done"
		} else if !t.Started.IsZero() {
			status = "offline"
		}
		t.RecordStatus(status, "", time.Now())
		a.tasksChanged()
	}
}

func (a *App) moveTask(id string, quadrant int) {
	if t := a.state.Task(id); t != nil && t.Quadrant != quadrant {
		t.Quadrant = max(0, min(quadrant, 3))
		a.tasksChanged()
	}
}

func (a *App) editTask(id string, quadrant int) {
	f := taskEditor{Open: true, ID: id, Quadrant: quadrant, ProjectID: a.taskProjectKey(a.tasks.Project)}
	if t := a.state.Task(id); t != nil {
		f.Title, f.Notes, f.Quadrant, f.ProjectID = t.Title, t.Notes, t.Quadrant, a.taskProjectKey(t.ProjectID)
	}
	a.taskEdit = f
}

func (a *App) saveTask() {
	f := &a.taskEdit
	if a.taskBusy(f.ID) {
		return
	}
	if strings.TrimSpace(f.Title) == "" {
		f.Error = T("Enter a task title")
		return
	}
	if utf8.RuneCountInString(f.Title) > 300 || utf8.RuneCountInString(f.Notes) > 12000 {
		f.Error = T("Keep the title under 300 characters and notes under 12000 characters")
		return
	}
	if f.ID == "" {
		a.addTask(f.Title, f.Notes, f.Quadrant, f.ProjectID)
	} else if t := a.state.Task(f.ID); t != nil {
		t.Title, t.Notes, t.Quadrant = strings.TrimSpace(f.Title), strings.TrimSpace(f.Notes), f.Quadrant
		// A started task's worktree belongs to its project.
		if t.Worktree == "" {
			t.ProjectID = a.taskProjectKey(f.ProjectID)
		}
		t.Updated = time.Now()
		a.tasksChanged()
	}
	f.Open = false
}

func (a *App) removeTask(id string) {
	if t := a.state.Task(id); t != nil && t.Merge != nil {
		a.notify(T("Finish or abort this task's merge first"))
		return
	}
	a.ask(T("Remove this task? Its worktree and sessions stay."), func() {
		if a.taskBusy(id) {
			return
		}
		a.state.Tasks = slices.DeleteFunc(a.state.Tasks, func(t workspace.Task) bool { return t.ID == id })
		a.tasksChanged()
	})
}

func (a *App) tasksButton(c *ui.Context) {
	a.taskGroups()
	navButton(c, "tasks-button", T("Tasks"), a.tasks.Open).Children(func() {
		icon(c, "todo").Size(15, 15)
		ui.Text(c, T("Tasks")).FontSize(textLabel)
		ui.Box(c).Grow(1)
		if a.tasks.remaining > 0 {
			ui.Textf(c, "%d", a.tasks.remaining).FontSize(textSmall).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
		}
	}).OnClick(a.toggleTasks).Tooltip(shortcut("D"))
}

func (a *App) tasksView(c *ui.Context) {
	a.taskGroups()
	b := &a.tasks
	body := card(ui.Column(c.Key("task-board")).Fill().MinWidth(0).MinHeight(0), bgCenter).Padding(20, 24, 24, 24).Gap(16)
	compact := body.Bounds().W < 650
	body.Children(func() {
		ui.Row(c).Height(heightControl).Gap(10).Shrink(0).Children(func() {
			ui.Text(c, T("Tasks")).FontSize(textDisplay).FontWeight(700)
			if !compact && b.remaining > 0 {
				ui.Textf(c, "%d", b.remaining).Label(Tf("%d remaining", b.remaining)).FontSize(textTitle).TextColor(faint).
					ContentTransition(ui.ContentTransition{Numeric: true})
			}
			ui.Box(c).Grow(1)
			a.taskSearch(c, compact)
			done := toneButton(c, "task-show-done", T("Show completed"), muted, func() { icon(c, "check") })
			if b.ShowDone {
				done.Background(fillActive).TextColor(accentInk)
			}
			done.OnClick(func() {
				b.ShowDone = !b.ShowDone
				if !b.ShowDone && b.Filter == 5 {
					b.Filter = 0
				}
			})
			iconButton(c, "close-tasks", "close", T("Close tasks")).OnClick(func() { b.Open = false })
		})
		a.taskCapture(c)
		ui.Row(c.Key("task-views")).FillWidth().Height(32).Gap(12).Children(func() {
			labels := []string{T("Progress"), T("Priorities")}
			segments(c.Key("task-view"), &b.View, 2, func(i int, on bool) {
				ui.Text(c, labels[i]).FontSize(textBody).SingleLine()
			}, labels...).Label(T("Task view"))
			ui.Box(c).Grow(1)
			if b.View == 0 {
				filters := []string{T("All tasks"), T("Needs you"), T("Ready to review"), T("In progress"), T("To do"), T("Completed")}
				name := filters[b.Filter]
				dropdown(c, "task-status-filter", &name, filters).Label(T("Filter task status")).Width(160).OnChange(func() {
					b.Filter = slices.Index(filters, name)
					if b.Filter == 5 {
						b.ShowDone = true
					}
				})
			}
		})
		if b.View == 0 {
			a.taskProgressView(c)
			return
		}
		for row := range 2 {
			ui.Row(c.Key(row)).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Gap(12).Children(func() {
				for col := range 2 {
					a.taskQuadrant(c.Key(row*2+col), row*2+col)
				}
			})
		}
	})
}

// taskSearch is a field with its glass inside, the width of a few words.
func (a *App) taskSearch(c *ui.Context, compact bool) {
	b := &a.tasks
	w := float32(200)
	if compact {
		w = 150
	}
	box := ui.Row(c.Key("task-search-box")).Width(w).Height(heightControl).Padding(0, 10).Gap(6).Radius(radiusControl).
		Background(fg.Alpha(.04)).Border(1, ui.Transparent)
	if box.FocusWithin() {
		box.Border(1, accent).Background(controlFace)
	}
	box.Transition(fade).Children(func() {
		icon(c, "search").Size(14, 14).TextColor(faint)
		ui.TextInputBase(c.Key("task-search"), &b.Query).Label(T("Search tasks")).Placeholder(T("Search tasks")).Grow(1).MinWidth(0).FontSize(textBody)
		if b.Query != "" {
			toneButton(c, "clear-task-search", T("Clear"), faint, func() { icon(c, "close").Size(12, 12) }).Size(20, 20).OnClick(func() { b.Query = "" })
		}
	})
}

// taskCapture takes a task in one line: its title, and the quadrant it
// goes to, named beside the four marks that choose it.
func (a *App) taskCapture(c *ui.Context) {
	b := &a.tasks
	box := ui.Row(c.Key("task-capture")).FillWidth().Height(44).Shrink(0).Padding(0, 6, 0, 14).Gap(10).Radius(radiusSurface).
		Background(controlFace).Border(1, controlBorder)
	if box.FocusWithin() {
		box.Border(1, accent)
	} else if box.Hovered() {
		box.Border(1, controlBorderHover)
	}
	box.Transition(fade).Children(func() {
		icon(c, "plus").Size(16, 16).TextColor(faint)
		input := ui.TextInputBase(c.Key("quick-task"), &b.Draft).Label(T("New task")).Placeholder(T("Capture a task, press Enter…")).
			Grow(1).MinWidth(0).FontSize(textLabel).OnSubmit(a.quickTask)
		if b.focusInput {
			input.Focus()
			b.focusInput = false
		}
		if len(a.state.Projects) > 0 {
			a.taskProjectPicker(c, "capture-project", T("Task project"), &b.Project, false).Height(30).Width(160).Shrink(0)
		}
		names := quadrantNames()
		if box.Bounds().W > 700 {
			ui.Text(c, names[b.Quadrant]).FontSize(textSmall).TextColor(muted).SingleLine().Shrink(0)
		}
		ui.Row(c.Key("quadrant-marks")).Height(30).Padding(0, 3).Gap(2).Radius(radiusControl).Background(fg.Alpha(.04)).Children(func() {
			for q, name := range names {
				dot := ui.ButtonBase(c.Key(q)).Label(name).Tooltip(name).Size(24, 24).Center().Radius(radiusControl - 2)
				on := b.Quadrant == q
				if on {
					dot.Background(controlFace).Border(1, edge)
				} else if dot.Hovered() {
					dot.Background(fillHover)
				}
				dot.Transition(fade).Children(func() {
					mark := ui.Box(c).Size(8, 8).Radius(4).Background(taskColor(q))
					if !on {
						mark.Opacity(.55)
					}
				}).OnClick(func() { b.Quadrant = q; b.focusInput = true })
			}
		})
	})
}

func (a *App) taskQuadrant(c *ui.Context, q int) {
	color := taskColor(q)
	box := ui.Column(c).Label(Tf("Quadrant %d", q+1)).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Radius(radiusSurface).
		Background(fg.Alpha(.025)).Border(1, edge).Padding(4, 6, 6, 6).Gap(2)
	if _, over := ui.DragOver[taskDrag](box); over {
		box.Border(1, color).Background(color.Alpha(.06))
	}
	if id, dropped := ui.Drop[taskDrag](box); dropped {
		a.post(func() { a.moveTask(string(id), q) })
	}
	items, rows := a.tasks.groups[q], a.tasks.rows[q]
	box.Transition(fade).Children(func() {
		head := ui.Row(c.Key("head")).Height(heightBar).Shrink(0).Padding(0, 4, 0, 8).Gap(8)
		head.Children(func() {
			ui.Box(c).Size(3, 14).Radius(2).Background(color)
			ui.Text(c, quadrantNames()[q]).FontSize(textLabel).FontWeight(600).SingleLine().MinWidth(0)
			if len(items) > 0 {
				ui.Textf(c, "%d", len(items)).FontSize(textSmall).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
			}
			ui.Box(c).Grow(1)
			iconButton(c, "add", "plus", T("Add task here")).Size(24, 24).OnClick(func() { a.editTask("", q) })
		})
		list := &a.tasks.lists[q]
		list.Key = func(i int) any {
			if r := rows[i]; r.task >= 0 {
				return items[r.task].ID
			}
			return "project:" + rows[i].project
		}
		ui.List(c.Key("cards"), list, len(rows), func(i int) {
			if r := rows[i]; r.task >= 0 {
				a.taskCard(c.Key(items[r.task].ID), items[r.task])
			} else {
				a.taskGroupHeading(c.Key("project:"+r.project), r.project)
			}
		}).Grow(1).MinHeight(0).Gap(4).Children(func() {
			if len(items) == 0 {
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, T("No tasks")).FontSize(textBody).TextColor(faint)
				})
			}
		})
	})
}

// taskGroupHeading names the project the cards under it belong to.
func (a *App) taskGroupHeading(c *ui.Context, project string) {
	name := a.taskProjectName(project)
	if name == "" {
		name = T("No project")
	}
	ui.Row(c.Key("heading")).FillWidth().Height(24).Padding(6, 4, 0, 6).Gap(6).Children(func() {
		icon(c, "folder").Size(12, 12).TextColor(faint)
		ui.Text(c, name).FontSize(textSmall).FontWeight(600).TextColor(muted).SingleLine().MinWidth(0)
	})
}

// taskProjectPicker searches project names, choosing IDs even for duplicate names.
func (a *App) taskProjectPicker(c *ui.Context, key, label string, selected *string, required bool) ui.Element {
	ids := make([]string, 0, len(a.state.Projects)+1)
	names := make(map[string]int, len(a.state.Projects))
	labels := make(map[string]string, len(a.state.Projects)+1)
	if !required {
		ids = append(ids, "")
		labels[""] = T("No project")
	}
	for _, p := range a.state.Projects {
		names[p.Name]++
	}
	for _, p := range a.state.Projects {
		ids = append(ids, p.ID)
		labels[p.ID] = p.Name
		if names[p.Name] > 1 {
			labels[p.ID] += " · " + p.Root
		}
	}
	if a.state.Project(*selected) == nil {
		*selected = ""
	}
	return comboOf(c, key, label, selected, ids, func(id string) string { return labels[id] }, T("Choose a project"), nil)
}

type taskMatch string

func (a *App) taskCard(c *ui.Context, t workspace.Task) {
	busy := a.taskBusy(t.ID)
	row := ui.Row(c.Key("card")).FillWidth().MinHeight(40).Padding(8, 6, 8, 10).Gap(10).AlignItems(ui.Start).Radius(radiusControl).
		Background(controlFace).Border(1, edge)
	hot := row.Hovered() || row.FocusWithin() || busy
	if hot {
		row.Border(1, controlBorder)
	}
	cardMotion := ui.ElementTransition{
		Colors:       true,
		Position:     true,
		Duration:     240 * time.Millisecond,
		Ease:         ui.EaseInOut,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Match:        taskMatch(t.ID),
		Enter:        &ui.Motion{Scale: .96},
		Exit:         &ui.Motion{Scale: .96},
	}
	if c.Preferences().ReduceMotion {
		cardMotion = ui.ElementTransition{
			Colors:       true,
			Duration:     150 * time.Millisecond,
			ExitDuration: 150 * time.Millisecond,
			Enter:        &ui.Motion{},
			Exit:         &ui.Motion{},
		}
	}
	row.Transition(cardMotion).Children(func() {
		done := t.Done
		label := Tf("Complete %s", t.Title)
		if done {
			label = Tf("Restore %s", t.Title)
		}
		check := ui.CheckboxBase(c.Key("done"), &done).Label(label).Size(16, 16).Margin(2, 0, 0, 0).Radius(8).Border(1.5, faint).Center().Disabled(busy || t.Merge != nil)
		if done {
			check.Background(green).Border(1.5, green)
		} else if check.Hovered() {
			check.Border(1.5, taskColor(t.Quadrant))
		}
		check.Transition(fade).Children(func() {
			if done {
				icon(c, "check").Size(11, 11).TextColor(onAccent)
			}
		}).OnChange(func() {
			if done {
				a.completeTask(t.ID)
			} else {
				a.setTaskDone(t.ID, false)
			}
		})
		ui.ButtonBase(c.Key("title")).Label(t.Title).Grow(1).MinWidth(0).Gap(3).Column().AlignItems(ui.Start).Drag(taskDrag(t.ID)).Children(func() {
			title := ui.Text(c, t.Title).FontSize(textLabel).TextColor(fg).MaxLines(3).FillWidth()
			if t.Done {
				title.TextColor(faint).Strikethrough()
			}
			a.taskProgressMeta(c, t)
		}).OnClick(func() { a.editTask(t.ID, t.Quadrant) })
		if a.tasks.View == 0 && !t.Done {
			label := T("Start")
			if t.Status == "failed" {
				label = T("Retry")
			}
			if !t.Started.IsZero() {
				label = T("Open workspace")
			}
			if taskMergeAction(t) {
				label = T("Review & merge")
			}
			if busy {
				label = T("Starting…")
				if a.taskMergeBusy() {
					label = T("Merging…")
				}
			}
			button(c, "task-primary", label).Height(28).Shrink(0).Disabled(busy).OnClick(func() { a.taskPrimary(t.ID) })
		}
		// The actions lie over the end of the card under the pointer, so
		// that at rest the title takes the whole width.
		if !hot && a.tasks.View != 0 {
			return
		}
		actions := ui.Row(c.Key("actions")).Height(26).Padding(0, 1).Gap(1).Radius(radiusControl).Background(controlFace)
		if a.tasks.View != 0 {
			actions.Absolute().Right(5).Top(7).Border(1, edge)
		}
		actions.Children(func() {
			if !t.Done && a.tasks.View != 0 {
				label := T("Start")
				ic := "play"
				if !t.Started.IsZero() {
					label, ic = T("Open workspace"), "arrow"
				}
				if taskMergeAction(t) {
					label = T("Review & merge")
				}
				if busy {
					label = T("Starting…")
				}
				toneButton(c, "start", label, accentInk, func() { icon(c, ic).Size(13, 13) }).Size(24, 24).Disabled(busy).OnClick(func() { a.taskPrimary(t.ID) })
			}
			iconButton(c, "more", "more", Tf("Task actions: %s", t.Title)).Size(24, 24).PopoverMenuButton(func(m *ui.Menu) {
				if !t.Done && t.Started.IsZero() && m.Item(T("Start")).Disabled(busy).Chosen() {
					a.taskPrimary(t.ID)
				}
				if m.Item(T("Edit task")).Chosen() {
					a.editTask(t.ID, t.Quadrant)
				}
				if t.Worktree != "" && !t.Done && m.Item(T("Review & merge")).Disabled(busy).Chosen() {
					a.openTaskMerge(t.ID)
				}
				for q, name := range quadrantNames() {
					if m.Item(name).Disabled(q == t.Quadrant).Chosen() {
						a.moveTask(t.ID, q)
					}
				}
				m.Separator()
				if t.Worktree != "" && m.Item(T("Open workspace")).Chosen() {
					a.openTaskWorkspace(t.ID)
				}
				if m.Item(T("Remove task")).Disabled(busy).Chosen() {
					a.removeTask(t.ID)
				}
			}, menuLook(ui.PopoverMenuButtonOptions{}))
		})
	})
}

func (a *App) taskDialogs(c *ui.Context) {
	modal(c, "task-edit", &a.taskEdit.Open, 540, func() {
		f := &a.taskEdit
		title := T("Edit task")
		if f.ID != "" {
			title = T("Task details")
		}
		dialogTitle(c, title)
		ui.TextInput(c.Key("task-title"), &f.Title).Label(T("Task title")).Placeholder(T("Task title")).Height(heightControl).AutoFocus()
		ui.TextArea(c.Key("task-notes"), &f.Notes).Label(T("Task notes")).Placeholder(T("Details for the agent…")).Height(110)
		ui.Row(c.Key("task-options")).FillWidth().Gap(8).Children(func() {
			name := quadrantNames()[max(0, min(f.Quadrant, 3))]
			dropdown(c, "quadrant", &name, quadrantNames()).Label(T("Priority")).Grow(1).Basis(0).MinWidth(0).OnChange(func() { f.Quadrant = slices.Index(quadrantNames(), name) })
			if len(a.state.Projects) > 0 {
				started := false
				if t := a.state.Task(f.ID); t != nil && t.Worktree != "" {
					started = true
				}
				a.taskProjectPicker(c, "task-edit-project", T("Project"), &f.ProjectID, false).Grow(1).Basis(0).MinWidth(0).Disabled(started)
			}
		})
		if t := a.state.Task(f.ID); t != nil {
			a.taskHistoryView(c, *t)
		}
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(textBody)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			if t := a.state.Task(f.ID); t != nil && t.Worktree != "" {
				if !t.Done {
					button(c, "task-detail-merge", T("Review & merge")).Disabled(a.taskBusy(t.ID)).OnClick(func() { a.openTaskMerge(t.ID) })
				} else {
					button(c, "task-detail-workspace", T("Open workspace")).OnClick(func() { f.Open = false; a.openTaskWorkspace(t.ID) })
				}
				ui.Box(c).Grow(1)
			}
			button(c, "cancel", T("Cancel")).OnClick(func() { f.Open = false })
			primaryButton(c, "save-task", T("Save task")).OnClick(a.saveTask)
		})
	})
	a.taskStartDialog(c)
	a.taskMergeDialog(c)
}
