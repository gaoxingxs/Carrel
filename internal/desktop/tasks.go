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
	ready                      bool
	count, remaining           int
	query                      string
	showDone                   bool
	groups                     [4][]workspace.Task
	lists                      [4]ui.ListState
}

type taskEditor struct {
	Open                    bool
	ID, Title, Notes, Error string
	Quadrant                int
}

type taskDrag string

func quadrantNames() []string {
	return []string{T("Important · Urgent"), T("Important · Not urgent"), T("Not important · Urgent"), T("Not important · Not urgent")}
}

func taskColor(q int) ui.Color { return []ui.Color{red, green, yellow, accent}[max(0, min(q, 3))] }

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
	if b.ready && b.count == len(a.state.Tasks) && b.query == b.Query && b.showDone == b.ShowDone {
		return
	}
	b.ready, b.count, b.query, b.showDone = true, len(a.state.Tasks), b.Query, b.ShowDone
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
			if query != "" && !strings.Contains(strings.ToLower(t.Title+"\n"+t.Notes), query) {
				continue
			}
			q := max(0, min(t.Quadrant, 3))
			b.groups[q] = append(b.groups[q], t)
		}
	}
}

func (a *App) tasksChanged() { a.tasks.ready = false; a.save() }

func (a *App) addTask(title, notes string, quadrant int) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	if utf8.RuneCountInString(title) > 300 || utf8.RuneCountInString(notes) > 12000 {
		a.notify(T("Keep the title under 300 characters and notes under 12000 characters"))
		return ""
	}
	id := workspace.ID()
	a.state.Tasks = append(a.state.Tasks, workspace.Task{ID: id, Title: title, Notes: strings.TrimSpace(notes), Quadrant: max(0, min(quadrant, 3)), Created: time.Now()})
	a.tasksChanged()
	return id
}

func (a *App) quickTask() {
	if a.addTask(a.tasks.Draft, "", a.tasks.Quadrant) != "" {
		a.tasks.Draft = ""
		a.tasks.focusInput = true
	}
}

func (a *App) setTaskDone(id string, done bool) {
	if a.taskStart.Busy && a.taskStart.ID == id {
		return
	}
	if t := a.state.Task(id); t != nil {
		t.Done = done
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
	f := taskEditor{Open: true, ID: id, Quadrant: quadrant}
	if t := a.state.Task(id); t != nil {
		f.Title, f.Notes, f.Quadrant = t.Title, t.Notes, t.Quadrant
	}
	a.taskEdit = f
}

func (a *App) saveTask() {
	f := &a.taskEdit
	if strings.TrimSpace(f.Title) == "" {
		f.Error = T("Enter a task title")
		return
	}
	if utf8.RuneCountInString(f.Title) > 300 || utf8.RuneCountInString(f.Notes) > 12000 {
		f.Error = T("Keep the title under 300 characters and notes under 12000 characters")
		return
	}
	if f.ID == "" {
		a.addTask(f.Title, f.Notes, f.Quadrant)
	} else if t := a.state.Task(f.ID); t != nil {
		t.Title, t.Notes, t.Quadrant = strings.TrimSpace(f.Title), strings.TrimSpace(f.Notes), f.Quadrant
		a.tasksChanged()
	}
	f.Open = false
}

func (a *App) removeTask(id string) {
	a.ask(T("Remove this task? Its worktree and sessions stay."), func() {
		if a.taskStart.Busy && a.taskStart.ID == id {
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
	body := card(ui.Column(c.Key("task-board")).Fill().MinWidth(0).MinHeight(0), bgCenter).Padding(20).Gap(12)
	compact := body.Bounds().W < 650
	body.Children(func() {
		ui.Row(c).Gap(12).Shrink(0).Children(func() {
			ui.Text(c, T("Tasks")).FontSize(textDisplay).FontWeight(700)
			if !compact {
				ui.Text(c, Tf("%d remaining", b.remaining)).FontSize(textBody).TextColor(muted)
			}
			ui.Box(c).Grow(1)
			ui.TextInput(c.Key("task-search"), &b.Query).Label(T("Search tasks")).Placeholder(T("Search tasks")).Width(160).Height(heightControl)
			ui.Checkbox(c.Key("task-show-done"), &b.ShowDone, T("Show completed")).FontSize(textBody)
			iconButton(c, "close-tasks", "close", T("Close tasks")).OnClick(func() { b.Open = false })
		})
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			input := ui.TextInput(c.Key("quick-task"), &b.Draft).Label(T("New task")).Placeholder(T("Capture a task, press Enter…")).Height(heightControl).Grow(1).OnSubmit(a.quickTask)
			if b.focusInput {
				input.Focus()
				b.focusInput = false
			}
			for q, name := range quadrantNames() {
				dot := ui.ButtonBase(c.Key(q)).Label(name).Tooltip(name).Size(28, 28).Center().Radius(14)
				if b.Quadrant == q {
					dot.Border(2, taskColor(q))
				}
				dot.Children(func() { ui.Box(c).Size(12, 12).Radius(6).Background(taskColor(q)) }).OnClick(func() { b.Quadrant = q })
			}
			iconButton(c, "add-task", "plus", T("Add task")).Size(36, 36).Background(primary.step(3)).TextColor(accentInk).Disabled(strings.TrimSpace(b.Draft) == "").OnClick(a.quickTask)
		})
		for row := range 2 {
			ui.Row(c.Key(row)).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Gap(12).Children(func() {
				for col := range 2 {
					a.taskQuadrant(c.Key(row*2+col), row*2+col)
				}
			})
		}
	})
}

func (a *App) taskQuadrant(c *ui.Context, q int) {
	color := taskColor(q)
	box := ui.Column(c).Label(Tf("Quadrant %d", q+1)).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Radius(radiusSurface).Background(color.Alpha(.07)).Border(1, color.Alpha(.15)).Padding(10).Gap(8)
	if _, over := ui.DragOver[taskDrag](box); over {
		box.Border(2, color)
	}
	if id, dropped := ui.Drop[taskDrag](box); dropped {
		a.post(func() { a.moveTask(string(id), q) })
	}
	items := a.tasks.groups[q]
	box.Children(func() {
		ui.Row(c).Height(26).Shrink(0).Gap(8).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(color)
			ui.Text(c, quadrantNames()[q]).FontSize(textBody).FontWeight(600).SingleLine().Grow(1)
			ui.Textf(c, "%d", len(items)).FontSize(textSmall).TextColor(muted)
			iconButton(c, "add", "plus", T("Add task here")).Size(24, 24).OnClick(func() { a.editTask("", q) })
		})
		list := &a.tasks.lists[q]
		list.Key = func(i int) any { return items[i].ID }
		ui.List(c.Key("cards"), list, len(items), func(i int) { a.taskCard(c.Key(items[i].ID), items[i]) }).Grow(1).MinHeight(0).Gap(8).Children(func() {
			if len(items) == 0 {
				ui.Text(c, T("No tasks")).FontSize(textBody).TextColor(faint).Padding(18, 8)
			}
		})
	})
}

