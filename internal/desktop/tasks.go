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
			done.OnClick(func() { b.ShowDone = !b.ShowDone })
			iconButton(c, "close-tasks", "close", T("Close tasks")).OnClick(func() { b.Open = false })
		})
		a.taskCapture(c)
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
		names := quadrantNames()
		if box.Bounds().W > 520 {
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
	items := a.tasks.groups[q]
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
		list.Key = func(i int) any { return items[i].ID }
		ui.List(c.Key("cards"), list, len(items), func(i int) { a.taskCard(c.Key(items[i].ID), items[i]) }).Grow(1).MinHeight(0).Gap(4).Children(func() {
			if len(items) == 0 {
				ui.Column(c).Fill().Center().Children(func() {
					ui.Text(c, T("No tasks")).FontSize(textBody).TextColor(faint)
				})
			}
		})
	})
}

func (a *App) taskCard(c *ui.Context, t workspace.Task) {
	busy := a.taskStart.Busy && a.taskStart.ID == t.ID
	p := a.state.Project(t.ProjectID)
	row := ui.Row(c.Key("card")).FillWidth().MinHeight(40).Padding(8, 6, 8, 10).Gap(10).AlignItems(ui.Start).Radius(radiusControl).
		Background(controlFace).Border(1, edge)
	hot := row.Hovered() || row.FocusWithin() || busy
	if hot {
		row.Border(1, controlBorder)
	}
	row.Transition(fade).Children(func() {
		done := t.Done
		label := Tf("Complete %s", t.Title)
		if done {
			label = Tf("Restore %s", t.Title)
		}
		check := ui.CheckboxBase(c.Key("done"), &done).Label(label).Size(16, 16).Margin(2, 0, 0, 0).Radius(8).Border(1.5, faint).Center().Disabled(busy)
		if done {
			check.Background(green).Border(1.5, green)
		} else if check.Hovered() {
			check.Border(1.5, taskColor(t.Quadrant))
		}
		check.Transition(fade).Children(func() {
			if done {
				icon(c, "check").Size(11, 11).TextColor(onAccent)
			}
		}).OnChange(func() { a.setTaskDone(t.ID, done) })
		ui.ButtonBase(c.Key("title")).Label(t.Title).Grow(1).MinWidth(0).Gap(3).Column().AlignItems(ui.Start).Drag(taskDrag(t.ID)).Children(func() {
			title := ui.Text(c, t.Title).FontSize(textLabel).TextColor(fg).MaxLines(3).FillWidth()
			if t.Done {
				title.TextColor(faint).Strikethrough()
			}
			if p != nil || t.Notes != "" || !t.Started.IsZero() {
				ui.Row(c.Key("meta")).Height(16).Gap(6).MinWidth(0).Children(func() {
					if !t.Started.IsZero() && !t.Done {
						ui.Box(c).Size(6, 6).Radius(3).Background(accent)
					}
					if p != nil {
						ui.Text(c, p.Name).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0)
					}
					if t.Notes != "" {
						icon(c, "list").Size(12, 12).TextColor(faint).Tooltip(T("Task notes"))
					}
				})
			}
		}).OnClick(func() { a.editTask(t.ID, t.Quadrant) })
		// The actions lie over the end of the card under the pointer, so
		// that at rest the title takes the whole width.
		if !hot {
			return
		}
		ui.Row(c.Key("actions")).Absolute().Right(5).Top(7).Height(26).Padding(0, 1).Gap(1).Radius(radiusControl).Background(controlFace).
			Border(1, edge).Children(func() {
			if !t.Done {
				label := T("Start")
				ic := "play"
				if !t.Started.IsZero() {
					label, ic = T("Open workspace"), "arrow"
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
