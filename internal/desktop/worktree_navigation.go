package desktop

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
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
		rows, count, hidden = a.sessionTreeRows(rows, g.Sessions, query, groupMatch, open && expanded, query == "" && !a.showAll[g.MoreKey], 1)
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

func (a *App) checkoutHeader(g *checkoutGroup, count int) {
	name := g.Label
	if g.Key.cwd == "" && name == "" {
		name = T("Main checkout")
	}
	selected := a.state.ActiveProject == g.Key.project && a.selectedWorktree() == g.Key.cwd
	ui.Row().Key(g.MoreKey).Style(style.Height(heightRow), style.Padding(0, 0, 0, sessionIndent), style.Gap(2)).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(guideX), style.Top(-1), style.Bottom(0), style.Width(1), themeStyle(func() style.Attr {
			return style.Background(fg.Alpha(.08))
		})).IgnoreInput(true)

		label := Tf("Collapse worktree %s", name)
		if a.checkoutCollapsed[g.Key] {

			label = Tf("Expand worktree %s", name)
		}
		ui.ButtonBase().Key("fold").Label(label).Style(style.Width(18), style.Height(heightDense), style.Align(style.Center), style.Justify(style.Center), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		})).Children(func() {
			chevron := icon("chevron").Style(style.Width(11), style.Height(11))
			foldChevron(chevron, func() bool { return !a.checkoutCollapsed[g.Key] })
		}).OnClick(modelAction(func() {
			if a.checkoutCollapsed == nil {
				a.checkoutCollapsed = map[checkoutKey]bool{}
			}
			a.checkoutCollapsed[g.Key] = !a.checkoutCollapsed[g.Key]
		}))
		w := a.state.Worktree(g.Key.project, g.Key.cwd)
		removable := removableWorktree(w)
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
		item := ui.Row().Key("item").Style(style.Height(heightRow), style.Grow(1), style.MinWidth(0), style.Padding(0, 2, 0, 0), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}))
		// One selection in the sidebar: the checkout only when the session
		// in front is not listed under it.
		front := a.frontSession()
		if selected && (a.checkoutCollapsed[g.Key] || front == nil || front.ProjectID != g.Key.project || a.checkoutFor(*front) != g.Key.cwd) {
			item.Style(themeStyle(func() style.Attr {
				return style.Background(fillSelected)
			}))
		} else {
			item.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.Background(fillHover))
			}))
		}

		hovered := hoverSignal(item)
		item.Style(fade).Children(func() {
			e := ui.ButtonBase().Key("checkout").Label(Tf("Switch to worktree %s", name)).Tooltip(g.Path).Style(style.Height(heightRow), style.Grow(1), style.MinWidth(0), style.Padding(0, 6), style.Gap(6), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			})).Disabled(unusable)
			item.Group()
			e.Style(themeStyle(func() style.Attr {
				return style.GroupHover(style.TextColor(fg))
			}))
			if selected {
				e.Style(themeStyle(func() style.Attr {
					return style.TextColor(fg)
				}))
			}
			e.Children(func() {
				icon("branch").Style(style.Width(13), style.Height(13))
				ui.Text(name).Style(style.SingleLine(true), themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.Shrink(1), style.MinWidth(0))
				if g.Key.cwd == "" {
					ui.Text(T("Main")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				}
				ui.Box().Style(style.Grow(1))
				// Folded, the worktree still says what its agents are doing.
				if a.checkoutCollapsed[g.Key] {
					activityMarks(a.checkoutActivity[g.Key])
				}
			}).OnClick(modelAction(func() { a.chooseWorktree(g.Key.project, g.Key.cwd) }))
			contextMenu(e, func(m *ui.Menu) {
				m.Item(T("New terminal")).Icon(menuIcon("plus")).Disabled(unusable).OnClick(modelAction(func() {
					newTerminal()
				}))
				if removable {
					m.Item(T("Remove worktree")).Icon(menuIcon("trash")).Disabled(a.worktreeLaunchBlocked()).OnClick(modelAction(func() {
						remove()
					}))
				}
				m.Separator()
				m.Item(T("Worktrees")).Icon(menuIcon("branch")).OnClick(modelAction(func() {
					a.openProjectWorktrees(g.Key.project)
				}))
			})
			menuOpen := modelValue(func() bool { return a.addMenuShown(addKey) })
			ui.Show(func() bool { return hovered.Get() || menuOpen.Get() }, func() {
				if !unusable {
					a.addButton(addKey, name, 22, inCheckout)
				}
				if removable {
					iconButton("remove-checkout", "trash", Tf("Remove worktree %s", name)).Style(style.Width(22), style.Height(22)).Disabled(modelValue(func() bool {
						return a.worktreeLaunchBlocked()
					})).OnClick(modelAction(remove))
				}
			}, func() {
				modelShow(func() bool { return a.checkoutCollapsed[g.Key] && count > 0 }, func() {
					ui.Box().Key("count").Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Textf("%d", count).Style(themeStyle(func() style.Attr {
							return style.FontSize(textMicro)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						})).ContentTransition(ui.ContentTransition{Numeric: true})
					})
				})
			})
		})
	})
}
