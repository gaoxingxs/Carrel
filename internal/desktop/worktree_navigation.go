package desktop

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// Checkouts are navigation scopes inside a project, not top-level projects.
// Labels and grouping keys are rebuilt only when the checkout catalog changes.
type checkoutGroup struct {
	Key                  checkoutKey
	Label, Path, MoreKey string
	Sessions             []int
}

type checkoutView struct {
	Session, Split string
	File           *preview
}

// Status already loaded for the active checkout supplies fresh labels without
// another Git process. Extra repositories must not rename the main checkout.
func (a *App) updateCheckoutBranch(root, branch string) {
	p := a.currentProject()
	if p == nil || !workspace.SamePath(root, p.Root) {
		return
	}
	branch, _ = branchParts(branch)
	branch = strings.TrimPrefix(strings.TrimPrefix(branch, "No commits yet on "), "Initial commit on ")
	if strings.HasPrefix(branch, "HEAD (") {
		branch = T("Detached HEAD")
	}
	if p.Worktree == "" {
		if a.branchChecks == nil {
			a.branchChecks = map[string]branchCheck{}
		}
		a.branchChecks[p.ID] = branchCheck{p.Root, time.Now()}
		if a.mainBranches == nil {
			a.mainBranches = map[string]string{}
		}
		if a.mainBranches[p.ID] != branch {
			a.mainBranches[p.ID] = branch
			a.checkoutGroups = nil
		}
	} else if w := a.state.Worktree(p.ID, p.Worktree); w != nil && w.Branch != branch {
		// A detached label is presentation only, never a branch to base on.
		if branch == T("Detached HEAD") {
			branch = ""
		}
		if w.Branch != branch {
			w.Branch = branch
			a.checkoutGroups = nil
			a.save()
		}
	}
}

func (a *App) rememberCheckoutView() {
	if a.viewCheckout.project == "" {
		return
	}
	if a.checkoutViews == nil {
		a.checkoutViews = map[checkoutKey]checkoutView{}
	}
	a.checkoutViews[a.viewCheckout] = checkoutView{a.state.ActiveSession, a.splitID, a.preview}
}

func (a *App) ensureCheckoutGroups() {
	if a.checkoutGroups != nil && a.checkoutGroupCount == len(a.state.Worktrees) && a.checkoutProjectCount == len(a.state.Projects) {
		return
	}
	groups := map[string][]*checkoutGroup{}
	index := map[checkoutKey]*checkoutGroup{}
	for _, w := range a.state.Worktrees {
		p := a.state.Project(w.ProjectID)
		// A worktree whose folder is gone is not listed. Its record stays,
		// so that its sessions fail on resume rather than start in main.
		if p == nil || w.Missing || workspace.SamePath(w.Path, p.Root) {
			continue
		}
		if len(groups[p.ID]) == 0 {
			groups[p.ID] = append(groups[p.ID], &checkoutGroup{Key: checkoutKey{p.ID, ""}, Path: p.Root, Label: a.mainBranches[p.ID], MoreKey: p.ID + "\x00"})
		}
		name := w.Branch
		if name == "" {
			name = filepath.Base(w.Path)
		}
		groups[p.ID] = append(groups[p.ID], &checkoutGroup{Key: checkoutKey{p.ID, w.Path}, Label: name, Path: w.Path, MoreKey: p.ID + "\x00" + w.Path})
	}
	for _, list := range groups {
		for _, g := range list {
			index[g.Key] = g
		}
		slices.SortFunc(list[1:], func(a, b *checkoutGroup) int {
			if c := strings.Compare(a.Label, b.Label); c != 0 {
				return c
			}
			return strings.Compare(a.Path, b.Path)
		})
	}
	a.checkoutGroups = groups
	a.checkoutGroupIndex = index
	a.checkoutGroupCount, a.checkoutProjectCount = len(a.state.Worktrees), len(a.state.Projects)
}

func (a *App) checkoutRows(rows []sidebarRow, p *workspace.Project, indices []int, query string, all, open bool) ([]sidebarRow, int) {
	groups := a.checkoutGroups[p.ID]
	for _, g := range groups {
		g.Sessions = g.Sessions[:0]
	}
	// Bucket once per project; membership uses the same cached lookup as tabs.
	// The index is built by ensureCheckoutGroups and reused on every frame.
	for _, i := range indices {
		s := a.state.Sessions[i]
		key := checkoutKey{p.ID, a.checkoutFor(s)}
		if g := a.checkoutGroupIndex[key]; g != nil {
			g.Sessions = append(g.Sessions, i)
		}
	}
	total := 0
	for _, g := range groups {
		groupMatch := all || strings.Contains(strings.ToLower(g.Label), query)
		start := len(rows)
		if open {
			rows = append(rows, sidebarRow{Checkout: g})
		}
		count, hidden := 0, 0
		expanded := !a.checkoutCollapsed[g.Key] || query != ""
		for _, j := range g.Sessions {
			s := &a.state.Sessions[j]
			if !groupMatch && !strings.Contains(strings.ToLower(s.Name+" "+s.Agent), query) {
				continue
			}
			count++
			if !open || !expanded {
				continue
			}
			if query == "" && !a.showAll[g.MoreKey] && count > sessionsShown && !a.keepShown(s) {
				hidden++
				continue
			}
			rows = append(rows, sidebarRow{Session: s, Nth: count - 1 - hidden, Depth: 1})
		}
		total += count
		if !open {
			continue
		}
		if count == 0 && !groupMatch {
			rows = rows[:start]
			continue
		}
		rows[start].Count = count
		if !expanded {
			continue
		}
		switch {
		case count == 0:
			rows = append(rows, sidebarRow{Depth: 1})
		case hidden > 0:
			rows = append(rows, sidebarRow{Of: p, Scope: g, More: hidden, Depth: 1})
		case query == "" && a.showAll[g.MoreKey] && count > sessionsShown:
			rows = append(rows, sidebarRow{Of: p, Scope: g, Less: true, Depth: 1})
		}
	}
	return rows, total
}

