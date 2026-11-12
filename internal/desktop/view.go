package desktop

import (
	"slices"
	"strings"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	a.drain()
	a.releaseDocuments()
	a.markSeen()
	a.followTheme(c)
	c.SetTheme(a.theme)
	a.shortcuts(c)
	a.autoSave()
	if a.toast {
		a.toast = false
		c.Toast(a.message)
	}
	ui.Column(c.Key("app")).Fill().Background(bg).Children(func() {
		a.titleBar(c)
		// The panes lie as cards on the ground, the dividers between them
		// unseen until the pointer finds them.
		ui.Themed(c.Key("body"), a.gapTheme()).Background(ui.Transparent).Grow(1).MinHeight(0).Padding(0, gutter, gutter, gutter).Children(func() {
			if a.focusMode {
				a.pane(c, "center-pane", 0, 0, func() { a.center(c) })
				return
			}
			left := a.state.SidebarWidth
			right := a.state.CenterPercent
			ui.Split(c.Key("workspace-split"), &a.state.SidebarWidth, func() {
				a.pane(c, "sidebar-pane", 0, seam, func() { a.sidebar(c) })
			}, func() {
				if a.showRight {
					ui.SplitPercent(c.Key("inspector-split"), &a.state.CenterPercent, func() {
						a.pane(c, "center-pane", seam, seam, func() { a.center(c) })
					}, func() {
						a.pane(c, "inspector-pane", seam, 0, func() { a.inspector(c) })
					}).Fill().SplitReset(70)
				} else {
					a.pane(c, "center-pane", seam, 0, func() { a.center(c) })
				}
			}).Fill().SplitReset(252)
			if left != a.state.SidebarWidth || right != a.state.CenterPercent {
				a.save()
			}
		})
	})
	a.dialogs(c)
}

// titleBarHeight is the title bar's, which the window's own buttons fill:
// as high as the bar, their glyphs line up with its buttons.
const titleBarHeight = 40

// gutter is the ground around the cards; between them, seam on either
// side of the divider, which is a DIP wide.
const gutter, seam = 6, 2

// gapTheme is the window's theme with the dividers between panes unseen,
// also hovered or dragged: the resize cursor shows where they are.
func (a *App) gapTheme() *ui.Theme {
	if a.gaps == nil || a.gapsFor != a.theme {
		t := *a.theme
		t.Border, t.Accent = ui.Transparent, ui.Transparent
		a.gaps, a.gapsFor = &t, a.theme
	}
	return a.gaps
}

// pane holds a card in a split, with the window's theme again, a seam from
// each divider beside it.
func (a *App) pane(c *ui.Context, key string, left, right float32, fn func()) {
	ui.Themed(c.Key(key), a.theme).Background(ui.Transparent).Fill().Padding(0, right, 0, left).Children(fn)
}

// card is a panel lying on the ground: rounded, edged with a translucent
// hairline, its content kept clear of the corners.
func card(e ui.Element, ground ui.Color) ui.Element {
	return e.Background(ground).Radius(cardRadius).Border(1, edge).Padding(cardInset)
}

// The corners of the cards, and how far their content keeps from the edge
// to stay inside them.
const cardRadius, cardInset = 9, 3

