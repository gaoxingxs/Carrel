package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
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
	progressList     listView
	ready            bool
	count, remaining int
	projects         int
	query            string
	showDone         bool
	groups           [4][]workspace.Task
	// rows are each quadrant's cards under their projects' headings.
	rows  [4][]taskRow
	lists [4]listView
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
func taskColor(q int) s.Color { return []s.Color{red, accentInk, yellow, faint}[max(0, min(q, 3))] }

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
		b.progressList.ScrollTo(0, s.Start)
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

func (a *App) tasksButton() {
	a.taskGroups()
	modelSection(func() bool { return a.tasks.Open }, func() {
		navButton("tasks-button", T("Tasks"), a.tasks.Open).Children(func() {
			icon("todo").Style(s.Width(15), s.Height(15))
			ui.Text(T("Tasks")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}))
			ui.Box().Style(s.Grow(1))
			modelShow(
				func() bool {
					return a.tasks.remaining > 0
				}, func() {
					ui.Text(modelValue(func() string { return fmt.Sprint(a.tasks.remaining) })).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					})).ContentTransition(ui.ContentTransition{Numeric: true})
				})
		}).OnClick(modelAction(a.toggleTasks)).Tooltip(shortcut("D"))
	})
}

func (a *App) tasksView() {
	a.taskGroups()
	b := &a.tasks
	body := card(ui.Column().Key("task-board").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)), &bgCenter).Style(s.Padding(20, 24, 24, 24), s.Gap(16))
	size := body.Size()
	compact := func() bool { return size.Get().Width < 650 }
	modelValueRemaining := modelValue(func() int { return b.remaining })
	body.Children(func() {
		ui.Row().Style(s.Height(heightControl), s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.Text(T("Tasks")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textDisplay)
			}), s.FontWeight(700))
			ui.Show(func() bool { return !compact() && modelValueRemaining.Get() > 0 }, func() {
				ui.Text(modelValue(func() string { return fmt.Sprint(b.remaining) })).Label(modelValue(func() string { return Tf("%d remaining", b.remaining) })).Style(themeStyle(func() s.Attr {
					return s.FontSize(textTitle)
				}), themeStyle(func() s.Attr {
					return s.TextColor(faint)
				})).
					ContentTransition(ui.ContentTransition{Numeric: true})
			})
			ui.Box().Style(s.Grow(1))
			a.taskSearch(compact)
			done := toneButton("task-show-done", T("Show completed"), muted, func() { icon("check") })
			done.Style(styleWhen(func() bool { return b.ShowDone }, func() s.Attr { return s.Of(s.Background(fillActive), s.TextColor(accentInk)) }))
			done.OnClick(modelAction(func() {
				b.ShowDone = !b.ShowDone
				if !b.ShowDone && b.Filter == 5 {
					b.Filter = 0
				}
			}))
			iconButton("close-tasks", "close", T("Close tasks")).OnClick(modelAction(func() { b.Open = false }))
		})
		a.taskCapture()
		ui.Row().Key("task-views").Style(s.Width(s.Fill), s.Height(32), s.Gap(12)).Children(func() {
			labels := []string{T("Progress"), T("Priorities")}
			segments(&b.View, 2, func(i int, on bool) {
				ui.Text(labels[i]).Style(themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), s.SingleLine(true))
			}, labels...).Label(T("Task view"))
			ui.Box().Style(s.Grow(1))
			modelShow(func() bool { return b.View == 0 }, func() {
				filters := []string{T("All tasks"), T("Needs you"), T("Ready to review"), T("In progress"), T("To do"), T("Completed")}
				name := filters[b.Filter]
				dropdown("task-status-filter", &name, filters).Label(T("Filter task status")).Style(s.Width(160)).OnChange(modelAction(func() {
					b.Filter = slices.Index(filters, name)
					if b.Filter == 5 {
						b.ShowDone = true
					}
				}))
			})
		})
		modelSection(func() int { return b.View }, func() {
			if b.View == 0 {
				a.taskProgressView()
				return
			}
			for row := range 2 {
				ui.Row().Key(row).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Stretch), s.Gap(12)).Children(func() {
					for col := range 2 {
						a.taskQuadrant(row*2 + col)
					}
				})
			}
		})
	})
}

