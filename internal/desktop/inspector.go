package desktop

import (
	"fmt"
	"path/filepath"
	"strings"

	"agentdesk/internal/gitrepo"
	"github.com/egoist/mygo/ui"
)

func (a *App) inspector(c *ui.Context) {
	ui.Column(c.Key("inspector")).Fill().Background(bgSide).MinWidth(0).Children(func() {
		ui.Row(c).Height(43).Shrink(0).Padding(0, 10).Gap(2).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
			for _, name := range []string{"文件", "变更", "图谱"} {
				label := name
				if name == "变更" && len(a.git.Changes) > 0 {
					label = fmt.Sprintf("变更 %d", len(a.git.Changes))
				}
				e := ui.ButtonBase(c.Key(name)).Label(name).Height(43).PaddingX(10).Center().FontSize(12).TextColor(muted)
				if a.panel == name {
					e.TextColor(fg).BorderWidth(0, 0, 2, 0).BorderColor(accent)
				}
				e.Children(func() { ui.Text(c, label) }).OnClick(func() { a.panel = name })
			}
			ui.Spacer(c)
			iconButton(c, "refresh", "refresh", "刷新 · "+shortcut("R")).OnClick(a.refresh)
		})
		p := a.state.Project(a.state.ActiveProject)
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
		icon(c, ic).Size(28, 28).TextColor(muted)
		ui.Text(c, text).FontSize(12).TextColor(muted).TextAlign(ui.Center)
	})
}

func (a *App) filesView(c *ui.Context) {
	a.fileList.Key = func(i int) any { n := a.fileRows[i]; return treeKey(n.Root, n.Path) }
	ui.List(c.Key("files"), &a.fileList, len(a.fileRows), func(i int) {
		n := a.fileRows[i]
		k := treeKey(n.Root, n.Path)
		e := ui.ButtonBase(c.Key(k)).Label("文件 "+n.Root+"/"+n.Path).Height(30).Padding(0, 12, 0, 12+float32(n.Depth)*15).Gap(7)
		if e.Hovered() {
			e.Background(bgRaised)
		}
		e.Children(func() {
			if n.Dir {
				chev := icon(c, "chevron").Size(11, 11).TextColor(muted)
				if a.expanded[k] {
					chev.Rotate(90)
				}
				icon(c, "folder").Size(15, 15).TextColor(accent)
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
				ui.Text(c, tag).FontSize(9).TextColor(muted)
			}
			if a.fileLoading[k] {
				ui.Text(c, "…").TextColor(muted)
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
	}).Grow(1).Padding(10, 0)
	ui.Row(c).Height(32).PaddingX(14).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
		ui.Text(c, fmt.Sprintf("%d 个目录", len(a.state.Project(a.state.ActiveProject).Roots()))).FontSize(10).TextColor(muted)
		ui.Spacer(c)
		iconButton(c, "edit-roots", "settings", "编辑项目目录").OnClick(func() { a.editProject(a.state.ActiveProject) })
	})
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
	if a.loading && len(a.git.Changes) == 0 {
		a.emptyPanel(c, "refresh", "读取变更…")
		return
	}
	if a.gitError != "" {
		a.emptyPanel(c, "branch", "此目录无法读取 Git 信息")
		ui.Text(c, a.gitError).FontSize(10).TextColor(muted).Padding(12)
		return
	}
	if len(a.git.Changes) == 0 {
		a.emptyPanel(c, "check", "工作区干净")
		return
	}
	ui.Row(c).Height(38).Padding(0, 14).Children(func() {
		ui.Text(c, "工作区变更").FontSize(11).TextColor(muted)
		ui.Spacer(c)
		ui.Textf(c, "%d", len(a.git.Changes)).FontSize(11).TextColor(accent)
	})
	ui.List(c.Key("changes"), nil, len(a.git.Changes), func(i int) {
		ch := a.git.Changes[i]
		ui.Row(c.Key(ch.Path)).Height(42).Padding(0, 10).Gap(4).Children(func() {
			e := ui.ButtonBase(c.Key("diff")).Label("差异 "+ch.Path).Grow(1).MinWidth(0).Padding(5, 4).Gap(8).Radius(5)
			if e.Hovered() {
				e.Background(bgRaised)
			}
			e.Children(func() {
				status := ch.Worktree
				if status == " " {
					status = ch.Index
				}
				col := yellow
				if strings.ContainsAny(status, "A?") {
					col = green
				} else if status == "D" {
					col = red
				}
				ui.Text(c, status).Width(16).Font(codeFont).Bold().FontSize(12).TextColor(col)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, filepath.Base(ch.Path)).FontSize(12).SingleLine()
					if dir := filepath.Dir(ch.Path); dir != "." {
						ui.Text(c, dir).FontSize(9).SingleLine().TextColor(muted)
					}
				})
			}).OnClick(func() { a.openDiff(ch) })
			if ch.Index != " " && ch.Index != "?" {
				iconButton(c, "unstage", "arrow", "取消暂存 "+ch.Path).OnClick(func() { a.changeIndex(ch, false) })
			}
			if ch.Worktree != " " {
				iconButton(c, "stage", "plus", "暂存 "+ch.Path).OnClick(func() { a.changeIndex(ch, true) })
			}
		})
	}).Grow(1)
}

var graphColors = []ui.Color{accent, green, yellow, ui.Hex("#d8a9e3"), ui.Hex("#80bce3"), red}

func (a *App) graphView(c *ui.Context) {
	if a.loading && len(a.graph) == 0 {
		a.emptyPanel(c, "refresh", "读取提交…")
		return
	}
	if a.gitError != "" {
		a.emptyPanel(c, "branch", "此目录无法读取 Git 信息")
		ui.Text(c, a.gitError).FontSize(10).TextColor(muted).Padding(12)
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
					ui.Text(c, row.Commit.Short).Font(codeFont).FontSize(10).TextColor(accent)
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
			col := graphColors[e.Color%len(graphColors)]
			path := (&ui.Path{}).MoveTo(x(e.To), r.Y).LineTo(x(e.To), mid)
			p.StrokePath(path, 1.5, col)
		}
	}
	for _, e := range row.Edges {
		col := graphColors[e.Color%len(graphColors)]
		path := (&ui.Path{}).MoveTo(x(e.From), mid).LineTo(x(e.To), r.Y+r.H)
		p.StrokePath(path, 1.5, col)
	}
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, 4.5), graphColors[row.Color%len(graphColors)])
	p.FillPath((&ui.Path{}).Circle(x(row.Lane), mid, 2), bgSide)
}
