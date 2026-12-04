package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	a.drainUpdates()
	a.rebuildFrameIndexes()
	defer a.clearFrameIndexes()
	a.syncChatViews()
	a.syncDeviceConversation()
	a.syncSearch()
	a.releaseDocuments()
	a.syncTaskTracking()
	a.markSeen()
	a.syncAgentActivities()
	a.followTheme(c)
	a.syncPhone()
	c.SetTheme(a.theme)
	a.shortcuts(c)
	a.autoSave()
	if a.toast {
		a.toast = false
		c.Toast(a.message)
	}
	ui.Column(c.Key("app")).Fill().Background(bg).Children(func() {
		a.titleBar(c)
		// The panes lie as cards on the ground, spaced by SplitGap without
		// drawing 1 DIP divider lines.
		ui.Box(c.Key("body")).Grow(1).MinHeight(0).Padding(0, gutter, gutter, gutter).Children(func() {
			if a.focusMode {
				ui.Column(c.Key("focus")).Fill().Transition(paneEnter).Children(func() {
					if v := a.deviceView(); v != nil {
						a.deviceCenter(c, v)
					} else if a.usage.Open {
						a.usageView(c)
					} else if a.tasks.Open {
						a.tasksView(c)
					} else {
						a.center(c)
					}
				})
				return
			}
			left := a.state.SidebarWidth
			right := a.state.CenterPercent
			ui.Split(c.Key("workspace-split"), &a.state.SidebarWidth, func() {
				a.sidebar(c)
			}, func() {
				if v := a.deviceView(); v != nil {
					a.deviceCenter(c, v)
				} else if a.usage.Open {
					ui.Column(c.Key("usage-in")).Fill().Transition(paneEnter).Children(func() { a.usageView(c) })
				} else if a.tasks.Open {
					ui.Column(c.Key("tasks-in")).Fill().Transition(paneEnter).Children(func() { a.tasksView(c) })
				} else {
					a.centerAndInspector(c)
				}
			}).Fill().SplitGap(paneGap).SplitReset(252)
			if left != a.state.SidebarWidth || right != a.state.CenterPercent {
				a.save()
			}
		})
	})
	a.dialogs(c)
	if a.devices.selected == "" {
		a.lightboxView(c)
	}
}

// panelSlide is how the inspector comes and goes.
var panelSlide = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}

// centerAndInspector: the center, and the inspector beside it when shown.
// The inspector slides in and out over the center, which keeps one width
// while it does: a terminal resized every frame would have its program
// draw itself again each time. The split comes back once it is open.
func (a *App) centerAndInspector(c *ui.Context) {
	host := ui.Box(c.Key("center-host")).Fill()
	t := min(1, max(0, host.AnimateTo("inspector", openness(a.showRight), panelSlide)))
	host.Children(func() {
		switch {
		case a.showRight && t >= .999:
			ui.SplitPercent(c.Key("inspector-split"), &a.state.CenterPercent, func() {
				a.center(c)
			}, func() {
				a.inspector(c)
			}).Fill().SplitGap(paneGap).SplitReset(70)
		case !a.showRight && t <= .001:
			a.center(c)
		default:
			a.center(c)
			// As wide as the split will give it, held by its left edge, so
			// that it moves in whole rather than unfolding.
			w := host.Bounds().W * (100 - a.state.CenterPercent) / 100
			ui.Box(c.Key("inspector-slide")).Absolute().Top(0).Bottom(0).Right(0).Width(w * t).ClipX().IgnoreInput(!a.showRight).Children(func() {
				ui.Box(c.Key("inspector-pane")).Absolute().Top(0).Bottom(0).Left(0).Width(w).Background(bg).Padding(0, 0, 0, paneGap).Children(func() {
					a.inspector(c)
				})
			})
		}
	})
}

// titleBarHeight is the title bar's, which the window's own buttons fill:
// as high as the bar, their glyphs line up with its buttons.
const titleBarHeight = 42

// gutter is the ground around the cards; paneGap is the open space between
// split panes where the unseen resize handle sits.
const gutter, paneGap = 8, 7