// taskSearch is a field with its glass inside, the width of a few words.
func (a *App) taskSearch(compact func() bool) {
	b := &a.tasks
	w := func() float32 {
		if compact() {
			return 150
		}
		return 200
	}
	box := ui.Row().Key("task-search-box").Style(s.Width(w), s.Height(heightControl), s.Padding(0, 10), s.Gap(6), s.Radius(radiusControl), themeStyle(func() s.Attr {
		return s.Background(fg.Alpha(.04))
	}), s.BorderWidth(1), s.BorderColor(s.Transparent))
	box.Style(themeStyle(func() s.
		Attr {
		return s.FocusWithin(

			s.BorderWidth(1), s.BorderColor(accent), s.Background(controlFace))
	}))

	box.Style(fade).Children(func() {
		icon("search").Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}))

		ui.TextInputBase(bindField(&b.Query)).Placeholder(T("Search tasks")).Key("task-search").Label(T("Search tasks")).Style(s.Grow(1), s.MinWidth(0), themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}))
		modelShow(func() bool { return b.Query != "" }, func() {
			toneButton("clear-task-search", T("Clear"), faint, func() { icon("close").Style(s.Width(12), s.Height(12)) }).Style(s.Width(20), s.Height(20)).OnClick(modelAction(func() { b.Query = "" }))
		})
	})
}

// taskCapture takes a task in one line: its title, and the quadrant it
// goes to, named beside the four marks that choose it.
func (a *App) taskCapture() {
	b := &a.tasks
	box := ui.Row().Key("task-capture").Style(s.Width(s.Fill), s.Height(44), s.NoShrink(true), s.Padding(0, 6, 0, 14), s.Gap(10), s.Radius(radiusSurface), themeStyle(func() s.Attr {
		return s.Background(controlFace)
	}), s.BorderWidth(1), themeStyle(func() s.Attr {
		return s.BorderColor(controlBorder)
	}))
	size := box.Size()
	box.Style(themeStyle(func() s.Attr {
		return s.Of(s.Hover(s.BorderColor(controlBorderHover)), s.FocusWithin(s.BorderColor(accent)))
	}))

	box.Style(fade).Children(func() {
		icon("plus").Style(s.Width(16), s.Height(16), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}))

		input := ui.TextInputBase(bindField(&b.Draft)).Placeholder(T("Capture a task, press Enter…")).
			OnSubmit(modelAction(a.quickTask)).Key("quick-task").Label(T("New task")).
			Style(s.Grow(1), s.MinWidth(0), themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}))
		ui.Watch(modelValue(func() bool { return b.focusInput }).Get, func(focus, _ bool) {
			if focus {
				input.Focus()
				b.focusInput = false
				currentModel().schedule()
			}
		})
		modelShow(func() bool { return len(a.state.Projects) > 0 }, func() {
			a.taskProjectPicker("capture-project", T("Task project"), &b.Project, false).Style(s.Height(30), s.Width(160), s.NoShrink(true))
		})
		names := quadrantNames()
		ui.Show(func() bool { return size.Get().Width > 700 }, func() {
			ui.Text(modelValue(func() string { return names[b.Quadrant] })).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.SingleLine(true), s.NoShrink(true))
		})
		ui.Row().Key("quadrant-marks").Style(s.Height(30), s.Padding(0, 3), s.Gap(2), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(fg.Alpha(.04))
		})).Children(func() {
			for q, name := range names {
				dot := ui.ButtonBase().Key(q).Label(name).Tooltip(name).Style(s.Width(24), s.Height(24), s.Align(s.Center), s.Justify(s.Center), s.Radius(radiusControl-2))
				dot.Style(themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover)) }), styleWhen(func() bool { return b.Quadrant == q }, func() s.Attr { return s.Of(s.Background(controlFace), s.BorderWidth(1), s.BorderColor(edge)) }))

				dot.Style(fade).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), themeStyle(func() s.Attr { return s.Background(taskColor(q)) }), s.Opacity(modelValue(func() float32 {
						if b.Quadrant == q {
							return 1
						}
						return .55
					})))
				}).OnClick(modelAction(func() { b.Quadrant = q; b.focusInput = true }))
			}
		})
	})
}

