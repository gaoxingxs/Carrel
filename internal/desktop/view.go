package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	a.drain()
	a.markSeen()
	a.followTheme(c)
	c.SetTheme(a.theme)
	if c.Shortcut(ui.Cmd, ui.KeyJ) {
		a.nextAttention()
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.openSettings()
	}
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		a.toggleSplit()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) {
		a.editProject("")
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		a.createTerminal()
	}
	if c.Shortcut(ui.Cmd, ui.KeyB) {
		a.focusMode = !a.focusMode
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		a.refreshCatalog()
		a.refresh()
	}
	ui.Column(c.Key("app")).Fill().Background(bg).Children(func() {
		a.titleBar(c)
		if a.focusMode {
			a.center(c)
		} else {
			left := a.state.SidebarWidth
			right := a.state.CenterPercent
			ui.Split(c.Key("workspace-split"), &a.state.SidebarWidth, func() { a.sidebar(c) }, func() {
				if a.showRight {
					ui.SplitPercent(c.Key("inspector-split"), &a.state.CenterPercent, func() { a.center(c) }, func() { a.inspector(c) }).Fill().SplitReset(70)
				} else {
					a.center(c)
				}
			}).Grow(1).MinHeight(0).SplitReset(252)
			if left != a.state.SidebarWidth || right != a.state.CenterPercent {
				a.save()
			}
		}
		a.statusBar(c)
	})
	a.dialogs(c)
}

func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row(c.Key("titlebar")).Height(48).Shrink(0).Padding(0, bar.Right+14, 0, bar.Left+20).Gap(10).Background(bgSide).BorderWidth(0, 0, 1, 0).BorderColor(border).DragWindow().Children(func() {
		icon(c, "logo").Size(25, 25).TextColor(accent)
		ui.Text(c, "AgentDesk").FontSize(15).Bold().LetterSpacing(.3)
		ui.Text(c, "/").MarginX(6).TextColor(border)
		name := "工作台"
		if p := a.state.Project(a.state.ActiveProject); p != nil {
			name = p.Name
		}
		ui.Text(c, name).FontSize(12).TextColor(muted).SingleLine()
		ui.Spacer(c)
		if n := a.attentionCount(); n > 0 {
			label := fmt.Sprintf("%d 个需要你", n)
			e := ui.ButtonBase(c.Key("attention")).Label(label).Tooltip("下一个 · " + shortcut("J")).Height(26).PaddingX(10).Gap(6).Radius(13).Background(bgRaised)
			e.Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(yellow)
				ui.Text(c, label).FontSize(11).TextColor(yellow)
			}).OnClick(a.nextAttention)
		}
		iconButton(c, "focus", "terminal", "专注模式 · "+shortcut("B")).OnClick(func() { a.focusMode = !a.focusMode })
		iconButton(c, "right", "panel", "显示 / 隐藏文件面板").OnClick(func() { a.showRight = !a.showRight })
	})
}

