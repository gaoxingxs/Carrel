package desktop

import (
	"path/filepath"
	"slices"
	"strings"

	"agentdesk/internal/gitrepo"
	"agentdesk/internal/workspace"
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
		p := a.state.Project(a.state.ActiveProject)
		ui.Row(c).Height(36).Shrink(0).Padding(0, 2, 0, 4).Gap(2).Children(func() {
			for _, panel := range panelIcons {
				id, name := panel.id, T(panel.name)
				e := ui.ButtonBase(c.Key(id)).Label(name).Tooltip(name).Height(26).PaddingX(7).Gap(5).Center().Radius(6).TextColor(muted)
				if a.panel == id {
					e.TextColor(fg)
				} else if e.Hovered() {
					e.TextColor(fg).Background(fg.Alpha(.05))
				}
				e.Transition(fade).Children(func() {
					if a.panel == id {
						ui.Box(c.Key("mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(6).Background(selected).
							IgnoreInput(true).ZIndex(-1).Transition(ui.ElementTransition{Animation: &slide, Match: panelMark{}})
					}
					icon(c, panel.icon).Size(15, 15)
					if id == panelChanges && len(a.git.Changes) > 0 {
						ui.Textf(c, "%d", len(a.git.Changes)).FontSize(10).TextColor(accent).ContentTransition(ui.ContentTransition{Numeric: true})
					}
				}).OnClick(func() { a.panel = id })
			}
			ui.Spacer(c)
			if a.panel == panelFiles && p != nil {
				iconButton(c, "edit-roots", "folder", T("Edit project folders")).Size(26, 26).OnClick(func() { a.editProject(a.state.ActiveProject) })
			}
			if a.panel == panelChanges && p != nil || a.panel == panelGraph && a.commit != nil {
				ic, label := "tree", T("Group by folder")
				if a.state.ChangesTree {
					ic, label = "list", T("Show as a list")
				}
				iconButton(c, "change-layout", ic, label).Size(26, 26).OnClick(func() {
					a.state.ChangesTree = !a.state.ChangesTree
					a.save()
				})
			}
			iconButton(c, "refresh", "refresh", T("Refresh")+" · "+shortcut("R")).Size(26, 26).OnClick(a.refresh)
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
	ui.Row(c.Key("branch-line")).Height(28).Shrink(0).Padding(0, 8).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
		icon(c, "branch").Size(12, 12).TextColor(faint)
		ui.Text(c, name).Font(a.monoFont()).FontSize(11).TextColor(muted).SingleLine().Shrink(1).MinWidth(0).Tooltip(a.git.Branch)
		if sync != "" {
			ui.Text(c, sync).Font(a.monoFont()).FontSize(11).TextColor(faint).SingleLine().Shrink(0)
		}
		if n := len(a.git.Changes); n > 0 {
			ui.Textf(c, "±%d", n).Font(a.monoFont()).FontSize(11).TextColor(faint).Shrink(0)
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
		ui.Text(c, text).FontSize(12).TextColor(muted).TextAlign(ui.Center)
	})
}

// emptyIcon is the icon of an empty or problem state, on a soft tile.
func emptyIcon(c *ui.Context, ic string, col ui.Color) {
	ui.Box(c).Size(44, 44).Radius(12).Background(bgRaised.Alpha(.7)).Center().Children(func() { icon(c, ic).Size(20, 20).TextColor(col) })
}

func (a *App) filesView(c *ui.Context) {
	if p := a.state.Project(a.state.ActiveProject); p != nil {
		if msg := a.fileErrors[treeKey(p.Root, "")]; msg != "" {
			a.problemPanel(c, "folder", T("Can't open the main folder"), msg, func() {
				button(c, "fix-root", T("Edit project")).OnClick(func() { a.editProject(p.ID) })
			})
			return
		}
	}
	a.fileList.Key = func(i int) any { n := a.fileRows[i]; return treeKey(n.Root, n.Path) }
	ui.List(c.Key("files"), &a.fileList, len(a.fileRows), func(i int) {
		n := a.fileRows[i]
		k := treeKey(n.Root, n.Path)
		e := ui.ButtonBase(c.Key(k)).Label(Tf("File %s", n.Root+"/"+n.Path)).Height(24).Margin(0, 2).Padding(0, 8, 0, 6+float32(n.Depth)*14).Gap(6).Radius(5).Background(hover.Alpha(0))
		if e.Hovered() {
			e.Background(hover)
		}
		e.Transition(fade).Children(func() {
			if n.Dir {
				chev := icon(c, "chevron").Size(11, 11).TextColor(faint)
				turn := float32(0)
				if a.expanded[k] {
					turn = 90
				}
				chev.Rotate(chev.AnimateTo("turn", turn, ui.Snappy))
				icon(c, "folder").Size(14, 14).TextColor(muted)
			} else {
				ui.Box(c).Width(11)
				icon(c, "file").Size(14, 14).TextColor(fileColor(n.Name))
			}
			ui.Text(c, n.Name).SingleLine().Grow(1).FontSize(12)
			if n.Path == "" {
				tag := T("Extra")
				if p := a.state.Project(a.state.ActiveProject); p != nil && n.Root == p.Root {
					tag = T("Main")
				}
				ui.Text(c, tag).FontSize(9).TextColor(faint).Padding(0, 5).Radius(4).Border(1, border)
			}
			if a.fileLoading[k] {
				ui.Spinner(c).Size(10, 10)
			}
			if a.fileErrors[k] != "" {
				ui.Text(c, "!").TextColor(red).Tooltip(a.fileErrors[k])
			}
		})
		e.Tooltip(filepath.Join(n.Root, n.Path)).OnClick(func() {
			if n.Dir {
				a.toggleDir(n)
			} else {
				a.openFile(n.Root, n.Path)
			}
		})
	}).Grow(1).Padding(0, 0, 4, 0)
}
func fileColor(name string) ui.Color {
	switch filepath.Ext(name) {
	case ".go":
		return ui.Hex("#7dc8dc")
	case ".md":
		return accent
	case ".json", ".yaml", ".yml", ".toml":
		return yellow
	case ".ts", ".tsx", ".js":
		return ui.Hex("#85b4f5")
	default:
		return muted
	}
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
	}).Grow(1).Padding(0, 0, 4, 0)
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
	ui.List(c.Key("graph"), nil, len(a.graph), func(i int) {
		row := a.graph[i]
		width := float32(max(2, row.Width))*13 + 10
		e := ui.ButtonBase(c.Key(row.Commit.Hash)).Label(Tf("Commit %s", row.Commit.Subject)).Height(61).Padding(0, 12, 0, 8).Gap(4).Background(hover.Alpha(0))
		if e.Hovered() {
			e.Background(hover)
		}
		e.Transition(fade).Children(func() {
			ui.Box(c).Width(width).Height(61).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) { a.drawGraph(p, r, row, i) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				ui.Text(c, row.Commit.Subject).FontSize(12).SingleLine().Tooltip(row.Commit.Subject)
				ui.Row(c).Gap(6).Children(func() {
					ui.Text(c, row.Commit.Short).Font(a.monoFont()).FontSize(10).TextColor(accent)
					ui.Text(c, row.Commit.Author).SingleLine().Grow(1).FontSize(10).TextColor(muted)
				})
				if row.Commit.Refs != "" {
					ui.Text(c, row.Commit.Refs).FontSize(9).TextColor(green).SingleLine().Tooltip(row.Commit.Refs)
				}
			})
		}).Tooltip(row.Commit.Hash + "\n" + row.Commit.Time.Format("2006-01-02 15:04")).OnClick(func() { a.openCommit(row.Commit) })
	}).Grow(1)
}