func (a *App) taskQuadrant(q int) {
	box := ui.Column().Label(Tf("Quadrant %d", q+1)).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Radius(radiusSurface), themeStyle(func() s.Attr {
		return s.Background(fg.Alpha(.025))
	}), s.BorderWidth(1), themeStyle(func() s.Attr {
		return s.BorderColor(edge)
	}), s.Padding(4, 6, 6, 6), s.Gap(2))
	over := ui.NewSignal(false)
	box.OnDragOver(func(_ taskDrag, on bool) { over.Set(on) })
	box.OnDrop(func(id taskDrag, _ ui.Point) { a.post(func() { a.moveTask(string(id), q) }) })
	box.Style(themeStyle(func() s.Attr {
		color := taskColor(q)
		if over.Get() {
			return s.Of(s.BorderColor(color), s.Background(color.Alpha(.06)))
		}
		return s.Of(s.BorderColor(edge), s.Background(fg.Alpha(.025)))
	}))

	box.Style(fade).Children(func() {
		head := ui.Row().Key("head").Style(s.Height(heightBar), s.NoShrink(true), s.Padding(0, 4, 0, 8), s.Gap(8))
		head.Children(func() {
			ui.Box().Style(s.Width(3), s.Height(14), s.Radius(2), themeStyle(func() s.Attr { return s.Background(taskColor(q)) }))
			ui.Text(quadrantNames()[q]).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0))
			modelShow(func() bool { return len(a.tasks.groups[q]) > 0 }, func() {
				ui.Text(modelValue(func() string { return fmt.Sprint(len(a.tasks.groups[q])) })).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(faint)
				})).ContentTransition(ui.ContentTransition{Numeric: true})
			})
			ui.Box().Style(s.Grow(1))
			iconButton("add", "plus", T("Add task here")).Style(s.Width(24), s.Height(24)).OnClick(modelAction(func() { a.editTask("", q) }))
		})
		list := &a.tasks.lists[q]
		list.Key = func(i int) any {
			if r := a.tasks.rows[q][i]; r.task >= 0 {
				return a.tasks.groups[q][r.task].ID
			}
			return "project:" + a.tasks.rows[q][i].project
		}
		list.Item = func(i int) any {
			row := a.tasks.rows[q][i]
			if row.task >= 0 {
				return a.tasks.groups[q][row.task]
			}
			return row
		}
		indexedList(list, func() int {
			return len(a.tasks.rows[q])
		}, func(i int) {
			if r := a.tasks.rows[q][i]; r.task >= 0 {
				a.taskCard(a.tasks.groups[q][r.task])
			} else {
				a.taskGroupHeading(r.project)
			}
		}).Key("cards").
			Style(s.Grow(1), s.MinHeight(0), s.Gap(4)).Children(func() {
			modelShow(func() bool { return len(a.tasks.groups[q]) == 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(T("No tasks")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}))
				})
			})
		})
	})
}

// taskGroupHeading names the project the cards under it belong to.
func (a *App) taskGroupHeading(project string) {
	name := a.taskProjectName(project)
	if name == "" {
		name = T("No project")
	}
	ui.Row().Key("heading").Style(s.Width(s.Fill), s.Height(24), s.Padding(6, 4, 0, 6), s.Gap(6)).Children(func() {
		icon("folder").Style(s.Width(12), s.Height(12), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}))
		ui.Text(name).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), s.FontWeight(600), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}), s.SingleLine(true), s.MinWidth(0))
	})
}

// taskProjectPicker searches project names, choosing IDs even for duplicate names.
func (a *App) taskProjectPicker(key, label string, selected *string, required bool) ui.Element {
	ids := func() []string {
		values := make([]string, 0, len(a.state.Projects)+1)
		if !required {
			values = append(values, "")
		}
		for _, p := range a.state.Projects {
			values = append(values, p.ID)
		}
		return values
	}
	name := func(id string) string {
		if id == "" {
			if required {
				return ""
			}
			return T("No project")
		}
		p := a.state.Project(id)
		if p == nil {
			return ""
		}
		for _, other := range a.state.Projects {
			if other.ID != id && other.Name == p.Name {
				return p.Name + " · " + p.Root
			}
		}
		return p.Name
	}
	return comboOfSource(key, label, selected, ids, name, T("Choose a project"), nil)
}

type taskMatch string