// card is a panel lying on the ground: rounded, edged with a translucent
// hairline, its content kept clear of the corners.
func card(e ui.Element, ground ui.Color) ui.Element {
	e.Background(ground).Radius(cardRadius).Border(1, edge).Padding(cardInset, 0)
	if !dark {
		e.Shadow(0, 2, 10, -2, ui.RGBA(15, 23, 42, .065))
	} else {
		e.Shadow(0, 4, 16, -4, ui.RGBA(0, 0, 0, .34))
	}
	return e
}

// flat is a pane lying on the ground itself, as Lody's sidebar: no face,
// no edge, its content as far in as a card's.
func flat(e ui.Element) ui.Element {
	return e.Background(ui.Transparent).Padding(cardInset, 0)
}

// The corners of the cards, and how far their content keeps from the edge
// to stay inside them.
const cardRadius, cardInset = radiusSurface, 3

// titleBar: the project's tabs on the left, the window's toggles on the
// right; the room between drags the window.
func (a *App) titleBar(c *ui.Context) {
	if v := a.deviceView(); v != nil {
		a.deviceTitle(c, v)
		return
	}
	bar := c.TitleBar()
	// The mark lines up with the sidebar's content under it: the search
	// field's edge, a card's hairline, inset and padding in from the ground.
	left := bar.Left + gutter + 1 + cardInset + 6
	ui.Row(c.Key("titlebar")).Height(max(bar.Height, titleBarHeight)).Shrink(0).Padding(0, bar.Right+8, 0, left).Gap(2).AlignItems(ui.Center).Background(bg).DragWindow().Children(func() {
		ui.Image(c, carrelMark).Size(18, 18).Shrink(0).Margin(0, 10, 0, 0)
		ui.ScrollHorizontal(c.Key("tabs")).Shrink(1).MinWidth(0).Height(titleBarHeight).Children(func() {
			ui.Row(c).Height(titleBarHeight).Gap(2).Children(func() { a.tabs(c) })
		})
		if a.sessionProject(a.state.ActiveProject) != nil {
			iconButton(c, "new", "plus", T("New terminal")+" · "+shortcut("T")).OnClick(a.createTerminal)
			iconButton(c, "agent", "spark", T("Start agent…")).OnClick(a.newSessionForm)
		}
		ui.Box(c).Grow(1).MinWidth(24)
		if n := a.attentionCount(); n > 0 {
			label := Tf("%d need you", n)
			e := ui.ButtonBase(c.Key("attention")).Label(label).Tooltip(T("Next")+" · "+shortcut("J")).Height(24).Padding(0, 10, 0, 2).Gap(3).Radius(12).Margin(0, 6, 0, 0).
				Background(fillHover).Border(1, edge).TextColor(fg)
			if e.Pressed() {
				e.Background(fillPressed)
			} else if e.Hovered() {
				e.Background(fillSelected).Border(1, fg.Alpha(.14))
			}
			appear(c, e, ui.Pose{Scale: .85, Fade: 1})
			e.Transition(fade).Children(func() {
				activityMark(c, markPulsing, lamp, 8)
				ui.Text(c, label).FontSize(textSmall).FontWeight(500).ContentTransition(ui.ContentTransition{Numeric: true})
			}).OnClick(a.nextAttention)
		}
		a.dailyButton(c)
		if list := a.chosenOpeners(); len(list) > 0 && a.state.Project(a.state.ActiveProject) != nil {
			a.openButton(c, list)
		}
		iconButton(c, "search", "search", T("Command palette")+" · "+map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac]).OnClick(a.openPalette)
		ui.Box(c).Size(1, 14).Background(edge).Margin(0, 4).Shrink(0)
		if a.live[a.state.ActiveSession] != nil {
			iconButton(c, "split", "split", T("Split")+" · "+shortcut("\\")).OnClick(a.toggleSplit)
		}
		iconButton(c, "focus", "focus", T("Focus mode")+" · "+shortcut("B")).OnClick(func() { a.focusMode = !a.focusMode })
		iconButton(c, "right", "panel", T("Show or hide the file panel")).OnClick(func() { a.showRight = !a.showRight })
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
	row    sidebarRow
	key    string
	spaced bool
}

func (a *App) sidebar(c *ui.Context) {
	// Nothing under the foot: the window's gutter is its margin.
	flat(ui.Column(c.Key("sidebar")).Fill()).Padding(cardInset, 0, 0, 0).Children(func() {
		ui.Column(c.Key("sidebar-nav")).Shrink(0).Padding(6, 6, 4, 6).Gap(2).Children(func() {
			a.devicePicker(c)
			if a.deviceView() != nil {
				return
			}
			a.newChatButton(c)
			a.searchEntry(c)
			a.tasksButton(c)
		})
		if v := a.deviceView(); v != nil {
			a.deviceSidebar(c, v)
			return
		}
		if strings.TrimSpace(a.search) != "" {
			a.sidebarSearchResults(c)
			a.sidebarFoot(c)
			return
		}
		a.runningAgentsSection(c)
		a.generalChatsSection(c)
		a.projectsHeading(c)
		rows := a.sidebarRows()
		if cap(a.sideItems) < len(rows) {
			a.sideItems = make([]sidebarItem, len(rows))
		} else {
			a.sideItems = a.sideItems[:len(rows)]
		}
		items := a.sideItems
		parent := ""
		for i, r := range rows {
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
			items[i] = sidebarItem{r, id, i > 0}
		}
		front := a.frontSession()
		foldingList(c, "projects:"+a.search, &a.sideList, items, func(it sidebarItem) any { return it.key }, func(it sidebarItem) float32 {
			switch {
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
			r := it.row
			if r.Group != nil {
				a.groupHeader(c, *r.Group, r.Count, it.spaced)
			} else if r.Ungrouped {
				a.ungroupedHeader(c, r.Count, it.spaced)
			} else if r.Project != nil {
				a.projectHeader(c, *r.Project, r.Count, it.spaced, front)
			} else if r.Checkout != nil {
				a.checkoutHeader(c, r.Checkout, r.Count)
			} else if r.Session != nil {
				a.sessionRow(c, *r.Session, r.Nth, r.Depth)
			} else if r.Of != nil {
				a.moreRow(c, r)
			} else {
				ui.Text(c, T("No sessions")).FontSize(textSmall).TextColor(faint).Padding(6, 0, 6, float32(sessionIndent+8+r.Depth*sessionIndent))
			}
		}).Grow(1).Padding(0, 4, 6, 4).Gap(1).Children(func() {
			if len(rows) == 0 && a.search != "" {
				ui.Text(c, T("No matching projects or sessions")).FontSize(textBody).TextColor(muted).Padding(14, 8)
			}
		})
		a.sidebarFoot(c)
	})
}

// navButton is one of the sidebar's places: a mark and its name, lit while
// it is open.
func navButton(c *ui.Context, key, label string, active bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(heightRow).Shrink(0).Justify(ui.Start).Padding(0, 9).Gap(8).Radius(radiusControl).TextColor(muted).Border(1, border.Alpha(0))
	if active {
		b.Background(fillActive).TextColor(accentInk)
	} else if b.Hovered() {
		b.Background(fillHover).TextColor(fg)
	}
	return b.Transition(fade)
}

// searchEntry is a button until it is chosen, then the field that filters
// projects and sessions, in the same place.
func (a *App) searchEntry(c *ui.Context) {
	label := T("Search projects and conversations")
	if !a.searchOpen && a.search == "" {
		navButton(c, "filter-button", label, false).Children(func() {
			icon(c, "search").Size(15, 15)
			ui.Text(c, T("Search")).FontSize(textLabel)
		}).OnClick(func() { a.searchOpen, a.searchFocus = true, true })
		return
	}
	field := ui.Row(c.Key("filter")).Height(heightRow).Shrink(0).Padding(0, 4, 0, 9).Gap(8).Radius(radiusControl).Background(controlFace).Border(1, controlBorder)
	if field.FocusWithin() {
		field.Border(1, accent)
		a.searchFocused = true
	} else if a.searchFocused && a.search == "" {
		a.searchOpen, a.searchFocused = false, false
	}
	field.Transition(fade).Children(func() {
		icon(c, "search").Size(15, 15).TextColor(muted)
		input := ui.TextInputBase(c.Key("session-filter"), &a.search).Placeholder(T("Search")).Label(label).Grow(1).FontSize(textLabel).OnTextKey(a.sidebarSearchKey)
		if a.searchFocus {
			input.Focus()
			a.searchFocus = false
		}
		if a.search != "" {
			iconButton(c, "clear-filter", "close", T("Clear")).Size(22, 22).OnClick(func() { a.search = "" })
		}
	})
}

// sidebarFoot keeps what is visited now and then under a rule at the foot
// of the sidebar, its buttons as far under the rule as the window's edge is
// under them: the gutter.
func (a *App) sidebarFoot(c *ui.Context) {
	paneBar(c, "sidebar-foot").Height(1+gutter+heightRow).Padding(gutter, 6, 0, 6).Children(func() {
		iconButton(c, "settings", "settings", T("Settings")+" · "+cmdShortcut(",")).OnClick(a.openSettings)
		a.keysButton(c)
		a.usageButton(c)
	})
}

// projectsHeading names the list of projects, with what acts on all of
// them: unfolding or folding every one, and adding another.
func (a *App) projectsHeading(c *ui.Context) {
	row := ui.Row(c.Key("projects-heading")).Height(heightRow).Shrink(0).Padding(0, 6, 0, 14).Gap(2)
	row.Children(func() {
		ui.Text(c, T("Projects")).FontSize(textBody).FontWeight(600).TextColor(muted).SingleLine()
		if n := len(a.state.Projects); n > 0 {
			ui.Box(c).Height(16).Padding(0, 5).Radius(8).Background(fg.Alpha(.06)).Center().Margin(0, 0, 0, 4).Children(func() {
				ui.Textf(c, "%d", n).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
			})
		}
		ui.Box(c).Grow(1)
		// Quiet until the pointer is over the heading.
		tone := faint
		if row.Hovered() {
			tone = muted
		}
		if len(a.state.Projects) > 0 {
			name, label := "unfold", T("Expand all")
			if a.anyOpen() {
				name, label = "fold", T("Collapse all")
			}
			toneButton(c, "fold-all", label, tone, func() {
				icon(c, name).Size(14, 14).ContentTransition(ui.ContentTransition{})
			}).Size(24, 24).OnClick(func() { a.foldAll(name == "fold") })
		}
		toneButton(c, "add-group", T("New group"), tone, func() { icon(c, "folder-plus").Size(14, 14) }).Size(24, 24).OnClick(func() { a.openGroupForm("") })
		toneButton(c, "add-project", T("Add project"), tone, func() { icon(c, "plus").Size(14, 14) }).Size(24, 24).OnClick(func() { a.editProject("") })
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
		// A live shell belongs to the terminal tabs. Older snapshots (or a
		// restored stopped shell) remain durable for remote access, but must
		// not appear as another conversation while the shell is running.
		if s := &sessions[j]; s.Origin == "terminal" && s.Agent == "Shell" {
			if l := a.live[s.ID]; l != nil && l.Running && !l.History && (l.SessionID == "" || l.SessionID == s.ID) {
				continue
			}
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
func (a *App) moreRow(c *ui.Context, r sidebarRow) {
	id := r.Of.ID
	if r.Scope != nil {
		id = r.Scope.MoreKey
	}
	label := Tf("Show more · %d", r.More)
	if r.Less {
		label = T("Show less")
	}
	indent := float32(r.Depth * sessionIndent)
	ui.Row(c.Key("more-row-"+id)).Padding(0, 0, 0, sessionIndent+indent).Children(func() {
		ui.Box(c.Key("guide")).Absolute().Left(guideX + indent).Top(-1).Bottom(13).Width(1).Background(fg.Alpha(.08)).IgnoreInput(true)
		e := ui.ButtonBase(c.Key("more-"+id)).Label(label).Height(heightSmall).Padding(0, 8).Radius(radiusControl).TextColor(faint).Background(fillHover.Alpha(0))
		if e.Hovered() {
			e.Background(fillHover).TextColor(muted)
		}
		e.Transition(fade).Children(func() {
			ui.Text(c, label).FontSize(textSmall).ContentTransition(ui.ContentTransition{Numeric: true})
		}).OnClick(func() { a.showAll[id] = !r.Less })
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

func (a *App) projectHeader(c *ui.Context, p workspace.Project, count int, spaced bool, front *workspace.Session) {
	top := float32(0)
	if spaced {
		top = projectSpacing
	}
	// The row is lit as a whole: the button that adds a terminal lies in it.
	row := ui.Row(c.Key(p.ID)).Height(projectHeight).Margin(top, 0, 0, 0).Padding(0, 2, 0, 0).Radius(radiusControl).Background(fillHover.Alpha(0))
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
	active := p.ID == a.state.ActiveProject
	// One selection in the sidebar: the project only when the session in
	// front is not listed under it.
	listed := len(a.checkoutGroups[p.ID]) > 0 || front != nil && front.ProjectID == p.ID
	if active && (!a.open[p.ID] || !listed) {
		row.Background(fillSelected)
	}
	if row.Hovered() {
		row.Background(fillHover)
	}
	row.Transition(fade).Children(func() {
		e := ui.ButtonBase(c.Key("project")).Label(Tf("Project %s", p.Name)).Height(projectHeight).Grow(1).MinWidth(0).Padding(0, 6).Gap(6).TextColor(muted)
		e.Drag(projectDrag(p.ID))
		if active || row.Hovered() {
			e.TextColor(fg)
		}
		if e.Dragging() {
			row.Opacity(.4)
		}
		e.Transition(fade).Children(func() {
			// The chevron only folds: the rest of the header selects.
			fold := Tf("Collapse %s", p.Name)
			turn := float32(90)
			if !a.open[p.ID] {
				fold, turn = Tf("Expand %s", p.Name), 0
			}
			chevron := ui.ButtonBase(c.Key("fold")).Label(fold).Size(18, 18).Margin(0, -3, 0, -3).Center().Radius(radiusSmall).TextColor(faint).Background(fillHover.Alpha(0))
			if chevron.Hovered() {
				chevron.TextColor(fg)
			}
			chevron.Children(func() {
				ic := icon(c, "chevron").Size(12, 12)
				ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
			}).OnClick(func() { a.toggleOpen(p.ID) })
			ui.Text(c, p.Name).SingleLine().Shrink(1).MinWidth(32).FontSize(textBody).FontWeight(600).Tooltip(p.Name)
			a.projectBranch(c, p)
			ui.Box(c).Grow(1)
			if !a.open[p.ID] {
				a.projectActivity(c, p.ID)
			}
		})
		e.OnClick(func() {
			if p.ID != a.state.ActiveProject {
				a.selectProject(p.ID)
			}
		})
		contextMenu(e, func(m *ui.Menu) {
			if m.Item(T("Worktrees")).Icon(menuIcon("branch")).Chosen() {
				a.selectProject(p.ID)
				a.openWorktrees()
			}
			if files := fileManager(); m.Item(openLabel(files)).Icon(menuIcon("folder")).Chosen() {
				a.openProjectIn(p, files)
			}
			a.groupMenuItems(m, p)
			m.Separator()
			if m.Item(T("Edit project")).Icon(menuIcon("settings")).Chosen() {
				a.editProject(p.ID)
			}
			if m.Item(T("Remove project")).Icon(menuIcon("trash")).Chosen() {
				a.removeProject(p.ID)
			}
		})
		// One slot at the end: the sessions folded away, or under the
		// pointer the button that adds one.
		if addKey := "new-in-project-" + p.ID; (row.Hovered() || a.addMenuShown(addKey)) && mark == 0 {
			a.addButton(c, addKey, p.Name, 24, func() bool {
				if p.ID != a.state.ActiveProject {
					a.selectProject(p.ID)
				}
				return a.state.ActiveProject == p.ID
			})
		} else {
			ui.Box(c.Key("new-in-project-space")).Size(24, 24).Center().Children(func() {
				if !a.open[p.ID] && count > 0 {
					ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
				}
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
func (a *App) projectActivity(c *ui.Context, projectID string) {
	activityMarks(c, a.activity[projectID])
}

// activityMarks shows what folded agents are doing, as projectActivity.
func activityMarks(c *ui.Context, n activity) {
	waiting, working := n.waiting, n.working
	ended := func(key string, count int, col ui.Color, label string) {
		if count == 0 {
			return
		}
		ui.Row(c.Key(key)).Role(ui.RoleStatus).Label(label).Height(20).Shrink(0).Tooltip(label).Children(func() {
			appear(c, activityMark(c, markStill, col, 6), ui.Pose{Scale: .4, Fade: 1})
			if count > 1 {
				ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
			}
		})
	}
	switch {
	case waiting > 0:
		label := Tf("%d waiting", waiting)
		ui.Row(c.Key("waiting")).Role(ui.RoleStatus).Label(label).Height(20).Gap(1).Shrink(0).Tooltip(label).Children(func() {
			activityMark(c, markPulsing, lamp, 7)
			ui.Text(c, label).FontSize(textMicro).FontWeight(600).TextColor(fg).SingleLine().ContentTransition(ui.ContentTransition{Numeric: true})
		})
	case working > 0:
		label := Tf("%d working", working)
		ui.Row(c.Key("working")).Role(ui.RoleStatus).Label(label).Height(20).Gap(1).Shrink(0).Tooltip(label).Children(func() {
			activityMark(c, markTurning, accent, 7)
			if working > 1 {
				ui.Textf(c, "%d", working).FontSize(textMicro).TextColor(accentInk).ContentTransition(ui.ContentTransition{Numeric: true})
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
func (a *App) sessionRow(c *ui.Context, s workspace.Session, nth, depth int) {
	indent := float32(min(depth, 8) * sessionIndent)
	row := ui.Row(c.Key("session-"+s.ID)).Padding(0, 0, 0, sessionIndent+indent)

	row.Children(func() {
		ui.Box(c.Key("guide")).Absolute().Left(guideX + indent).Top(-1).Bottom(0).Width(1).Background(fg.Alpha(.08)).IgnoreInput(true)
		if depth > 0 {
			ui.Box(c).Absolute().Left(guideX).Top(-1).Bottom(0).Width(1).Background(fg.Alpha(.08)).IgnoreInput(true)
		}
		if a.sessionSelected(s.ID) {
			ui.Box(c.Key("in-front")).Absolute().Left(guideX + indent - .5).Top(8).Bottom(8).Width(2).Radius(1).Background(accent).IgnoreInput(true).
				Transition(ui.ElementTransition{Animation: &slide, Match: sessionMark{}})
		}
		a.sessionButton(c, s)
	})
}

// guideX is where a project's guide line runs, in its session rows: under
// the middle of its chevron.
const guideX = 11.5

func (a *App) sessionButton(c *ui.Context, s workspace.Session) {
	e := ui.ButtonBase(c.Key(s.ID)).Label(Tf("Session %s", s.Name)).Height(heightRow).Grow(1).MinWidth(0).Padding(0, 4, 0, 8).Radius(radiusControl).Gap(8).Background(fillHover.Alpha(0))
	_, l := a.sessionTerminal(s.ID)
	running := l != nil && l.Running
	waits := running && l.Status.waits()
	selected := a.sessionSelected(s.ID)
	switch {
	case selected:
		e.Background(fillSelected)
	case e.Hovered():
		e.Background(fillHover)
	}
	e.Transition(fade).Children(func() {
		if selected {
			ui.Box(c.Key("active-bar")).Absolute().Left(1).Top((heightRow-14)/2).Size(2.5, 14).Radius(2).Background(accent)
		}
		if a.sessionBranches[s.ID] {
			turn, label := float32(90), Tf("Collapse subagents of %s", s.Name)
			if a.sessionCollapsed[s.ID] && a.search == "" {
				turn, label = 0, Tf("Expand subagents of %s", s.Name)
			}
			// Share the agent's slot so branches and leaves stay aligned.
			// Keep the button stable while its mark changes on row hover.
			fold := ui.ButtonBase(c.Key("fold-children")).Label(label).Size(20, 20).Shrink(0).Center().Radius(radiusSmall).TextColor(muted)
			if fold.Hovered() {
				fold.TextColor(fg)
			}
			fold.Children(func() {
				if e.Hovered() {
					chevron := icon(c, "chevron").Size(12, 12)
					chevron.Rotate(chevron.AnimateTo("turn", turn, ui.Snappy))
				} else {
					agentIcon(c, s.Agent, 20)
				}
			}).OnClick(func() {
				if a.sessionCollapsed == nil {
					a.sessionCollapsed = map[string]bool{}
				}
				a.sessionCollapsed[s.ID] = !a.sessionCollapsed[s.ID]
			})
		} else {
			agentIcon(c, s.Agent, 20)
		}
		name := ui.Text(c, s.Name).SingleLine().FontSize(textBody).Grow(1).MinWidth(0)
		if selected {
			name.FontWeight(500)
		}
		// The agent's state when it works or needs the person, else when
		// it last worked.
		if running {
			if _, ok := l.Status.color(); ok {
				e.Tooltip(l.Status.describe())
				if l.Status.needsYou() {
					// The mark carries the color; the words say why.
					weight, tone := 400, muted
					if waits {
						weight, tone = 600, fg
					}
					ui.Text(c, shortStatus(l.Status)).FontSize(textMicro).FontWeight(weight).TextColor(tone).SingleLine().Shrink(0)
				}
				statusDot(c, l.Status, 7)
				return
			}
		}
		ui.Text(c, humanTime(s.Updated)).FontSize(textMicro).TextColor(faint).SingleLine().Shrink(0).Margin(0, 4, 0, 0)
		if running {
			ui.Box(c).Size(5, 5).Radius(3).Background(green.Alpha(.8)).Shrink(0).Margin(0, 4, 0, 0).Tooltip(T("Running"))
		}
	})
	e.OnClick(func() { a.selectSession(s.ID) })
	contextMenu(e, func(m *ui.Menu) {
		_, running := a.sessionTerminal(s.ID)
		if m.Item(T("Start subagent")).Icon(menuIcon("plus")).Disabled(a.core == nil || a.state.LocalTerminals || running == nil || !running.Running || running.Lost || running.Address == "").Chosen() {
			a.newSubagentForm(s.ID)
		}
		if s.Baseline != "" && m.Item(T("Review changes")).Icon(menuIcon("changes")).Chosen() {
			a.reviewChanges(s.ID)
		}
		if m.Item(T("Rename")).Icon(menuIcon("edit")).Chosen() {
			a.renameID = s.ID
			a.renameText = s.Name
			a.renameOpen = true
		}
		if m.Item(T("Stop process")).Icon(menuIcon("stop")).Disabled(running == nil || !running.Running).Chosen() {
			a.ask(sessionStopPrompt(s, a.hasSessionChildren(s.ID)), func() { a.closeSession(s.ID) })
		}
		if m.Item(resumeLabel(s)).Icon(menuIcon("play")).Disabled(running != nil && running.Running).Chosen() {
			a.restartSession(s.ID)
		}
		m.Separator()
		if m.Item(T("Remove from list")).Icon(menuIcon("trash")).Chosen() {
			a.askRemoveSession(s.ID)
		}
	})
}

func (a *App) center(c *ui.Context) {
	card(ui.Column(c.Key("center")).Fill().MinWidth(0).MinHeight(0), bgCenter).Children(func() {
		s := a.terminalInfo(a.state.ActiveSession)
		stageBox := ui.Box(c.Key("stage")).Grow(1).FillWidth().MinHeight(0).Clip()
		stageBox.Children(func() {
			key := a.stageKey(s)
			page := ui.Column(c.Key(key)).Absolute().Fill().MinWidth(0).MinHeight(0)
			move := ui.ElementTransition{Duration: 150 * time.Millisecond, ExitDuration: 150 * time.Millisecond, Position: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}}
			if !c.Preferences().ReduceMotion && key == "terminal" && s != nil && a.cardOriginID == s.ID && a.cardOrigin.W > 0 && a.cardOrigin.H > 0 {
				if sb := stageBox.Bounds(); sb.W > 0 && sb.H > 0 {
					dx := (a.cardOrigin.X + a.cardOrigin.W/2) - (sb.X + sb.W/2)
					dy := (a.cardOrigin.Y + a.cardOrigin.H/2) - (sb.Y + sb.H/2)
					s0 := min(0.95, max(0.35, min(a.cardOrigin.W/sb.W, a.cardOrigin.H/sb.H)))
					move = ui.ElementTransition{
						Duration:     300 * time.Millisecond,
						Ease:         easeFluid,
						ExitDuration: 150 * time.Millisecond,
						ExitEase:     easeFluid,
						Position:     true,
						Enter:        &ui.Motion{X: dx, Y: dy, Scale: s0},
						Exit:         &ui.Motion{},
					}
				}
			}
			if a.preview != nil && a.preview.Changes != nil {
				// A diff leaves at once: MyGo (through v0.11.1) still paints the copy
				// that fades out with a divider that asks its expired element.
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
	case a.newChat.Open:
		return "new-chat"
	case a.overview:
		return "overview"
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
	if a.newChat.Open {
		a.newChatView(c)
		return
	}
	if a.overview {
		a.overviewView(c)
		return
	}
	if s == nil {
		a.welcome(c)
		return
	}
	if l := a.live[s.ID]; l != nil {
		if id, beside := a.besideTerminal(); beside != nil {
			front := func() {
				a.frontPane(c, s.ID, l)
			}
			ui.SplitPercent(c.Key("terminal-split"), &a.splitPercent, front, func() { a.besidePane(c, id, beside) }).Grow(1).MinHeight(0).SplitReset(50)
		} else {
			a.terminalPane(c, s.ID, l, true)
		}
		return
	}
	// Read a persisted conversation without a terminal snapshot or a CLI.
	if v := a.chatFor(s.ID); v != nil && v.path != "" {
		v.terminal = false
		paneNotice(c, "chat", T("Conversation history"), muted, func() {
			button(c, "resume-history", resumeLabel(*s)).Height(heightSmall).OnClick(func() { a.restartSession(s.ID) })
		})
		ui.Column(c.Key("history-chat")).Grow(1).FillWidth().MinHeight(0).Children(func() { a.conversationPane(c, s.ID, &liveSession{History: true}, v, false) })
		return
	}
	ui.Column(c).Grow(1).Center().Gap(12).Children(func() {
		agentIcon(c, s.Agent, 44)
		text := T("This session is not running")
		if s.ExternalID != "" {
			text = T("An agent conversation on this computer")
		}
		ui.Text(c, text).TextColor(muted).Margin(4, 0, 0, 0)
		primaryButton(c, "resume", resumeLabel(*s)).PaddingX(18).OnClick(func() { a.restartSession(s.ID) })
	})
}

func (a *App) welcome(c *ui.Context) {
	col := ui.Column(c.Key("welcome")).Grow(1).FillWidth().Center().Padding(24, 16).Gap(14)
	appear(c, col, ui.Pose{Y: 10, Fade: 1})
	col.Children(func() {
		ui.Image(c, carrelMark).Size(52, 52).Shrink(0)
		ui.Text(c, T("Every agent in its place.")).FontSize(textDisplay).FontWeight(700).Margin(4, 0, 10, 0)
		a.launcher(c)
		ui.Row(c).Gap(24).Margin(14, 0, 0, 0).Children(func() {
			hint := func(keys, text string) {
				ui.Row(c).Gap(8).Children(func() {
					kbd(c, keys)
					ui.Text(c, text).FontSize(textSmall).TextColor(faint)
				})
			}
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
	ui.Row(c).Height(heightBar).Shrink(0).Padding(0, 8, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		fileGlyph(c, p.Title, 14)
		ui.Text(c, p.Title).FontSize(textBody).SingleLine().Grow(1)
		iconButton(c, "preview-close", "close", T("Back to terminal")).OnClick(a.closePreview)
	})
	ui.List(c.Key("preview-"+p.Title), nil, len(p.Lines), func(i int) {
		ui.Row(c).Height(21).Padding(0, 16).Children(func() {
			ui.Text(c, p.Lines[i]).SingleLine().Font(a.monoFont()).FontSize(textBody)
		})
	}).Grow(1).RowWidth(1400).Padding(8, 0)
}
