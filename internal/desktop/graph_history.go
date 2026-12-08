package desktop

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// graphUI is the history panel's own state.
type graphUI struct {
	// scope is the full ref whose history shows, "" for every branch;
	// local and remote the branches to choose from.
	scope         string
	local, remote []string
	// query filters the commits shown, while searching.
	query                  string
	searching, searchFocus bool
	list                   listView
	// sync is "fetch" or "pull" while one runs.
	sync string
	// copied is the hash just copied; flash the commit just gone to.
	copied, flash     string
	copiedAt, flashAt time.Time
}

const (
	copiedFor = 1500 * time.Millisecond
	flashFor  = 1200 * time.Millisecond
)

func fullRefs(prefix string, names []string) []string {
	refs := make([]string, len(names))
	for i, n := range names {
		refs[i] = prefix + n
	}
	return refs
}

// shortRef is a full ref as Git names it short.
func shortRef(ref string) string {
	for _, p := range []string{"refs/heads/", "refs/remotes/"} {
		if s, ok := strings.CutPrefix(ref, p); ok {
			return s
		}
	}
	return ref
}

// branchSync reads Git's branch line, "main...origin/main [ahead 1,
// behind 2]": how far the branch is from its upstream, and whether it has
// one.
func branchSync(line string) (ahead, behind int, upstream bool) {
	head, rest, _ := strings.Cut(line, " [")
	upstream = strings.Contains(head, "...")
	for _, part := range strings.Split(strings.TrimSuffix(rest, "]"), ", ") {
		if n, ok := strings.CutPrefix(part, "ahead "); ok {
			ahead, _ = strconv.Atoi(n)
		} else if n, ok := strings.CutPrefix(part, "behind "); ok {
			behind, _ = strconv.Atoi(n)
		}
	}
	return ahead, behind, upstream
}

// commitWhen is when a commit was made: how long ago for the last ten
// minutes, else the exact minute, with the year once it is another year's.
func commitWhen(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d >= 0 && d < time.Minute:
		return T("now")
	case d >= 0 && d < 10*time.Minute:
		return Tf("%s ago", humanDuration(d))
	case t.Year() == now.Year():
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// isHead is whether the commit is the one checked out.
func isHead(refs []gitrepo.Ref) bool {
	return slices.ContainsFunc(refs, func(r gitrepo.Ref) bool { return r.Kind == gitrepo.RefHead })
}

// graphActions are the history's quick actions on the panel's bar: going
// to the commit checked out, fetching, and pulling with how far behind.
func (a *App) graphActions() {
	modelSection(func() any { return []any{a.git.Branch, a.root, a.gitError, a.graphUI.sync, a.gitMutation} }, a.graphActionButtons)
}

func (a *App) graphActionButtons() {
	c := ui.Current()
	iconButton("graph-current", "locate", T("Go to current commit")).Style(style.Width(heightSmall), style.Height(heightSmall)).Disabled(modelValue(func() bool {
		return len(a.graph) == 0
	})).OnClick(modelAction(func() { a.goToCurrentCommit(c.Now()) }))
	a.syncButton("fetch", "cloud-download", T("Fetch"), 0, a.root != "", func() { a.syncGit("fetch") })
	ahead, behind, upstream := branchSync(a.git.Branch)
	label := T("Pull")
	if !upstream {
		label = T("No upstream to pull from")
	}
	a.syncButton("pull", "pull", label, behind, upstream, func() { a.syncGit("pull") })
	a.syncButton("push", "push", T("Push"), ahead, a.root != "" && a.gitError == "", a.openPush)
}

// syncButton is a quick action that talks to a remote: a spinner while it
// runs, and a count beside it when there is one.
func (a *App) syncButton(id, glyph, label string, count int, usable bool, run func()) {
	running := a.graphUI.sync == id || a.gitMutation == id
	e := ui.ButtonBase().Key("sync-"+id).Label(label).Tooltip(label).Style(style.Height(heightSmall), style.MinWidth(heightSmall), style.Padding(0, 6), style.Gap(3), style.Align(style.Center), style.Justify(style.Center), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.TextColor(muted)
	}), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	})).Disabled(modelValue(func() bool {
		return !usable || a.gitWriting()
	}))
	if usable {
		e.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover), style.TextColor(fg))
		}))
	}
	e.Style(fade).Children(func() {
		if running {
			spinner(13)
		} else {
			icon(glyph).Style(style.Width(15), style.Height(15))
		}
		if count > 0 {
			ui.Textf("%d", count).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(accentInk)
			})).ContentTransition(ui.ContentTransition{Numeric: true})
		}
	}).OnClick(modelAction(run))
}