// titleBar: the project's tabs on the left, the window's toggles on the
// right; the room between drags the window.
func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row(c.Key("titlebar")).Height(max(bar.Height, titleBarHeight)).Shrink(0).Padding(0, bar.Right+8, 0, bar.Left+gutter+6).Gap(2).Background(bg).DragWindow().Children(func() {
		icon(c, "logo").Size(18, 18).TextColor(accent).Margin(0, 10, 0, 0)
		ui.ScrollHorizontal(c.Key("tabs")).Shrink(1).MinWidth(0).Height(titleBarHeight).Children(func() {
			ui.Row(c).Height(titleBarHeight).Gap(2).Children(func() { a.tabs(c) })
		})
		if a.state.Project(a.state.ActiveProject) != nil {
			iconButton(c, "new", "plus", T("New terminal")+" · "+shortcut("T")).OnClick(a.createTerminal)
			iconButton(c, "agent", "spark", T("Start agent…")).OnClick(a.newSessionForm)
		}
		ui.Box(c).Grow(1).MinWidth(24)
		if n := a.attentionCount(); n > 0 {
			label := Tf("%d need you", n)
			e := ui.ButtonBase(c.Key("attention")).Label(label).Tooltip(T("Next")+" · "+shortcut("J")).Height(24).Padding(0, 9, 0, 3).Gap(3).Radius(12).Margin(0, 6, 0, 0).Background(yellow.Alpha(.14))
			appear(c, e, ui.Pose{Scale: .85, Fade: 1})
			e.Children(func() {
				activityMark(c, markPulsing, yellow, 7)
				ui.Text(c, label).FontSize(11).TextColor(yellow).ContentTransition(ui.ContentTransition{Numeric: true})
			}).OnClick(a.nextAttention)
		}
		if list := a.chosenOpeners(); len(list) > 0 && a.state.Project(a.state.ActiveProject) != nil {
			a.openButton(c, list)
		}
		iconButton(c, "search", "search", T("Command palette")+" · "+map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac]).OnClick(a.openPalette)
		if a.live[a.state.ActiveSession] != nil {
			iconButton(c, "split", "split", T("Split")+" · "+shortcut("\\")).OnClick(a.toggleSplit)
		}
		iconButton(c, "focus", "focus", T("Focus mode")+" · "+shortcut("B")).OnClick(func() { a.focusMode = !a.focusMode })
		iconButton(c, "right", "panel", T("Show or hide the file panel")).OnClick(func() { a.showRight = !a.showRight })
		iconButton(c, "settings", "settings", T("Settings")+" · "+cmdShortcut(",")).OnClick(a.openSettings)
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

func (a *App) sidebar(c *ui.Context) {
	card(ui.Column(c.Key("sidebar")).Fill(), bgSide).Children(func() {
		ui.Row(c).Height(42).Shrink(0).Padding(0, 4, 0, 6).Gap(4).Children(func() {
			field := ui.Row(c.Key("filter")).Height(28).Grow(1).MinWidth(0).Padding(0, 8).Gap(7).Radius(7).Background(fg.Alpha(.04)).Border(1, border.Alpha(0))
			if field.FocusWithin() {
				field.Background(bgCenter).Border(1, accent)
			}
			field.Transition(fade).Children(func() {
				icon(c, "search").Size(14, 14).TextColor(faint)
				ui.TextInputBase(c.Key("session-filter"), &a.search).Placeholder(T("Search")).Label(T("Search projects and sessions")).Grow(1).FontSize(12)
				if a.search != "" {
					iconButton(c, "clear-filter", "close", T("Clear")).Size(20, 20).OnClick(func() { a.search = "" })
				}
			})
			iconButton(c, "add-project", "plus", T("Add project")).OnClick(func() { a.editProject("") })
		})
		rows := a.sidebarRows()
		a.sideList.Key = func(i int) any {
			r := rows[i]
			if r.Project != nil {
				return "p-" + r.Project.ID
			}
			if r.Session != nil {
				return "s-" + r.Session.ID
			}
			if r.Of != nil {
				return "more-" + r.Of.ID
			}
			return i
		}
		ui.List(c.Key("projects"), &a.sideList, len(rows), func(i int) {
			r := rows[i]
			if r.Project != nil {
				a.projectHeader(c, *r.Project, r.Count, i > 0)
			} else if r.Session != nil {
				a.sessionRow(c, *r.Session)
			} else if r.Of != nil {
				a.moreRow(c, r)
			} else {
				ui.Text(c, T("No sessions")).FontSize(11).TextColor(faint).Padding(6, 30)
			}
		}).Grow(1).Padding(0, 4, 6, 4).Gap(1).Children(func() {
			if len(rows) == 0 && a.search != "" {
				ui.Text(c, T("No matching projects or sessions")).FontSize(12).TextColor(muted).Padding(14, 8)
			}
		})
	})
}

type sidebarRow struct {
	Project *workspace.Project
	Session *workspace.Session
	Count   int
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
	_, l := a.sessionTerminal(s.ID)
	return l != nil && l.Running
}

// sidebarRows lists projects and their sessions, most recent first. It runs
// every frame, so it reuses its buffers and points into the state.
func (a *App) sidebarRows() []sidebarRow {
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
	rows := a.rows[:0]
	for i := range a.state.Projects {
		p := &a.state.Projects[i]
		all := query == "" || strings.Contains(strings.ToLower(p.Name), query)
		header := len(rows)
		rows = append(rows, sidebarRow{Project: p})
		count, hidden := 0, 0
		// A search lists every match.
		fold := query == "" && !a.showAll[p.ID]
		for _, j := range order {
			s := &sessions[j]
			if s.ProjectID != p.ID || (!all && !strings.Contains(strings.ToLower(s.Name+" "+s.Agent), query)) {
				continue
			}
			count++
			if a.collapsed[p.ID] {
				continue
			}
			if fold && count > sessionsShown && !a.keepShown(s) {
				hidden++
				continue
			}
			rows = append(rows, sidebarRow{Session: s})
		}
		if count == 0 && !all {
			rows = rows[:header]
			continue
		}
		rows[header].Count = count
		switch {
		case a.collapsed[p.ID]:
		case count == 0:
			rows = append(rows, sidebarRow{})
		case hidden > 0:
			rows = append(rows, sidebarRow{More: hidden, Of: p})
		case query == "" && a.showAll[p.ID] && count > sessionsShown:
			rows = append(rows, sidebarRow{Less: true, Of: p})
		}
	}
	a.rows = rows
	return rows
}

// moreRow unfolds a project's older sessions, or folds them again.
func (a *App) moreRow(c *ui.Context, r sidebarRow) {
	id := r.Of.ID
	label := Tf("Show more · %d", r.More)
	if r.Less {
		label = T("Show less")
	}
	e := ui.ButtonBase(c.Key("more-"+id)).Label(label).Height(26).Padding(0, 10).Radius(6).TextColor(faint).Background(hover.Alpha(0))
	if e.Hovered() {
		e.Background(hover).TextColor(muted)
	}
	e.Transition(fade).Children(func() {
		ui.Text(c, label).FontSize(11).ContentTransition(ui.ContentTransition{Numeric: true})
	}).OnClick(func() { a.showAll[id] = !r.Less })
}

// projectDrag is a project dragged by its header to another place in the
// list.
type projectDrag string

func (a *App) projectHeader(c *ui.Context, p workspace.Project, count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 8
	}
	row := ui.Row(c.Key(p.ID)).Height(30).Margin(top, 0, 0, 0).Gap(2)
	if from, ok := ui.Drop[projectDrag](row); ok {
		// The rows built point into the projects: they move as the next
		// build starts.
		a.post(func() { a.moveProject(string(from), p.ID) })
	}
	// Where a project dragged over the header would go: above it when it
	// comes from below, else below it.
	mark := 0
	if from, ok := ui.DragOver[projectDrag](row); ok && string(from) != p.ID {
		mark = 1
		if a.projectIndex(string(from)) < a.projectIndex(p.ID) {
			mark = 2
		}
	}
	row.Children(func() {
		active := p.ID == a.state.ActiveProject
		e := ui.ButtonBase(c.Key("project")).Label(Tf("Project %s", p.Name)).Height(30).Grow(1).MinWidth(0).Padding(0, 6).Gap(6).Radius(6).Background(hover.Alpha(0)).TextColor(muted)
		e.Drag(projectDrag(p.ID))
		if active {
			e.TextColor(fg)
		}
		if e.Hovered() {
			e.Background(hover).TextColor(fg)
		}
		if e.Dragging() {
			row.Opacity(.4)
		}
		e.Transition(fade).Children(func() {
			ic := icon(c, "chevron").Size(12, 12).TextColor(faint)
			turn := float32(90)
			if a.collapsed[p.ID] {
				turn = 0
			}
			ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
			ui.Text(c, p.Name).SingleLine().Grow(1).FontSize(12).FontWeight(600)
			if a.collapsed[p.ID] {
				a.projectActivity(c, p.ID)
				if count > 0 {
					ui.Textf(c, "%d", count).FontSize(10).TextColor(faint)
				}
			}
		})
		e.OnClick(func() {
			if p.ID == a.state.ActiveProject {
				a.collapsed[p.ID] = !a.collapsed[p.ID]
			} else {
				a.collapsed[p.ID] = false
				a.selectProject(p.ID)
			}
		})
		e.ContextMenu(func(m *ui.Menu) {
			if files := fileManager(); m.Item(openLabel(files)).Chosen() {
				a.openProjectIn(p, files)
			}
			m.Separator()
			if m.Item(T("Edit project")).Chosen() {
				a.editProject(p.ID)
			}
			if m.Item(T("Remove project")).Chosen() {
				a.removeProject(p.ID)
			}
		})
		if row.Hovered() && mark == 0 {
			iconButton(c, "new-in-project", "plus", Tf("New terminal in %s", p.Name)).Size(24, 24).OnClick(func() {
				if p.ID != a.state.ActiveProject {
					a.selectProject(p.ID)
				}
				a.createTerminal()
			})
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

// projectActivity shows, on a folded project, what its agents are doing:
// those waiting on the person first, plainly, else those at work.
func (a *App) projectActivity(c *ui.Context, projectID string) {
	working, waiting := 0, 0
	for id, l := range a.live {
		if !l.Running {
			continue
		}
		if t := a.terminalInfo(id); t == nil || t.ProjectID != projectID {
			continue
		}
		switch {
		case l.Status.waits():
			waiting++
		case l.Status.State == "working":
			working++
		}
	}
	switch {
	case waiting > 0:
		label := Tf("%d waiting", waiting)
		ui.Row(c.Key("waiting")).Role(ui.RoleStatus).Label(label).Height(20).Padding(0, 7, 0, 1).Gap(1).Radius(10).Background(yellow.Alpha(.16)).Shrink(0).Tooltip(label).Children(func() {
			activityMark(c, markPulsing, yellow, 6)
			ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(yellow).SingleLine().ContentTransition(ui.ContentTransition{Numeric: true})
		})
	case working > 0:
		label := Tf("%d working", working)
		ui.Row(c.Key("working")).Role(ui.RoleStatus).Label(label).Height(20).Gap(1).Shrink(0).Tooltip(label).Children(func() {
			activityMark(c, markTurning, accent, 7)
			if working > 1 {
				ui.Textf(c, "%d", working).FontSize(10).TextColor(accent).ContentTransition(ui.ContentTransition{Numeric: true})
			}
		})
	}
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
	a.state.Projects = slices.Insert(slices.Delete(a.state.Projects, i, i+1), j, p)
	a.save()
}

func (a *App) sessionRow(c *ui.Context, s workspace.Session) {
	e := ui.ButtonBase(c.Key(s.ID)).Label(Tf("Session %s", s.Name)).Height(30).Padding(0, 4, 0, 6).Radius(6).Gap(8).Background(hover.Alpha(0))
	_, l := a.sessionTerminal(s.ID)
	running := l != nil && l.Running
	waits := running && l.Status.waits()
	switch {
	case waits && e.Hovered():
		e.Background(yellow.Alpha(.18))
	case waits:
		// A conversation waiting on the person stands out from the list.
		e.Background(yellow.Alpha(.11))
	case a.sessionSelected(s.ID):
		e.Background(selected)
	case e.Hovered():
		e.Background(hover)
	}
	e.Transition(fade).Children(func() {
		agentIcon(c, s.Agent, 20)
		ui.Text(c, s.Name).SingleLine().FontSize(12).Grow(1).MinWidth(0)
		// The agent's state when it works or needs the person, else when
		// it last worked.
		if running {
			if col, ok := l.Status.color(); ok {
				e.Tooltip(l.Status.describe())
				if l.Status.needsYou() {
					weight := 400
					if waits {
						weight = 600
					}
					ui.Text(c, shortStatus(l.Status)).FontSize(10).FontWeight(weight).TextColor(col).SingleLine().Shrink(0)
				}
				statusDot(c, l.Status, 7)
				return
			}
		}
		ui.Text(c, humanTime(s.Updated)).FontSize(10).TextColor(faint).SingleLine().Shrink(0).Margin(0, 4, 0, 0)
		if running {
			ui.Box(c).Size(5, 5).Radius(3).Background(green.Alpha(.8)).Shrink(0).Margin(0, 4, 0, 0).Tooltip(T("Running"))
		}
	})
	e.OnClick(func() { a.selectSession(s.ID) })
	e.ContextMenu(func(m *ui.Menu) {
		_, running := a.sessionTerminal(s.ID)
		if s.Baseline != "" && m.Item(T("Review changes")).Chosen() {
			a.reviewChanges(s.ID)
		}
		if m.Item(T("Rename")).Chosen() {
			a.renameID = s.ID
			a.renameText = s.Name
			a.renameOpen = true
		}
		if m.Item(T("Stop process")).Disabled(running == nil || !running.Running).Chosen() {
			a.ask(T("Stop this session's process? Its terminal history is kept."), func() { a.closeSession(s.ID) })
		}
		if m.Item(resumeLabel(s)).Disabled(running != nil && running.Running).Chosen() {
			a.restartSession(s.ID)
		}
		m.Separator()
		if m.Item(T("Remove from list")).Chosen() {
			a.askRemoveSession(s.ID)
		}
	})
}

func (a *App) center(c *ui.Context) {
	card(ui.Column(c.Key("center")).Fill().MinWidth(0).MinHeight(0), bgCenter).Children(func() {
		s := a.terminalInfo(a.state.ActiveSession)
		ui.Box(c.Key("stage")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			page := ui.Column(c.Key(a.stageKey(s))).Absolute().Fill().MinWidth(0).MinHeight(0)
			move := ui.ElementTransition{Duration: 140 * time.Millisecond, Position: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}}
			if a.preview != nil && a.preview.Changes != nil {
				// A diff leaves at once: MyGo 0.8.3 paints the copy that
				// fades out with a divider that asks its expired element.
				move.Exit = nil
			}
			page.Transition(move).Children(func() { a.stage(c, s) })
		})
	})
}

// stageKey names what the center shows, so that changing it crossfades.
func (a *App) stageKey(s *workspace.Session) string {
	switch {
	case a.preview != nil:
		return "preview:" + a.preview.Title
	case s == nil:
		return "welcome"
	}
	return "terminal"
}

func (a *App) stage(c *ui.Context, s *workspace.Session) {
	if a.preview != nil {
		a.previewView(c)
		return
	}
	if s == nil {
		a.welcome(c)
		return
	}
	if l := a.live[s.ID]; l != nil {
		if id, beside := a.besideTerminal(); beside != nil {
			front := func() {
				ui.Column(c.Key("front")).Fill().MinWidth(0).MinHeight(0).Children(func() { a.terminalPane(c, s.ID, l, true) })
			}
			ui.SplitPercent(c.Key("terminal-split"), &a.splitPercent, front, func() { a.besidePane(c, id, beside) }).Grow(1).MinHeight(0).SplitReset(50)
		} else {
			a.terminalPane(c, s.ID, l, true)
		}
		return
	}
	ui.Column(c).Grow(1).Center().Gap(14).Children(func() {
		agentIcon(c, s.Agent, 44)
		text := T("This session is not running")
		if s.ExternalID != "" {
			text = T("An agent conversation on this computer")
		}
		ui.Text(c, text).TextColor(muted).Margin(4, 0, 0, 0)
		ui.PrimaryButton(c, resumeLabel(*s)).Height(34).PaddingX(18).OnClick(func() { a.restartSession(s.ID) })
	})
}

func (a *App) welcome(c *ui.Context) {
	col := ui.Column(c.Key("welcome")).Grow(1).FillWidth().Center().Gap(16)
	appear(c, col, ui.Pose{Y: 10, Fade: 1})
	col.Children(func() {
		ui.Box(c).Size(60, 60).Radius(16).Gradient(accent.Alpha(.22), accent.Alpha(.06), 135).Border(1, accent.Alpha(.25)).Center().Children(func() {
			icon(c, "logo").Size(30, 30).TextColor(accent)
		})
		ui.Text(c, T("Every agent in its place.")).FontSize(22).FontWeight(700).Margin(8, 0, 10, 0)
		a.setupCard(c)
		if a.state.Project(a.state.ActiveProject) != nil {
			ui.PrimaryButton(c, T("Open terminal")).Height(36).PaddingX(22).Margin(6, 0, 0, 0).OnClick(a.createTerminal)
		}
		ui.Row(c).Gap(22).Margin(18, 0, 0, 0).Children(func() {
			hint := func(keys, text string) {
				ui.Row(c).Gap(7).Children(func() {
					kbd(c, keys)
					ui.Text(c, text).FontSize(11).TextColor(faint)
				})
			}
			hint(shortcut("T"), T("New terminal"))
			hint(map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac], T("Command palette"))
			hint(shortcut("B"), T("Focus mode"))
		})
	})
}

func (a *App) previewView(c *ui.Context) {
	p := a.preview
	if p.Doc != nil {
		a.documentView(c, p)
		return
	}
	ui.Row(c).Height(36).Shrink(0).Padding(0, 8, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		icon(c, "file").Size(14, 14).TextColor(muted)
		ui.Text(c, p.Title).FontSize(12).SingleLine().Grow(1)
		iconButton(c, "preview-close", "close", T("Back to terminal")).OnClick(a.closePreview)
	})
	ui.List(c.Key("preview-"+p.Title), nil, len(p.Lines), func(i int) {
		ui.Row(c).Height(21).Padding(0, 16).Children(func() {
			ui.Text(c, p.Lines[i]).SingleLine().Font(a.monoFont()).FontSize(12)
		})
	}).Grow(1).RowWidth(1400).Padding(8, 0)
}
