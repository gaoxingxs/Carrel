package desktop

import (
	"path/filepath"
	"strings"

	"agentdesk/internal/gitrepo"
	"github.com/egoist/mygo/ui"
)

func (a *App) inspector(c *ui.Context) {
	ui.Column(c.Key("inspector")).Fill().Background(bgSide).MinWidth(0).BorderWidth(0, 0, 0, 1).BorderColor(border).Children(func() {
		p := a.state.Project(a.state.ActiveProject)
		ui.Row(c).Height(38).Shrink(0).Padding(0, 6, 0, 8).Gap(2).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
			for _, name := range []string{"文件", "变更", "图谱"} {
				e := ui.ButtonBase(c.Key(name)).Label(name).Height(38).PaddingX(9).Gap(6).Center().FontSize(12).TextColor(muted)
				if a.panel == name {
					e.TextColor(fg)
				} else if e.Hovered() {
					e.TextColor(fg.Mix(muted, .3))
				}
				e.Transition(fade).Children(func() {
					ui.Text(c, name)
					if name == "变更" && len(a.git.Changes) > 0 {
						ui.Textf(c, "%d", len(a.git.Changes)).FontSize(10).TextColor(accent).Padding(0, 5).Radius(7).Background(accent.Alpha(.14)).
							ContentTransition(ui.ContentTransition{Numeric: true})
					}
					if a.panel == name {
						ui.Box(c.Key("mark")).Absolute().Left(9).Right(9).Bottom(0).Height(2).Radius(1).Background(accent).
							IgnoreInput(true).Transition(ui.ElementTransition{Animation: &slide, Match: panelMark{}})
					}
				}).OnClick(func() { a.panel = name })
			}
			ui.Spacer(c)
			if a.panel == "文件" && p != nil {
				iconButton(c, "edit-roots", "folder", "编辑项目目录").OnClick(func() { a.editProject(a.state.ActiveProject) })
			}
			iconButton(c, "refresh", "refresh", "刷新 · "+shortcut("R")).OnClick(a.refresh)
		})
		if p == nil {
			a.emptyPanel(c, "folder", "项目文件将在这里显示")
			return
		}
		if a.panel != "文件" && len(p.Extra) > 0 {
			ui.Select(c.Key("git-root"), &a.root, p.Roots()).Label("Git 目录").Height(30).FontSize(11).Margin(10).OnChange(func() { a.git = gitrepo.Status{}; a.graph = nil; a.gitError = ""; a.loadGit() })
		}
		switch a.panel {
		case "变更":
			a.changesView(c)
		case "图谱":
			a.graphView(c)
		default:
			a.filesView(c)
		}
	})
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
			a.problemPanel(c, "folder", "无法打开主目录", msg, func() {
				button(c, "fix-root", "编辑项目").OnClick(func() { a.editProject(p.ID) })
			})
			return
		}
	}
	a.fileList.Key = func(i int) any { n := a.fileRows[i]; return treeKey(n.Root, n.Path) }
	ui.List(c.Key("files"), &a.fileList, len(a.fileRows), func(i int) {
		n := a.fileRows[i]
		k := treeKey(n.Root, n.Path)
		e := ui.ButtonBase(c.Key(k)).Label("文件 "+n.Root+"/"+n.Path).Height(26).Margin(0, 6).Padding(0, 8, 0, 6+float32(n.Depth)*14).Gap(6).Radius(5).Background(hover.Alpha(0))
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
				tag := "附加"
				if p := a.state.Project(a.state.ActiveProject); p != nil && n.Root == p.Root {
					tag = "主目录"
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
	}).Grow(1).Padding(6, 0)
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
		a.emptyPanel(c, "refresh", "读取变更…")
		return
	}
	if a.gitError != "" {
		title, detail := gitProblem(a.gitError)
		a.problemPanel(c, "branch", title, detail, nil)
		return
	}
	if len(a.git.Changes) == 0 {
		a.emptyPanel(c, "check", "工作区干净")
		return
	}
	ui.List(c.Key("changes"), nil, len(a.git.Changes), func(i int) {
		ch := a.git.Changes[i]
		ui.Row(c.Key(ch.Path)).Height(40).Padding(0, 6).Gap(2).Children(func() {
			status := ch.Worktree
			if status == " " {
				status = ch.Index
			}
			a.changeRow(c, ch, status).OnClick(func() { a.openDiff(ch) })
			if ch.Index != " " && ch.Index != "?" {
				iconButton(c, "unstage", "arrow", "取消暂存 "+ch.Path).OnClick(func() { a.changeIndex(ch, false) })
			}
			if ch.Worktree != " " {
				iconButton(c, "stage", "plus", "暂存 "+ch.Path).OnClick(func() { a.changeIndex(ch, true) })
			}
		})
	}).Grow(1).Padding(6, 0)
}

// graphColor is a lane's color in the palette in use.
func graphColor(i int) ui.Color {
	colors := []ui.Color{accent, green, yellow, ui.Hex("#b77fd0"), ui.Hex("#4e9fd6"), red}
	return colors[i%len(colors)]
}

func (a *App) graphView(c *ui.Context) {
	if a.loading && len(a.graph) == 0 {
		a.emptyPanel(c, "refresh", "读取提交…")
		return
	}
	if a.gitError != "" {
		title, detail := gitProblem(a.gitError)
		a.problemPanel(c, "branch", title, detail, nil)
		return
	}
	if len(a.graph) == 0 {
		a.emptyPanel(c, "branch", "还没有提交")
		return
	}
	ui.Row(c).Height(38).PaddingX(14).Children(func() {
		icon(c, "branch").Size(14, 14).TextColor(accent)
		ui.Text(c, strings.Split(a.git.Branch, "...")[0]).FontSize(11).TextColor(muted).MarginX(6).SingleLine().Grow(1)
		ui.Textf(c, "%d", len(a.graph)).FontSize(10).TextColor(muted)
	})
	ui.List(c.Key("graph"), nil, len(a.graph), func(i int) {
		row := a.graph[i]
		width := float32(max(2, row.Width))*13 + 10
		ui.Row(c.Key(row.Commit.Hash)).Height(61).Padding(0, 12, 0, 8).Gap(4).Children(func() {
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
		}).Tooltip(row.Commit.Hash + "\n" + row.Commit.Time.Format("2006-01-02 15:04"))
	}).Grow(1)
	ui.Text(c, "最近 160 条 · 所有本地引用").FontSize(9).TextColor(muted).Padding(10, 14)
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