// syncGit fetches or pulls the repository shown, off the UI thread, then
// reads it again.
func (a *App) syncGit(kind string) {
	g := &a.graphUI
	root := a.root
	if a.gitWriting() || root == "" {
		return
	}
	g.sync = kind
	go func() {
		var moved bool
		var err error
		if kind == "pull" {
			moved, err = gitrepo.Pull(a.ctx, root)
		} else {
			err = gitrepo.Fetch(a.ctx, root)
		}
		a.post(func() {
			a.graphUI.sync = ""
			switch {
			case err != nil:
				a.notify(err.Error())
			case kind == "pull" && moved:
				a.notify(T("Pulled the latest commits"))
			case kind == "pull":
				a.notify(T("Already up to date"))
			}
			if workspace.SamePath(root, a.root) {
				a.loadGit()
			}
		})
	}()
}

// goToCurrentCommit scrolls to the commit checked out and lights it.
func (a *App) goToCurrentCommit(now time.Time) {
	g := &a.graphUI
	for i, row := range a.graph {
		if isHead(gitrepo.ParseRefs(row.Commit.Refs)) {
			g.query, g.searching = "", false
			g.list.ScrollTo(i, style.Center)
			g.flash, g.flashAt = row.Commit.Hash, now
			return
		}
	}
	a.notify(T("The current commit is not in this view"))
}

// setGraphScope shows the history of one branch, or of all for "".
func (a *App) setGraphScope(ref string) {
	if a.graphUI.scope == ref {
		return
	}
	a.graphUI.scope = ref
	a.loadGit()
}

// graphToolbar chooses the branch whose history shows, or searches it.
func (a *App) graphToolbar() {
	g := &a.graphUI
	modelDynamic(func() bool { return g.searching }, func(bool) {
		ui.Row().Key("graph-toolbar").Style(style.Height(28), style.NoShrink(true), style.Margin(2, 6, 4, 6), style.Gap(4)).Children(func() {
			if g.searching {
				field := ui.Row().Key("graph-search").Style(style.Grow(1), style.Height(28), style.Padding(0, 2, 0, 8), style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
					return style.Background(controlFace)
				}), style.BorderWidth(1), themeStyle(func() style.Attr {
					return style.BorderColor(controlBorder)
				}))
				field.Style(themeStyle(func() style.Attr {
					return style.FocusWithin(
						style.BorderWidth(1), style.BorderColor(accent))
				}))

				field.Style(fade).Children(func() {
					icon("search").Style(style.Width(13), style.Height(13), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
					input := ui.TextInputBase(bindField(&g.query)).Placeholder(T("Search commits")).Key("graph-query").Label(T("Search commits")).Style(style.Grow(1), style.MinWidth(0), themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}))
					if g.searchFocus {
						input.Focus()
						g.searchFocus = false
					}
					iconButton("graph-search-close", "close", T("Close")).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { g.query, g.searching = "", false }))
				})
				return
			}
			name := modelValue(func() string {
				if g.scope != "" {
					return shortRef(g.scope)
				}
				return T("All branches")
			})
			pick := ui.ButtonBase().Key("graph-scope").Label(T("Branch shown")).Tooltip(T("Branch shown")).Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0, 6, 0, 8), style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), themeStyle(func() style.Attr {
				return style.Background(fillHover.Alpha(0))
			}))
			pick.Style(themeStyle(func() style.Attr {
				return style.Hover(
					style.Background(fillHover), style.TextColor(fg))
			}))

			pick.Style(fade).Children(func() {
				icon("branch").Style(style.Width(13), style.Height(13))
				ui.Text(name).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Box().Style(style.Grow(1))
				icon("down").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}))
			})
			pick.PopoverMenuButton(func(m *ui.Menu) { a.graphScopeMenu(m) }, menuLook(ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.Start}}))
			iconButton("graph-search-open", "search", T("Search commits")).Style(style.Width(28), style.Height(28)).OnClick(modelAction(func() { g.searching, g.searchFocus = true, true }))
		})
	})
}