func (a *App) sidebar(c *ui.Context) {
	ui.Column(c.Key("sidebar")).Fill().Background(bgSide).Children(func() {
		ui.Row(c).Height(56).Padding(0, 16).Gap(8).Children(func() {
			ui.Text(c, "工作区").Bold().FontSize(12).TextColor(muted)
			ui.Textf(c, "%d", len(a.state.Projects)).FontSize(11).TextColor(muted)
			ui.Spacer(c)
			iconButton(c, "add-project", "plus", "添加项目").OnClick(func() { a.editProject("") })
		})
		ui.TextInput(c.Key("session-filter"), &a.search).Placeholder("搜索项目或会话").Label("搜索项目或会话").Height(32).Margin(0, 14, 12, 14).FontSize(12)
		rows := a.sidebarRows()
		a.sideList.Key = func(i int) any {
			r := rows[i]
			if r.Project != nil {
				return "p-" + r.Project.ID
			}
			if r.Session != nil {
				return "s-" + r.Session.ID
			}
			return i
		}
		ui.List(c.Key("projects"), &a.sideList, len(rows), func(i int) {
			r := rows[i]
			if r.Project != nil {
				a.projectHeader(c, *r.Project, r.Count)
			} else if r.Session != nil {
				a.sessionRow(c, *r.Session)
			} else {
				ui.Text(c, "暂无会话").FontSize(11).TextColor(muted).Padding(10, 36)
			}
		}).Grow(1).Padding(0, 10).Gap(3).Children(func() {
			if len(rows) == 0 {
				ui.Text(c, "没有匹配的项目或会话").FontSize(12).TextColor(muted).Padding(14, 8)
			}
		})
		ui.Column(c).Padding(12).Gap(10).Children(func() {
			ui.PrimaryButton(c.Key("new-session"), "").Height(36).Radius(8).Children(func() {
				icon(c, "plus")
				ui.Text(c, "新建终端").Grow(1)
				ui.Text(c, shortcut("N")).FontSize(10).Opacity(.65)
			}).OnClick(a.createTerminal)
			ui.Row(c).Children(func() {
				iconButton(c, "settings", "settings", "设置 · "+shortcut(",")).OnClick(a.openSettings)
				ui.Spacer(c)
			})
		})
	})
}

type sidebarRow struct {
	Project *workspace.Project
	Session *workspace.Session
	Count   int
}

// sidebarRows lists projects and their sessions, most recent first. It runs
// every frame, so it reuses its buffers and points into the state.
func (a *App) sidebarRows() []sidebarRow {
	query := strings.ToLower(a.search)
	order := a.sessionOrder[:0]
	for i := range a.state.Sessions {
		order = append(order, i)
	}
	sessions := a.state.Sessions
	slices.SortStableFunc(order, func(x, y int) int { return sessions[y].Updated.Compare(sessions[x].Updated) })
	a.sessionOrder = order
	rows := a.rows[:0]
	for i := range a.state.Projects {
		p := &a.state.Projects[i]
		all := query == "" || strings.Contains(strings.ToLower(p.Name), query)
		header := len(rows)
		rows = append(rows, sidebarRow{Project: p})
		count := 0
		for _, j := range order {
			s := &sessions[j]
			if s.ProjectID != p.ID || (!all && !strings.Contains(strings.ToLower(s.Name+" "+s.Agent), query)) {
				continue
			}
			count++
			if !a.collapsed[p.ID] {
				rows = append(rows, sidebarRow{Session: s})
			}
		}
		if count == 0 && !all {
			rows = rows[:header]
			continue
		}
		rows[header].Count = count
		if count == 0 && !a.collapsed[p.ID] {
			rows = append(rows, sidebarRow{})
		}
	}
	a.rows = rows
	return rows
}

func (a *App) projectHeader(c *ui.Context, p workspace.Project, count int) {
	ui.Column(c.Key(p.ID)).Gap(3).Children(func() {
		e := ui.ButtonBase(c.Key("project")).Label("项目 "+p.Name).Height(34).Padding(0, 8).Gap(8).Radius(6)
		if p.ID == a.state.ActiveProject {
			e.Background(bgRaised)
		} else if e.Hovered() {
			e.Background(bgRaised)
		}
		e.Children(func() {
			ic := icon(c, "chevron").Size(12, 12).TextColor(muted)
			if !a.collapsed[p.ID] {
				ic.Rotate(90)
			}
			icon(c, "folder").TextColor(accent)
			ui.Text(c, p.Name).SingleLine().Grow(1).FontSize(12).Bold()
			ui.Textf(c, "%d", count).FontSize(10).TextColor(muted)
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
			if m.Item("编辑项目").Chosen() {
				a.editProject(p.ID)
			}
			if m.Item("移除项目").Chosen() {
				a.removeProject(p.ID)
			}
		})
	})
}