func (a *App) taskCard(t workspace.Task) {
	c := ui.Current()
	busy := a.taskBusy(t.ID)
	row := ui.Row().Key("card").Style(s.Width(s.Fill), s.MinHeight(40), s.Padding(8, 6, 8, 10), s.Gap(10), s.Align(s.Start), s.Radius(radiusControl), themeStyle(func() s.Attr {
		return s.Background(controlFace)
	}), s.BorderWidth(1), themeStyle(func() s.Attr {
		return s.BorderColor(edge)
	}))

	hovered := hoverSignal(row)
	hot := func() bool { return hovered.Get() || row.FocusWithin() || busy }
	row.Style(themeStyle(func() s.Attr {
		return s.Hover(s.BorderColor(controlBorder))
	}), themeStyle(func() s.Attr {
		return s.FocusWithin(s.BorderColor(controlBorder))
	}))
	if busy {
		row.Style(s.BorderWidth(1), themeStyle(func() s.Attr {
			return s.BorderColor(controlBorder)
		}))
	}
	cardMotion := s.Of(s.Enter(s.Opacity(0), s.Scale(.96)), s.Exit(s.Opacity(0), s.Scale(.96)), ui.Animate(&ui.Transition{Colors: true,
		Position: true,

		ExitDuration: 150 * time.Millisecond,
		ExitEase:     ui.EaseInOut,
		Match:        taskMatch(t.ID), Animation: ui.Animation{Duration: 240 * time.Millisecond,
			Ease: ui.EaseInOut}, Opacity: true, Pose: true}))

	if ui.Untrack(c.Preferences).ReduceMotion {
		cardMotion = s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Colors: true,

			ExitDuration: 150 * time.Millisecond, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}))

	}
	row.Style(cardMotion).Children(func() {
		done := t.Done
		checked := ui.NewSignal(done)
		label := Tf("Complete %s", t.Title)
		if done {
			label = Tf("Restore %s", t.Title)
		}
		check := ui.CheckboxBase(checked).Key("done").Label(label).Style(s.Width(16), s.Height(16), s.Margin(2, 0, 0, 0), s.Radius(8), s.BorderWidth(1.5), themeStyle(func() s.Attr {
			return s.BorderColor(faint)
		}), s.Align(s.Center), s.Justify(s.Center)).Disabled(busy || t.Merge != nil)
		if done {
			check.Style(themeStyle(func() s.Attr {
				return s.Background(green)
			})).Style(s.BorderWidth(1.5), themeStyle(func() s.Attr {
				return s.BorderColor(green)
			}))
		} else {
			check.Style(s.Hover(s.
				BorderWidth(1.5), s.BorderColor(taskColor(t.Quadrant))))
		}

		check.Style(fade).Children(func() {
			if done {
				icon("check").Style(s.Width(11), s.Height(11), themeStyle(func() s.Attr {
					return s.TextColor(onAccent)
				}))
			}
		}).OnChange(modelAction(func() {
			if checked.Peek() {
				checked.Set(t.Done)
				a.completeTask(t.ID)
			} else {
				a.setTaskDone(t.ID, false)
			}
		}))
		ui.ButtonBase().Key("title").Label(t.Title).Style(s.Grow(1), s.MinWidth(0), s.Gap(3), s.Direction(s.Vertical), s.Align(s.Start)).Drag(taskDrag(t.ID)).Children(func() {
			title := ui.Text(t.Title).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}), themeStyle(func() s.Attr {
				return s.TextColor(fg)
			}), s.MaxLines(3), s.Width(s.Fill))
			if t.Done {
				title.Style(themeStyle(func() s.Attr {
					return s.TextColor(faint)
				})).Style(s.Strikethrough(true))
			}
			a.taskProgressMeta(t)
		}).OnClick(modelAction(func() { a.editTask(t.ID, t.Quadrant) }))
		modelShow(func() bool {
			return a.tasks.View == 0 && !t.Done
		}, func() {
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
			button("task-primary", label).Style(s.Height(28), s.NoShrink(true)).Disabled(busy).OnClick(modelAction(func() { a.taskPrimary(t.ID) }))
		})
		// The actions lie over the end of the card under the pointer, so
		// that at rest the title takes the whole width.

		actions := ui.Row().Key("actions").Style(s.Height(26), s.Padding(0, 1), s.Gap(1), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(controlFace)
		}))
		actions.Style(s.Opacity(func() float32 {
			if hot() || a.tasks.View == 0 {
				return 1
			}
			return 0
		})).IgnoreInput(func() bool { return !hot() && a.tasks.View != 0 })

		if a.tasks.View != 0 {
			actions.Style(s.Position(s.Absolute)).Style(s.Right(5)).Style(s.Top(7)).Style(s.BorderWidth(1), themeStyle(func() s.Attr {
				return s.BorderColor(edge)
			}))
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
				toneButton("start", label, accentInk, func() { icon(ic).Style(s.Width(13), s.Height(13)) }).Style(s.Width(24), s.Height(24)).Disabled(busy).OnClick(modelAction(func() { a.taskPrimary(t.ID) }))
			}
			iconButton("more", "more", Tf("Task actions: %s", t.Title)).Style(s.Width(24), s.Height(24)).PopoverMenuButton(func(m *ui.Menu) {
				if !t.Done && t.Started.IsZero() {
					m.Item(T("Start")).Disabled(busy).OnClick(modelAction(func() {
						a.taskPrimary(t.ID)
					}))
				}
				m.Item(T("Edit task")).OnClick(modelAction(func() {
					a.editTask(t.ID, t.Quadrant)
				}))
				if t.Worktree != "" && !t.Done {
					m.Item(T("Review & merge")).Disabled(busy).OnClick(modelAction(func() {
						a.openTaskMerge(t.ID)
					}))
				}
				for q, name := range quadrantNames() {
					m.Item(name).Disabled(q == t.Quadrant).OnClick(modelAction(func() {
						a.moveTask(t.ID, q)
					}))
				}
				m.Separator()
				if t.Worktree != "" {
					m.Item(T("Open workspace")).OnClick(modelAction(func() {
						a.openTaskWorkspace(t.ID)
					}))
				}
				m.Item(T("Remove task")).Disabled(busy).OnClick(modelAction(func() {
					a.removeTask(t.ID)
				}))
			}, menuLook(ui.PopoverMenuButtonOptions{}))
		})
	})
}