// graphScopeMenu lists the branches whose history can show: all, the
// local ones (the one checked out marked), and the remotes'.
func (a *App) graphScopeMenu(m *ui.Menu) {
	g := &a.graphUI
	m.Item(T("All branches")).Radio(g.scope == "").OnClick(modelAction(func() {
		a.setGraphScope("")
	}))
	current := ""
	if a.git.Branch != "" {
		current, _ = branchParts(a.git.Branch)
	}
	if len(g.local) > 0 {
		m.Separator()
	}
	for _, b := range g.local[:min(len(g.local), 50)] {
		item := m.Item(b).Radio(g.scope == "refs/heads/"+b)
		if b == current {
			item.Content(func(x ui.MenuItemContent) {

				ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Text(b).Style(style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
					ui.Text(T("Current")).Style(style.SingleLine(true), themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), style.Padding(2, 6), style.Radius(radiusSmall), themeStyle(func() style.Attr {
						return style.TextColor(accentInk)
					}), themeStyle(func() style.Attr {
						return style.Background(primary.step(3))
					}), style.NoShrink(true))
				})
			})
		}
		item.OnClick(modelAction(func() {
			a.setGraphScope("refs/heads/" + b)
		}))
	}
	if len(g.remote) > 0 {
		m.Separator()
		m.Submenu(T("Remote branches"), func(m *ui.Menu) {
			for _, b := range g.remote[:min(len(g.remote), 50)] {
				m.Item(b).Radio(g.scope == "refs/remotes/"+b).OnClick(modelAction(func() {
					a.setGraphScope("refs/remotes/" + b)
				}))
			}
		})
	}
}

// graphFilter is the rows the search finds, by subject, hash or author;
// nil without a search.
func (a *App) graphFilter() []int {
	words := strings.Fields(strings.ToLower(a.graphUI.query))
	if len(words) == 0 {
		return nil
	}
	found := []int{}
	for i, row := range a.graph {
		cm := row.Commit
		hay := strings.ToLower(cm.Subject + "\n" + cm.Hash + "\n" + cm.Author)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
			found = append(found, i)
		}
	}
	return found
}

// graphList is the history: each commit on its lane with its subject;
// then its hash, which a click copies, its author and when; then the
// names pointing at it, if any.
func (a *App) graphList() {
	a.graphToolbar()
	modelSection(func() any { return []any{a.graphUI.query, slices.Clone(a.graph)} }, a.graphRows)
}