func (a *App) sessionRow(c *ui.Context, s workspace.Session) {
	e := ui.ButtonBase(c.Key(s.ID)).Label("会话 "+s.Name).Height(48).Padding(6, 10).Margin(0, 0, 0, 12).Radius(7).Gap(10)
	if a.sessionSelected(s.ID) {
		e.Background(selected).BorderWidth(0, 0, 0, 2).BorderColor(accent)
	} else if e.Hovered() {
		e.Background(bgRaised)
	}
	e.Children(func() {
		agentIcon(c, s.Agent, 27)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, s.Name).SingleLine().FontSize(12)
			// What the agent needs from the person replaces when it last worked.
			sub, col := humanTime(s.Updated), muted
			if _, l := a.sessionTerminal(s.ID); l != nil && l.Running && l.Status.needsYou() {
				sub = l.Status.describe()
				if c, ok := l.Status.color(); ok {
					col = c
				}
			}
			ui.Text(c, sub).FontSize(10).TextColor(col).SingleLine()
		})
		if _, l := a.sessionTerminal(s.ID); l != nil && l.Running {
			if _, ok := l.Status.color(); ok {
				statusDot(c, l.Status, 7)
			} else {
				ui.Box(c).Size(5, 5).Radius(3).Background(green)
			}
		}
	})
	e.OnClick(func() { a.selectSession(s.ID) })
	e.ContextMenu(func(m *ui.Menu) {
		_, running := a.sessionTerminal(s.ID)
		if s.Baseline != "" && m.Item("查看改动").Chosen() {
			a.reviewChanges(s.ID)
		}
		if m.Item("重命名").Chosen() {
			a.renameID = s.ID
			a.renameText = s.Name
			a.renameOpen = true
		}
		if m.Item("停止进程").Disabled(running == nil || !running.Running).Chosen() {
			a.ask("停止这个会话的进程？终端历史会保存。", func() { a.closeSession(s.ID) })
		}
		if m.Item(resumeLabel(s)).Disabled(running != nil && running.Running).Chosen() {
			a.restartSession(s.ID)
		}
	})
}

func (a *App) center(c *ui.Context) {
	ui.Column(c.Key("center")).Fill().Grow(1).MinWidth(0).MinHeight(0).Background(bgCenter).Children(func() {
		s := a.terminalInfo(a.state.ActiveSession)
		ui.Row(c.Key("terminal-header")).Height(43).Shrink(0).Padding(0, 16).Gap(9).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
			icon(c, "terminal").TextColor(accent)
			name := "终端"
			if s != nil {
				name = a.terminalTitle(s.ID, s.Name)
			}
			ui.Text(c, name).FontSize(12).SingleLine().Grow(1)
			if s != nil {
				l := a.live[s.ID]
				if l != nil && l.Running {
					iconButton(c, "stop", "stop", "停止会话").OnClick(func() {
						id := s.ID
						a.ask("关闭当前终端并停止进程？", func() { a.closeTerminal(id) })
					})
				} else {
					if a.state.Session(s.ID) != nil {
						button(c, "restart", resumeLabel(*s)).OnClick(func() { a.restartSession(s.ID) })
					}
				}
			}
			iconButton(c, "agent", "spark", "启动 Agent…").OnClick(a.newSessionForm)
			iconButton(c, "new", "plus", "新建终端").OnClick(a.createTerminal)
		})
		a.terminalTabBar(c)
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
		} else {
			ui.Column(c).Grow(1).Center().Gap(16).Children(func() {
				icon(c, "terminal").Size(32, 32).TextColor(muted)
				text := "此会话未运行"
				if s.ExternalID != "" {
					text = "已发现本地 Agent 对话"
				}
				ui.Text(c, text).TextColor(muted)
				ui.PrimaryButton(c, resumeLabel(*s)).OnClick(func() { a.restartSession(s.ID) })
			})
		}
	})
}