func (a *App) drawGraph(p *ui.Painter, r ui.Rect, row gitrepo.GraphRow, index int) {
	x := func(l int) float32 { return r.X + 8 + float32(l)*13 }
	mid := r.Y + r.H/2
	if index > 0 {
		for _, e := range a.graph[index-1].Edges {
			col := graphColor(e.Color)
			path := (&ui.Path{}).MoveTo(x(e.To), r.Y).LineTo(x(e.To), mid)
			p.StrokePath(path, 1.5, col)
		}
	}
	for _, e := range row.Edges {
		col := graphColor(e.Color)
		path := (&ui.Path{}).MoveTo(x(e.From), mid).LineTo(x(e.To), r.Y+r.H)
		p.StrokePath(path, 1.5, col)
	}
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, 4.5), graphColor(row.Color))
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, 2), bgSide)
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
	ui.Select(c.Key("git-root"), &a.gitChoice, labels).Label(T("Git folder")).Height(30).FontSize(11).Margin(4, 4, 6, 4).OnChange(func() {
		if i := slices.Index(labels, a.gitChoice); i >= 0 {
			a.root = a.gitRoots[i]
			a.git, a.graph, a.commit, a.gitError = gitrepo.Status{}, nil, nil, ""
			a.loadGit()
		}
	})
}