func (a *App) graphRows() {
	c := ui.Current()
	g := &a.graphUI
	found := a.graphFilter()
	at := func(i int) int { return i }
	n := len(a.graph)
	if found != nil {
		// Found commits are not neighbours: no lanes join them.
		at, n = func(i int) int { return found[i] }, len(found)
		if n == 0 {
			a.emptyPanel("search", T("No matching commits"))
			return
		}
	}
	// Keep every lane at the same x across rows, including incoming lanes
	// which disappear at a root. A wide graph can scroll horizontally.
	lanes := 2
	for _, row := range a.graph {
		lanes = max(lanes, row.Width)
	}
	width := float32(lanes)*18 + 12
	if found != nil {
		width = 22
	}
	now := c.Now()
	g.list.Key = func(i int) any { return a.graph[at(i)].Commit.Hash }
	list := indexedList(&g.list, func() int {
		return n
	}, func(i int) {
		k := at(i)
		row := a.graph[k]
		cm := row.Commit
		refs := gitrepo.ParseRefs(cm.Refs)
		// Two lines, and a third only for the names pointing at it.
		h := float32(50)
		if len(refs) > 0 {
			h = 72
		}
		e := ui.ButtonBase().Key(cm.Hash).Label(Tf("Commit %s", cm.Subject)).Style(style.Height(h), style.Padding(0, barRoom, 0, 4), style.Gap(6), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		}))
		hovered := hoverSignal(e)
		lit := activeUntil(func() time.Time {
			if g.flash == cm.Hash {
				return g.flashAt
			}
			return time.Time{}
		}, flashFor)
		glow := ui.AnimateTo(func() float32 { return openness(lit.Get()) }, ui.Smooth)
		e.Style(style.Background(func() style.Color { return accent.Alpha(.16 * glow.Get()) }), themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}), themeStyle(func() style.Attr {
			return style.Pressed(style.Background(fillPressed))
		}))
		swell := ui.AnimateTo(func() float32 { return openness(hovered.Get() || lit.Get()) }, ui.Snappy)

		e.Style(fade).Children(func() {
			drawing := ui.Box().Style(style.Width(width), style.Height(h), style.NoShrink(true))
			ui.Effect(func() { swell.Get(); drawing.Repaint() })
			drawing.Draw(func(p *ui.Painter, r ui.Rect) {
				if found != nil {
					a.drawDot(p, r, row, swell.Peek())
				} else {
					a.drawGraph(p, r, row, k, swell.Peek())
				}
			})
			// Top-aligned, so subject and hash sit at one height in every row.
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.AlignSelf(style.Start), style.Padding(8, 0, 0, 0)).Children(func() {
				subject := ui.Text(cm.Subject).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.SingleLine(true), style.MinWidth(0))
				if isHead(refs) {
					subject.Style(style.FontWeight(600))
				}
				ui.Row().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
					a.hashButton(cm.Hash, cm.Short, now)
					ui.Text(cm.Author).Style(style.SingleLine(true), style.Shrink(1), style.MinWidth(0), themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					ui.Box().Style(style.Grow(1))
					ui.Text(commitWhen(cm.Time, now)).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true), style.NoShrink(true)).
						Tooltip(cm.Time.Format("2006-01-02 15:04:05"))
				})
				if len(refs) > 0 {
					ui.Row().Key("refs").Style(style.Gap(4), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
						for r, ref := range refs {
							refChip(r, ref)
						}
					})
				}
			})
		}).Tooltip(cm.Subject).OnClick(modelAction(func() { a.openCommit(cm) }))
	})
	list.Key("graph").Style(style.Grow(1))
	if found == nil && lanes > 5 {
		list.RowStyle(style.MinWidth(width + 220))
	}
}

// hashButton is a commit's short hash; a click copies the whole, and it
// says so a moment.
func (a *App) hashButton(hash, short string, now time.Time) ui.Element {
	c := ui.Current()
	g := &a.graphUI
	copied := activeUntil(func() time.Time {
		if g.copied == hash {
			return g.copiedAt
		}
		return time.Time{}
	}, copiedFor)

	e := ui.ButtonBase().Key("hash").Label(T("Copy commit hash")).Tooltip(T("Copy commit hash")).Style(style.Height(18), style.Padding(0, 4), style.Margin(0, -4, 0, -2), style.Gap(3), style.Radius(radiusSmall), themeStyle(func() style.Attr {
		return style.TextColor(muted)
	}), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}), style.NoShrink(true))
	e.Style(themeStyle(func() style.Attr {
		return style.Hover(
			style.Background(fillHover), style.TextColor(accentInk))
	}))

	return e.Style(fade).Children(func() {
		ui.Show(copied, func() {
			icon("check").Style(style.Width(10), style.Height(10), themeStyle(func() style.Attr {
				return style.TextColor(green)
			}))
			ui.Text(T("Copied")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(green)
			}))
		}, func() {
			ui.Text(short).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}))
		})

	}).OnClick(modelAction(func() {
		c.WriteClipboard(hash)
		g.copied, g.copiedAt = hash, c.Now()
	}))
}

// drawDot is a found commit's node alone, with no lanes to join.
func (a *App) drawDot(p *ui.Painter, r ui.Rect, row gitrepo.GraphRow, swell float32) {
	cx, cy := r.X+11, r.Y+min(r.H/2, 25)
	col := graphColor(row.Color)
	radius := 4 + swell*1.5
	if swell > 0 {
		p.FillPath((&ui.Path{}).Circle(cx, cy, radius+4*swell), col.Alpha(.18*swell))
	}
	p.FillPath((&ui.Path{}).Circle(cx, cy, radius), col)
}