func (a *App) checkoutHeader(c *ui.Context, g *checkoutGroup, count int) {
	name := g.Label
	if g.Key.cwd == "" && name == "" {
		name = T("Main checkout")
	}
	selected := a.state.ActiveProject == g.Key.project && a.selectedWorktree() == g.Key.cwd
	ui.Row(c.Key(g.MoreKey)).Height(heightRow).Padding(0, 0, 0, sessionIndent).Gap(2).Children(func() {
		ui.Box(c).Absolute().Left(guideX).Top(-1).Bottom(0).Width(1).Background(fg.Alpha(.08)).IgnoreInput(true)
		turn := float32(90)
		label := Tf("Collapse worktree %s", name)
		if a.checkoutCollapsed[g.Key] {
			turn = 0
			label = Tf("Expand worktree %s", name)
		}
		ui.ButtonBase(c.Key("fold")).Label(label).Size(18, heightDense).Center().TextColor(faint).Children(func() {
			chevron := icon(c, "chevron").Size(11, 11)
			chevron.Rotate(chevron.AnimateTo("turn", turn, ui.Snappy))
		}).OnClick(func() {
			if a.checkoutCollapsed == nil {
				a.checkoutCollapsed = map[checkoutKey]bool{}
			}
			a.checkoutCollapsed[g.Key] = !a.checkoutCollapsed[g.Key]
		})
		w := a.state.Worktree(g.Key.project, g.Key.cwd)
		removable := w != nil && w.Managed
		unusable := a.worktrees.Busy
		remove := func() { a.askRemoveWorktree(g.Key.project, g.Key.cwd) }
		// The checkout is chosen first, so the terminal starts in it; were
		// it refused, none starts in the wrong one.
		inCheckout := func() bool {
			a.chooseWorktree(g.Key.project, g.Key.cwd)
			return a.state.ActiveProject == g.Key.project && a.selectedWorktree() == g.Key.cwd
		}
		newTerminal := func() {
			if inCheckout() {
				a.createTerminal()
			}
		}
		addKey := "new-in-checkout-" + g.MoreKey
		// The row is lit as a whole: its buttons lie in it.
		item := ui.Row(c.Key("item")).Height(heightRow).Grow(1).MinWidth(0).Padding(0, 2, 0, 0).Radius(radiusControl).Background(fillHover.Alpha(0))
		// One selection in the sidebar: the checkout only when the session
		// in front is not listed under it.
		front := a.frontSession()
		if selected && (a.checkoutCollapsed[g.Key] || front == nil || front.ProjectID != g.Key.project || a.checkoutFor(*front) != g.Key.cwd) {
			item.Background(fillSelected)
		} else if item.Hovered() {
			item.Background(fillHover)
		}
		item.Transition(fade).Children(func() {
			e := ui.ButtonBase(c.Key("checkout")).Label(Tf("Switch to worktree %s", name)).Tooltip(g.Path).Height(heightRow).Grow(1).MinWidth(0).Padding(0, 6).Gap(6).TextColor(muted).Disabled(unusable)
			if selected || item.Hovered() {
				e.TextColor(fg)
			}
			e.Children(func() {
				icon(c, "branch").Size(13, 13)
				ui.Text(c, name).SingleLine().FontSize(textSmall).Shrink(1).MinWidth(0)
				if g.Key.cwd == "" {
					ui.Text(c, T("Main")).FontSize(textMicro).TextColor(faint)
				}
				ui.Box(c).Grow(1)
				// Folded, the worktree still says what its agents are doing.
				if a.checkoutCollapsed[g.Key] {
					activityMarks(c, a.checkoutActivity[g.Key])
				}
			}).OnClick(func() { a.chooseWorktree(g.Key.project, g.Key.cwd) })
			contextMenu(e, func(m *ui.Menu) {
				if m.Item(T("New terminal")).Icon(menuIcon("plus")).Disabled(unusable).Chosen() {
					newTerminal()
				}
				if removable && m.Item(T("Remove worktree")).Icon(menuIcon("trash")).Disabled(a.worktreeLaunchBlocked()).Chosen() {
					remove()
				}
				m.Separator()
				if m.Item(T("Worktrees")).Icon(menuIcon("branch")).Chosen() {
					a.openProjectWorktrees(g.Key.project)
				}
			})
			switch {
			case item.Hovered() || a.addMenuShown(addKey):
				if !unusable {
					a.addButton(c, addKey, name, 22, inCheckout)
				}
				if removable {
					iconButton(c, "remove-checkout", "trash", Tf("Remove worktree %s", name)).Size(22, 22).Disabled(a.worktreeLaunchBlocked()).OnClick(remove)
				}
			case a.checkoutCollapsed[g.Key] && count > 0:
				ui.Box(c.Key("count")).Size(22, 22).Center().Children(func() {
					ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
		})
	})
}