func (a *App) welcome(c *ui.Context) {
	ui.Column(c.Key("welcome")).Grow(1).FillWidth().Center().Gap(18).Children(func() {
		ui.Box(c).Size(76, 76).Radius(22).Background(bgRaised).Border(1, border).Center().Children(func() { icon(c, "logo").Size(43, 43).TextColor(accent) })
		ui.Text(c, "让每个 Agent，各就其位。").FontSize(26).Bold().Margin(10, 0, 0, 0)
		ui.Text(c, "一个工作区，所有终端。").FontSize(13).TextColor(muted)
		ui.Row(c).Gap(12).Margin(6, 0, 10, 0).Children(func() {
			for _, name := range agentNames[:5] {
				agentIcon(c, name, 36)
			}
		})
		if a.state.Project(a.state.ActiveProject) == nil {
			ui.PrimaryButton(c, "添加第一个项目").Height(40).PaddingX(22).OnClick(func() { a.editProject("") })
		} else {
			ui.PrimaryButton(c, "打开终端").Height(40).PaddingX(24).OnClick(a.createTerminal)
		}
		ui.Row(c).Gap(24).Margin(22, 0, 0, 0).Children(func() {
			ui.Text(c, shortcut("N")+"   新建终端").FontSize(11).TextColor(muted)
			ui.Text(c, shortcut("B")+"   专注模式").FontSize(11).TextColor(muted)
		})
	})
}

func (a *App) previewView(c *ui.Context) {
	p := a.preview
	ui.Row(c).Height(36).Padding(0, 18).Gap(8).Background(bgRaised).Children(func() {
		icon(c, "file").TextColor(accent)
		ui.Text(c, p.Title).FontSize(12).SingleLine().Grow(1)
		ui.Text(c, "只读").FontSize(10).TextColor(muted)
		iconButton(c, "preview-close", "close", "返回终端").OnClick(func() { a.preview = nil; a.previewRequest++ })
	})
	ui.List(c.Key("preview-"+p.Title), nil, len(p.Lines), func(i int) {
		line := p.Lines[i]
		col := fg
		if p.Diff {
			if strings.HasPrefix(line, "+") {
				col = green
			} else if strings.HasPrefix(line, "-") {
				col = red
			} else if strings.HasPrefix(line, "@@") {
				col = accent
			}
		}
		ui.Row(c).Height(22).Gap(16).Padding(0, 16).Children(func() {
			ui.Textf(c, "%d", i+1).Width(36).TextAlign(ui.End).Font(codeFont).FontSize(11).TextColor(muted)
			ui.Text(c, line).SingleLine().Font(codeFont).FontSize(12).TextColor(col)
		})
	}).Grow(1).RowWidth(1400).Padding(12, 0)
}

func (a *App) statusBar(c *ui.Context) {
	ui.Row(c.Key("statusbar")).Height(27).Shrink(0).Padding(0, 16).Gap(8).Background(bgSide).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
		icon(c, "branch").Size(12, 12).TextColor(muted)
		ui.Text(c, a.statusText()).FontSize(10).TextColor(muted).SingleLine().MaxWidth(340)
		if a.message != "" && time.Now().Before(a.messageUntil) {
			ui.Text(c, a.message).FontSize(10).TextColor(yellow).SingleLine().Grow(1).Tooltip(a.message)
		} else {
			ui.Spacer(c)
		}
		if p := a.state.Project(a.state.ActiveProject); p != nil {
			ui.Text(c, filepath.Base(p.Root)).FontSize(10).TextColor(muted)
		}
		ui.Box(c).Size(4, 4).Radius(2).Background(green)
		running := 0
		for _, l := range a.live {
			if l.Running {
				running++
			}
		}
		label := "就绪"
		if running > 0 {
			label = fmt.Sprintf("%d 个运行中", running)
		}
		ui.Text(c, label).FontSize(10).TextColor(muted)
	})
}
