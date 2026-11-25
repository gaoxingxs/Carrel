package desktop

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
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
	list                   ui.ListState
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
func (a *App) graphActions(c *ui.Context) {
	iconButton(c, "graph-current", "locate", T("Go to current commit")).Size(heightSmall, heightSmall).Disabled(len(a.graph) == 0).OnClick(func() { a.goToCurrentCommit(c.Now()) })
	a.syncButton(c, "fetch", "cloud-download", T("Fetch"), 0, a.root != "", func() { a.syncGit("fetch") })
	ahead, behind, upstream := branchSync(a.git.Branch)
	label := T("Pull")
	if !upstream {
		label = T("No upstream to pull from")
	}
	a.syncButton(c, "pull", "pull", label, behind, upstream, func() { a.syncGit("pull") })
	a.syncButton(c, "push", "push", T("Push"), ahead, a.root != "" && a.gitError == "", a.openPush)
}

// syncButton is a quick action that talks to a remote: a spinner while it
// runs, and a count beside it when there is one.
func (a *App) syncButton(c *ui.Context, id, glyph, label string, count int, usable bool, run func()) {
	running := a.graphUI.sync == id || a.gitMutation == id
	e := ui.ButtonBase(c.Key("sync-"+id)).Label(label).Tooltip(label).Height(heightSmall).MinWidth(heightSmall).Padding(0, 6).Gap(3).Center().Radius(radiusControl).
		TextColor(muted).Background(fillHover.Alpha(0)).Disabled(!usable || a.gitWriting())
	if e.Hovered() && usable {
		e.Background(fillHover).TextColor(fg)
	}
	e.Transition(fade).Children(func() {
		if running {
			spinner(c, 13)
		} else {
			icon(c, glyph).Size(15, 15)
		}
		if count > 0 {
			ui.Textf(c, "%d", count).FontSize(textMicro).TextColor(accentInk).ContentTransition(ui.ContentTransition{Numeric: true})
		}
	}).OnClick(run)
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
			g.list.ScrollTo(i, ui.Center)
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
func (a *App) graphToolbar(c *ui.Context) {
	g := &a.graphUI
	ui.Row(c.Key("graph-toolbar")).Height(28).Shrink(0).Margin(2, 6, 4, 6).Gap(4).Children(func() {
		if g.searching {
			field := ui.Row(c.Key("graph-search")).Grow(1).Height(28).Padding(0, 2, 0, 8).Gap(6).Radius(radiusControl).Background(controlFace).Border(1, controlBorder)
			if field.FocusWithin() {
				field.Border(1, accent)
			}
			field.Transition(fade).Children(func() {
				icon(c, "search").Size(13, 13).TextColor(faint)
				input := ui.TextInputBase(c.Key("graph-query"), &g.query).Placeholder(T("Search commits")).Label(T("Search commits")).Grow(1).MinWidth(0).FontSize(textSmall)
				if g.searchFocus {
					input.Focus()
					g.searchFocus = false
				}
				iconButton(c, "graph-search-close", "close", T("Close")).Size(22, 22).OnClick(func() { g.query, g.searching = "", false })
			})
			return
		}
		name := T("All branches")
		if g.scope != "" {
			name = shortRef(g.scope)
		}
		pick := ui.ButtonBase(c.Key("graph-scope")).Label(T("Branch shown")).Tooltip(T("Branch shown")).Grow(1).MinWidth(0).Height(28).Padding(0, 6, 0, 8).Gap(6).Radius(radiusControl).TextColor(muted).Background(fillHover.Alpha(0))
		if pick.Hovered() {
			pick.Background(fillHover).TextColor(fg)
		}
		pick.Transition(fade).Children(func() {
			icon(c, "branch").Size(13, 13)
			ui.Text(c, name).FontSize(textSmall).SingleLine().Shrink(1).MinWidth(0)
			ui.Box(c).Grow(1)
			icon(c, "down").Size(12, 12).TextColor(faint)
		})
		pick.PopoverMenuButton(func(m *ui.Menu) { a.graphScopeMenu(m) }, menuLook(ui.PopoverMenuButtonOptions{At: ui.AnchorBottomStart, Self: ui.AnchorTopStart}))
		iconButton(c, "graph-search-open", "search", T("Search commits")).Size(28, 28).OnClick(func() { g.searching, g.searchFocus = true, true })
	})
}

// graphScopeMenu lists the branches whose history can show: all, the
// local ones (the one checked out marked), and the remotes'.
func (a *App) graphScopeMenu(m *ui.Menu) {
	g := &a.graphUI
	if m.Item(T("All branches")).Radio(g.scope == "").Chosen() {
		a.setGraphScope("")
	}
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
				c := x.Context
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, b).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					ui.Text(c, T("Current")).SingleLine().FontSize(textMicro).Padding(2, 6).Radius(radiusSmall).
						TextColor(accentInk).Background(primary.step(3)).Shrink(0)
				})
			})
		}
		if item.Chosen() {
			a.setGraphScope("refs/heads/" + b)
		}
	}
	if len(g.remote) > 0 {
		m.Separator()
		m.Submenu(T("Remote branches"), func(m *ui.Menu) {
			for _, b := range g.remote[:min(len(g.remote), 50)] {
				if m.Item(b).Radio(g.scope == "refs/remotes/"+b).Chosen() {
					a.setGraphScope("refs/remotes/" + b)
				}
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
func (a *App) graphList(c *ui.Context) {
	g := &a.graphUI
	a.graphToolbar(c)
	found := a.graphFilter()
	at := func(i int) int { return i }
	n := len(a.graph)
	if found != nil {
		// Found commits are not neighbours: no lanes join them.
		at, n = func(i int) int { return found[i] }, len(found)
		if n == 0 {
			a.emptyPanel(c, "search", T("No matching commits"))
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
	list := ui.List(c.Key("graph"), &g.list, n, func(i int) {
		k := at(i)
		row := a.graph[k]
		cm := row.Commit
		refs := gitrepo.ParseRefs(cm.Refs)
		// Two lines, and a third only for the names pointing at it.
		h := float32(50)
		if len(refs) > 0 {
			h = 72
		}
		e := ui.ButtonBase(c.Key(cm.Hash)).Label(Tf("Commit %s", cm.Subject)).Height(h).Padding(0, barRoom, 0, 4).Gap(6).Background(fillHover.Alpha(0))
		hovered := e.Hovered()
		// The commit gone to glows, then fades.
		lit := g.flash == cm.Hash && now.Sub(g.flashAt) < flashFor
		if lit {
			c.After(flashFor - now.Sub(g.flashAt))
		}
		glow := e.AnimateTo("flash", map[bool]float32{true: 1, false: 0}[lit], ui.Smooth)
		switch {
		case e.Pressed():
			e.Background(fillPressed)
		case hovered:
			e.Background(fillHover)
		case glow > 0:
			e.Background(accent.Alpha(.16 * glow))
		}
		// The commit's node swells under the pointer.
		swell := e.AnimateTo("swell", map[bool]float32{true: 1, false: 0}[hovered || lit], ui.Snappy)
		e.Transition(fade).Children(func() {
			ui.Box(c).Width(width).Height(h).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				if found != nil {
					a.drawDot(p, r, row, swell)
				} else {
					a.drawGraph(p, r, row, k, swell)
				}
			})
			// Top-aligned, so subject and hash sit at one height in every row.
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).AlignSelf(ui.Start).Padding(8, 0, 0, 0).Children(func() {
				subject := ui.Text(c, cm.Subject).FontSize(textBody).SingleLine().MinWidth(0)
				if isHead(refs) {
					subject.FontWeight(600)
				}
				ui.Row(c).Gap(6).MinWidth(0).Children(func() {
					a.hashButton(c, cm.Hash, cm.Short, now)
					ui.Text(c, cm.Author).SingleLine().Shrink(1).MinWidth(0).FontSize(textMicro).TextColor(muted)
					ui.Box(c).Grow(1)
					ui.Text(c, commitWhen(cm.Time, now)).FontSize(textMicro).TextColor(faint).SingleLine().Shrink(0).
						Tooltip(cm.Time.Format("2006-01-02 15:04:05"))
				})
				if len(refs) > 0 {
					ui.Row(c.Key("refs")).Gap(4).MinWidth(0).Clip().Children(func() {
						for r, ref := range refs {
							refChip(c, r, ref)
						}
					})
				}
			})
		}).Tooltip(cm.Subject).OnClick(func() { a.openCommit(cm) })
	}).Grow(1)
	if found == nil && lanes > 5 {
		list.RowWidth(width + 220)
	}
}

// hashButton is a commit's short hash; a click copies the whole, and it
// says so a moment.
func (a *App) hashButton(c *ui.Context, hash, short string, now time.Time) ui.Element {
	g := &a.graphUI
	copied := g.copied == hash && now.Sub(g.copiedAt) < copiedFor
	if copied {
		c.After(copiedFor - now.Sub(g.copiedAt))
	}
	e := ui.ButtonBase(c.Key("hash")).Label(T("Copy commit hash")).Tooltip(T("Copy commit hash")).Height(18).Padding(0, 4).Margin(0, -4, 0, -2).Gap(3).
		Radius(radiusSmall).TextColor(muted).Background(fillHover.Alpha(0)).Shrink(0)
	if e.Hovered() {
		e.Background(fillHover).TextColor(accentInk)
	}
	return e.Transition(fade).Children(func() {
		if copied {
			icon(c, "check").Size(10, 10).TextColor(green)
			ui.Text(c, T("Copied")).FontSize(textMicro).TextColor(green)
			return
		}
		ui.Text(c, short).Font(a.monoFont()).FontSize(textMicro)
	}).OnClick(func() {
		c.WriteClipboard(hash)
		g.copied, g.copiedAt = hash, c.Now()
	})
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