func (a *App) taskDialogs() {
	modal("task-edit", &a.taskEdit.Open, 540, func() {
		f := &a.taskEdit
		title := T("Edit task")
		if f.ID != "" {
			title = T("Task details")
		}
		dialogTitle(title)
		ui.TextInput(bindField(&f.Title)).Placeholder(T("Task title")).Key("task-title").Label(T("Task title")).Style(s.Height(heightControl)).AutoFocus()
		ui.TextArea(bindField(&f.Notes)).Placeholder(T("Details for the agent…")).Key("task-notes").Label(T("Task notes")).Style(s.Height(110))
		ui.Row().Key("task-options").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			name := quadrantNames()[max(0, min(f.Quadrant, 3))]
			dropdown("quadrant", &name, quadrantNames()).Label(T("Priority")).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).OnChange(modelAction(func() { f.Quadrant = slices.Index(quadrantNames(), name) }))
			if len(a.state.Projects) > 0 {
				started := false
				if t := a.state.Task(f.ID); t != nil && t.Worktree != "" {
					started = true
				}
				a.taskProjectPicker("task-edit-project", T("Project"), &f.ProjectID, false).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Disabled(started)
			}
		})
		if t := a.state.Task(f.ID); t != nil {
			a.taskHistoryView(*t)
		}
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() s.Attr {
					return s.TextColor(red)
				}), themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}))
			})
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			if t := a.state.Task(f.ID); t != nil && t.Worktree != "" {
				if !t.Done {
					button("task-detail-merge", T("Review & merge")).Disabled(modelValue(func() bool {
						return a.taskBusy(t.ID)
					})).OnClick(modelAction(func() { a.openTaskMerge(t.ID) }))
				} else {
					button("task-detail-workspace", T("Open workspace")).OnClick(modelAction(func() { f.Open = false; a.openTaskWorkspace(t.ID) }))
				}
				ui.Box().Style(s.Grow(1))
			}
			button("cancel", T("Cancel")).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("save-task", T("Save task")).OnClick(modelAction(a.saveTask))
		})
	})
	a.taskStartDialog()
	a.taskMergeDialog()
}