func (a *App) taskCard(c *ui.Context, t workspace.Task) {
	busy := a.taskStart.Busy && a.taskStart.ID == t.ID
	ui.Column(c.Key("card")).Height(94).FillWidth().Radius(radiusControl).Background(bgCenter).Border(1, border).Padding(9, 10).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Grow(1).MinHeight(0).Children(func() {
			done := t.Done
			label := Tf("Complete %s", t.Title)
			if done {
				label = Tf("Restore %s", t.Title)
			}
			ui.CheckboxBase(c.Key("done"), &done).Label(label).Size(18, 18).Radius(9).Border(1.5, muted).Center().Disabled(busy).Children(func() {
				if done {
					icon(c, "check").Size(13, 13).TextColor(green)
				}
			}).OnChange(func() { a.setTaskDone(t.ID, done) })
			title := ui.ButtonBase(c.Key("title")).Label(t.Title).Grow(1).MinWidth(0).Justify(ui.Start).Tooltip(t.Title).Drag(taskDrag(t.ID))
			title.Children(func() {
				tone := fg
				if t.Done {
					tone = faint
				}
				ui.Text(c, t.Title).FontSize(textLabel).TextColor(tone).MaxLines(2)
			}).OnClick(func() { a.editTask(t.ID, t.Quadrant) })
		})
		ui.Row(c).Height(24).Shrink(0).Gap(6).Children(func() {
			if p := a.state.Project(t.ProjectID); p != nil {
				ui.Text(c, p.Name).FontSize(textSmall).TextColor(muted).SingleLine().Grow(1)
			} else {
				ui.Box(c).Grow(1)
			}
			if !t.Done {
				label := T("Start")
				if !t.Started.IsZero() {
					label = T("Open workspace")
				}
				if busy {
					label = T("Starting…")
				}
				button(c, "start", label).Height(heightSmall).FontSize(textSmall).Disabled(busy).OnClick(func() { a.taskPrimary(t.ID) })
			}
			iconButton(c, "more", "more", Tf("Task actions: %s", t.Title)).Size(26, 24).PopoverMenuButton(func(m *ui.Menu) {
				if m.Item(T("Edit task")).Chosen() {
					a.editTask(t.ID, t.Quadrant)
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
			})
		})
	})
}

func (a *App) taskDialogs(c *ui.Context) {
	modal(c, "task-edit", &a.taskEdit.Open, 540, func() {
		f := &a.taskEdit
		dialogTitle(c, T("Edit task"))
		ui.TextInput(c.Key("task-title"), &f.Title).Label(T("Task title")).Placeholder(T("Task title")).Height(heightControl).AutoFocus()
		ui.TextArea(c.Key("task-notes"), &f.Notes).Label(T("Task notes")).Placeholder(T("Details for the agent…")).Height(170)
		name := quadrantNames()[max(0, min(f.Quadrant, 3))]
		dropdown(c, "quadrant", &name, quadrantNames()).Label(T("Priority")).OnChange(func() { f.Quadrant = slices.Index(quadrantNames(), name) })
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(textBody)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { f.Open = false })
			primaryButton(c, "save-task", T("Save task")).OnClick(a.saveTask)
		})
	})
	a.taskStartDialog(c)
}
