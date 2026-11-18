package desktop

import (
	"path/filepath"
	"slices"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// The inspector's panels.
const (
	panelFiles   = "files"
	panelChanges = "changes"
	panelGraph   = "graph"
)

// panelIcons are the inspector's panels, by the icon each shows.
var panelIcons = []struct{ id, name, icon string }{{panelFiles, "Files", "files"}, {panelChanges, "Changes", "changes"}, {panelGraph, "Graph", "branch"}}

func (a *App) inspector(c *ui.Context) {
	card(ui.Column(c.Key("inspector")).Fill().MinWidth(0), bgSide).Children(func() {
		p := a.currentProject()
		ui.Row(c).Height(heightBar).Shrink(0).Padding(0, 2, 0, 4).Gap(2).Children(func() {
			for _, panel := range panelIcons {
				id, name := panel.id, T(panel.name)
				e := ui.ButtonBase(c.Key(id)).Label(name).Tooltip(name).Height(heightSmall).PaddingX(8).Gap(6).Center().Radius(radiusControl).TextColor(muted)
				if a.panel == id {
					e.TextColor(fg)
				} else if e.Hovered() {
					e.TextColor(fg).Background(fillHover)
				}
				e.Transition(fade).Children(func() {
					if a.panel == id {
						ui.Box(c.Key("mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(radiusControl).Background(fillSelected).
							IgnoreInput(true).ZIndex(-1).Transition(ui.ElementTransition{Animation: &slide, Match: panelMark{}})
					}
					icon(c, panel.icon).Size(15, 15)
					if id == panelChanges && len(a.git.Changes) > 0 {
						ui.Textf(c, "%d", len(a.git.Changes)).FontSize(textMicro).TextColor(accentInk).ContentTransition(ui.ContentTransition{Numeric: true})
					}
				}).OnClick(func() { a.panel = id })
			}
			ui.Spacer(c)
			if a.panel == panelFiles && p != nil {
				iconButton(c, "new-file", "file-plus", T("New file")).Size(heightSmall, heightSmall).OnClick(func() { a.newHere(false) })
				iconButton(c, "new-folder", "folder-plus", T("New folder")).Size(heightSmall, heightSmall).OnClick(func() { a.newHere(true) })
			}
			if a.panel == panelChanges && p != nil || a.panel == panelGraph && a.commit != nil {
				ic, label := "tree", T("Group by folder")
				if a.state.ChangesTree {
					ic, label = "list", T("Show as a list")
				}
				iconButton(c, "change-layout", ic, label).Size(heightSmall, heightSmall).OnClick(func() {
					a.state.ChangesTree = !a.state.ChangesTree
					a.save()
				})
			}
			iconButton(c, "refresh", "refresh", T("Refresh")+" · "+shortcut("R")).Size(heightSmall, heightSmall).OnClick(a.refresh)
		})
		if p == nil {
			a.emptyPanel(c, "folder", T("Project files show here"))
			return
		}
		if a.panel != panelFiles && len(a.gitRoots) > 1 {
			a.repoSelect(c, *p)
		}
		ui.Column(c.Key("panel")).Grow(1).MinHeight(0).Children(func() {
			switch a.panel {
			case panelChanges:
				a.changesView(c)
			case panelGraph:
				a.graphView(c)
			default:
				a.filesView(c)
			}
		})
		a.branchLine(c)
	})
}

// branchLine is where the project's Git stands: the branch, how far it is
// from its upstream, and how many files changed.
func (a *App) branchLine(c *ui.Context) {
	name, sync := a.statusText(), ""
	if a.git.Branch != "" && !a.loading && a.gitError == "" {
		name, sync = branchParts(a.git.Branch)
	}
	paneBar(c, "branch-line").Gap(6).Children(func() {
		// Where the sidebar's buttons have their icons.
		icon(c, "branch").Size(14, 14).Margin(0, 0, 0, 6).TextColor(faint)
		ui.Text(c, name).Font(a.monoFont()).FontSize(textSmall).TextColor(muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(a.git.Branch)
		if sync != "" {
			ui.Text(c, sync).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).SingleLine().Shrink(0)
		}
		if n := len(a.git.Changes); n > 0 {
			ui.Textf(c, "±%d", n).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).Shrink(0)
		}
	})
}

// branchParts splits Git's branch line, "main...origin/main [ahead 1,
// behind 2]", into the branch and arrows for ahead and behind.
func branchParts(line string) (name, sync string) {
	name, rest, _ := strings.Cut(line, " [")
	name, _, _ = strings.Cut(name, "...")
	rest = strings.TrimSuffix(rest, "]")
	for _, part := range strings.Split(rest, ", ") {
		if n, ok := strings.CutPrefix(part, "ahead "); ok {
			sync += "↑" + n + " "
		} else if n, ok := strings.CutPrefix(part, "behind "); ok {
			sync += "↓" + n + " "
		}
	}
	return name, strings.TrimSpace(sync)
}

func (a *App) emptyPanel(c *ui.Context, ic, text string) {
	ui.Column(c).Grow(1).FillWidth().Center().Gap(12).Padding(20).Children(func() {
		emptyIcon(c, ic, muted)
		ui.Text(c, text).FontSize(textBody).TextColor(muted).TextAlign(ui.Center)
	})
}

// emptyIcon is the icon of an empty or problem state, on a soft tile.
func emptyIcon(c *ui.Context, ic string, col ui.Color) {
	ui.Box(c).Size(44, 44).Radius(radiusDialog).Background(bgRaised.Alpha(.7)).Center().Children(func() { icon(c, ic).Size(20, 20).TextColor(col) })
}

func (a *App) changesView(c *ui.Context) {
	scoped := a.reviewSession()
	if scoped != nil {
		a.scopeBar(c, scoped)
		if a.changeScope == "session" {
			a.sessionChangesView(c)
			return
		}
	} else {
		a.changeScope = ""
	}
	if a.loading && len(a.git.Changes) == 0 {
		a.emptyPanel(c, "refresh", T("Reading changes…"))
		return
	}
	if a.gitError != "" {
		title, detail := gitProblem(a.gitError)
		a.problemPanel(c, "branch", title, detail, nil)
		return
	}
	if len(a.git.Changes) == 0 {
		a.emptyPanel(c, "check", T("Nothing changed"))
		return
	}
	if a.state.ChangesTree {
		a.changeTreeView(c, "change-tree", "", &a.changeTree, &a.changeList, a.git.Changes, func(ch gitrepo.Change, indent float32) {
			ui.Row(c.Key(ch.Path)).Height(26).Padding(0, 2).Gap(2).Children(func() {
				status := ch.Worktree
				if status == " " {
					status = ch.Index
				}
				a.changeLine(c, ch, status, indent).OnClick(func() { a.openDiff(ch) })
				a.indexButtons(c, ch, 24)
			})
		})
		return
	}
	ui.List(c.Key("changes"), nil, len(a.git.Changes), func(i int) {
		ch := a.git.Changes[i]
		ui.Row(c.Key(ch.Path)).Height(36).Padding(0, 2).Gap(2).Children(func() {
			status := ch.Worktree
			if status == " " {
				status = ch.Index
			}
			a.changeRow(c, ch, status).OnClick(func() { a.openDiff(ch) })
			a.indexButtons(c, ch, 28)
		})
	}).Grow(1).Padding(0, barRoom, 4, 0)
}

// graphColor is a lane's color in the palette in use.
func graphColor(i int) ui.Color {
	colors := []ui.Color{accent, green, yellow, ui.Hex("#b77fd0"), ui.Hex("#4e9fd6"), red}
	return colors[i%len(colors)]
}

func (a *App) graphView(c *ui.Context) {
	if a.graphStale && !a.loading {
		a.loadGit()
	}
	if a.commit != nil {
		a.commitPanel(c, a.commit)
		return
	}
	if a.loading && len(a.graph) == 0 {
		a.emptyPanel(c, "refresh", T("Reading commits…"))
		return
	}
	if a.gitError != "" {
		title, detail := gitProblem(a.gitError)
		a.problemPanel(c, "branch", title, detail, nil)
		return
	}
	if len(a.graph) == 0 {
		a.emptyPanel(c, "branch", T("No commits yet"))
		return
	}
	// Keep every lane at the same x across rows, including incoming lanes
	// which disappear at a root. A wide graph can scroll horizontally.
	lanes := 2
	for _, row := range a.graph {
		lanes = max(lanes, row.Width)
	}
	width := float32(lanes)*18 + 12
	list := ui.List(c.Key("graph"), nil, len(a.graph), func(i int) {
		row := a.graph[i]
		e := ui.ButtonBase(c.Key(row.Commit.Hash)).Label(Tf("Commit %s", row.Commit.Subject)).Height(68).Padding(0, barRoom, 0, 4).Gap(6).Background(fillHover.Alpha(0))
		if e.Hovered() {
			e.Background(fillHover)
		}
		e.Transition(fade).Children(func() {
			ui.Box(c).Width(width).Height(68).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) { a.drawGraph(p, r, row, i) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Text(c, row.Commit.Subject).FontSize(textBody).SingleLine().Tooltip(row.Commit.Subject)
				ui.Row(c).Gap(6).Children(func() {
					ui.Text(c, row.Commit.Short).Font(a.monoFont()).FontSize(textMicro).TextColor(accentInk)
					ui.Text(c, row.Commit.Author).SingleLine().Grow(1).FontSize(textMicro).TextColor(muted)
				})
				if row.Commit.Refs != "" {
					ui.Row(c).Gap(4).MinWidth(0).Children(func() {
						icon(c, "branch").Size(11, 11).TextColor(green)
						ui.Text(c, row.Commit.Refs).FontSize(textMicro).TextColor(green).SingleLine().MinWidth(0).Shrink(1).
							Padding(1, 5).Radius(radiusSmall).Background(green.Alpha(.1)).Tooltip(row.Commit.Refs)
					})
				}
			})
		}).Tooltip(row.Commit.Hash + "\n" + row.Commit.Time.Format("2006-01-02 15:04")).OnClick(func() { a.openCommit(row.Commit) })
	}).Grow(1)
	if lanes > 5 {
		list.RowWidth(width + 220)
	}
}

func (a *App) drawGraph(p *ui.Painter, r ui.Rect, row gitrepo.GraphRow, index int) {
	x := func(l int) float32 { return r.X + 9 + float32(l)*18 }
	mid := r.Y + r.H/2
	if index > 0 {
		for _, e := range a.graph[index-1].Edges {
			col := graphColor(e.Color)
			path := (&ui.Path{}).MoveTo(x(e.To), r.Y).LineTo(x(e.To), mid)
			p.StrokePath(path, 2, col)
		}
	}
	for _, e := range row.Edges {
		col := graphColor(e.Color)
		path := (&ui.Path{}).MoveTo(x(e.From), mid)
		if e.From == e.To {
			path.LineTo(x(e.To), r.Y+r.H)
		} else {
			path.CubeTo(x(e.From), mid+r.H*.3, x(e.To), mid+r.H*.2, x(e.To), r.Y+r.H)
		}
		p.StrokePath(path, 2, col)
	}
	radius := float32(4.5)
	if len(row.Commit.Parents) > 1 {
		radius = 6
	}
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, radius+1.5), bgSide)
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, radius), graphColor(row.Color))
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, radius-2.5), bgSide)
}

// indexButtons stage a change, or take it out of the index.
func (a *App) indexButtons(c *ui.Context, ch gitrepo.Change, size float32) {
	if ch.Index != " " && ch.Index != "?" {
		iconButton(c, "unstage", "arrow", Tf("Unstage %s", ch.Path)).Size(size, size).OnClick(func() { a.changeIndex(ch, false) })
	}
	if ch.Worktree != " " {
		iconButton(c, "stage", "plus", Tf("Stage %s", ch.Path)).Size(size, size).OnClick(func() { a.changeIndex(ch, true) })
	}
}

// repoSelect chooses the repository the Git panels show, among the
// project's folders and those right under a folder in no repository.
func (a *App) repoSelect(c *ui.Context, p workspace.Project) {
	labels := make([]string, len(a.gitRoots))
	for i, r := range a.gitRoots {
		labels[i] = filepath.Base(r)
		if !slices.ContainsFunc(p.Roots(), func(root string) bool { return workspace.SamePath(root, r) }) {
			labels[i] = filepath.Base(filepath.Dir(r)) + "/" + labels[i]
		}
		if workspace.SamePath(r, a.root) {
			a.gitChoice = labels[i]
		}
	}
	dropdown(c, "git-root", &a.gitChoice, labels).Label(T("Git folder")).Height(heightRow).FontSize(textSmall).Margin(4, 4, 6, 4).OnChange(func() {
		if i := slices.Index(labels, a.gitChoice); i >= 0 {
			a.root = a.gitRoots[i]
			a.gitTop = ""
			a.reviewRequest++
			a.review = sessionChanges{}
			a.git, a.graph, a.commit, a.gitError = gitrepo.Status{}, nil, nil, ""
			a.loadGit()
		}
	})
}
