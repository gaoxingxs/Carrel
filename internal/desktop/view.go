package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func (a *App) view(c *ui.Context) {
	a.drain()
	a.releaseDocuments()
	a.markSeen()
	a.followTheme(c)
	c.SetTheme(a.theme)
	a.shortcuts(c)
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

// titleBar: where the person is on the left, the command search in the
// middle, the window's own toggles on the right.
func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row(c.Key("titlebar")).Height(40).Shrink(0).Padding(0, bar.Right+8, 0, bar.Left+14).Gap(12).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(border).DragWindow().Children(func() {
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(9).Children(func() {
			icon(c, "logo").Size(18, 18).TextColor(accent)
			if p := a.state.Project(a.state.ActiveProject); p != nil {
				ui.Text(c, p.Name).FontSize(13).FontWeight(600).SingleLine().ContentTransition(ui.ContentTransition{})
				if b := a.branch(); b != "" {
					ui.Row(c).Gap(4).Padding(2, 7).Radius(5).Background(bgRaised).Shrink(1).MinWidth(0).Children(func() {
						icon(c, "branch").Size(11, 11).TextColor(muted)
						ui.Text(c, b).FontSize(11).TextColor(muted).SingleLine()
					})
				}
			} else {
				ui.Text(c, "AgentDesk").FontSize(13).FontWeight(600)
			}
		})
		a.searchButton(c)
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Justify(ui.End).Children(func() {
			if n := a.attentionCount(); n > 0 {
				label := fmt.Sprintf("%d 个需要你", n)
				e := ui.ButtonBase(c.Key("attention")).Label(label).Tooltip("下一个 · "+shortcut("J")).Height(24).PaddingX(9).Gap(6).Radius(12).Margin(0, 6, 0, 0).Background(yellow.Alpha(.14))
				appear(c, e, ui.Pose{Scale: .85, Fade: 1})
				e.Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(yellow)
					ui.Text(c, label).FontSize(11).TextColor(yellow).ContentTransition(ui.ContentTransition{Numeric: true})
				}).OnClick(a.nextAttention)
			}
			if len(a.projectTabs()) > 1 {
				iconButton(c, "split", "split", "分屏 · "+shortcut("\\")).OnClick(a.toggleSplit)
			}
			iconButton(c, "focus", "focus", "专注模式 · "+shortcut("B")).OnClick(func() { a.focusMode = !a.focusMode })
			iconButton(c, "right", "panel", "显示 / 隐藏文件面板").OnClick(func() { a.showRight = !a.showRight })
			iconButton(c, "settings", "settings", "设置 · "+cmdShortcut(",")).OnClick(a.openSettings)
		})
	})
}

// searchButton opens the command palette, and says how to from the keyboard.
func (a *App) searchButton(c *ui.Context) {
	e := ui.ButtonBase(c.Key("search")).Label("命令面板").Height(28).Width(380).Shrink(1).MinWidth(160).Padding(0, 6, 0, 10).Gap(8).Radius(7).
		Background(bgRaised.Alpha(.6)).Border(1, border).TextColor(faint)
	if e.Hovered() {
		e.Background(bgRaised).TextColor(muted)
	}
	e.Transition(fade).Children(func() {
		icon(c, "search").Size(14, 14)
		ui.Text(c, "搜索命令、会话或项目").FontSize(12).SingleLine().Grow(1)
		kbd(c, map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac])
	}).OnClick(a.openPalette)
}

// branch is the current branch's name, without its upstream.
func (a *App) branch() string {
	if a.gitError != "" {
		return ""
	}
	b, _, _ := strings.Cut(a.git.Branch, "...")
	return b
}

func (a *App) sidebar(c *ui.Context) {
	ui.Column(c.Key("sidebar")).Fill().Background(bgSide).Children(func() {
		ui.Row(c).Height(46).Shrink(0).Padding(0, 8, 0, 10).Gap(4).Children(func() {
			field := ui.Row(c.Key("filter")).Height(30).Grow(1).MinWidth(0).Padding(0, 8).Gap(7).Radius(7).Background(bgRaised.Alpha(.6)).Border(1, border.Alpha(0))
			if field.FocusWithin() {
				field.Background(bgCenter).Border(1, accent)
			}
			field.Transition(fade).Children(func() {
				icon(c, "search").Size(14, 14).TextColor(faint)
				ui.TextInputBase(c.Key("session-filter"), &a.search).Placeholder("搜索").Label("搜索项目或会话").Grow(1).FontSize(12)
				if a.search != "" {
					iconButton(c, "clear-filter", "close", "清除").Size(20, 20).OnClick(func() { a.search = "" })
				}
			})
			iconButton(c, "add-project", "plus", "添加项目").OnClick(func() { a.editProject("") })
		})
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
				a.projectHeader(c, *r.Project, r.Count, i > 0)
			} else if r.Session != nil {
				a.sessionRow(c, *r.Session)
			} else {
				ui.Text(c, "暂无会话").FontSize(11).TextColor(faint).Padding(6, 30)
			}
		}).Grow(1).Padding(0, 8, 8, 8).Gap(2).Children(func() {
			if len(rows) == 0 && a.search != "" {
				ui.Text(c, "没有匹配的项目或会话").FontSize(12).TextColor(muted).Padding(14, 8)
			}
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

func (a *App) projectHeader(c *ui.Context, p workspace.Project, count int, spaced bool) {
	top := float32(0)
	if spaced {
		top = 8
	}
	row := ui.Row(c.Key(p.ID)).Height(30).Margin(top, 0, 0, 0).Gap(2)
	row.Children(func() {
		active := p.ID == a.state.ActiveProject
		e := ui.ButtonBase(c.Key("project")).Label("项目 "+p.Name).Height(30).Grow(1).MinWidth(0).Padding(0, 6).Gap(6).Radius(6).Background(hover.Alpha(0)).TextColor(muted)
		if active {
			e.TextColor(fg)
		}
		if e.Hovered() {
			e.Background(hover).TextColor(fg)
		}
		e.Transition(fade).Children(func() {
			ic := icon(c, "chevron").Size(12, 12).TextColor(faint)
			turn := float32(90)
			if a.collapsed[p.ID] {
				turn = 0
			}
			ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
			ui.Text(c, p.Name).SingleLine().Grow(1).FontSize(12).FontWeight(600)
			if a.collapsed[p.ID] && count > 0 {
				ui.Textf(c, "%d", count).FontSize(10).TextColor(faint)
			}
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
		if row.Hovered() {
			iconButton(c, "new-in-project", "plus", "在 "+p.Name+" 中新建终端").Size(24, 24).OnClick(func() {
				if p.ID != a.state.ActiveProject {
					a.selectProject(p.ID)
				}
				a.createTerminal()
			})
		}
	})
}

func (a *App) sessionRow(c *ui.Context, s workspace.Session) {
	e := ui.ButtonBase(c.Key(s.ID)).Label("会话 "+s.Name).Height(44).Padding(0, 8).Radius(7).Gap(10).Background(hover.Alpha(0))
	_, l := a.sessionTerminal(s.ID)
	running := l != nil && l.Running
	if a.sessionSelected(s.ID) {
		e.Background(selected)
	} else if e.Hovered() {
		e.Background(hover)
	}
	e.Transition(fade).Children(func() {
		agentIcon(c, s.Agent, 26)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, s.Name).SingleLine().FontSize(12)
			// What the agent needs from the person replaces when it last worked.
			sub, col := humanTime(s.Updated), faint
			if running && (l.Status.needsYou() || l.Status.State == "working") {
				sub = l.Status.describe()
				if c, ok := l.Status.color(); ok {
					col = c
				}
			}
			ui.Text(c, sub).FontSize(10).TextColor(col).SingleLine()
		})
		if running {
			if _, ok := l.Status.color(); ok {
				statusDot(c, l.Status, 7)
			} else {
				ui.Box(c).Size(5, 5).Radius(3).Background(green.Alpha(.8)).Shrink(0).Tooltip("运行中")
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
		a.terminalTabBar(c, s)
		ui.Box(c.Key("stage")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			page := ui.Column(c.Key(a.stageKey(s))).Absolute().Fill().MinWidth(0).MinHeight(0)
			page.Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Position: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}}).Children(func() { a.stage(c, s) })
		})
	})
}

// stageKey names what the center shows, so that changing it crossfades.
func (a *App) stageKey(s *workspace.Session) string {
	switch {
	case a.preview != nil:
		return "preview:" + a.preview.Title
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
		return
	}
	ui.Column(c).Grow(1).Center().Gap(14).Children(func() {
		agentIcon(c, s.Agent, 44)
		text := "此会话未运行"
		if s.ExternalID != "" {
			text = "已发现本地 Agent 对话"
		}
		ui.Text(c, text).TextColor(muted).Margin(4, 0, 0, 0)
		ui.PrimaryButton(c, resumeLabel(*s)).Height(34).PaddingX(18).OnClick(func() { a.restartSession(s.ID) })
	})
}

func (a *App) welcome(c *ui.Context) {
	col := ui.Column(c.Key("welcome")).Grow(1).FillWidth().Center().Gap(16)
	appear(c, col, ui.Pose{Y: 10, Fade: 1})
	col.Children(func() {
		ui.Box(c).Size(60, 60).Radius(16).Gradient(accent.Alpha(.22), accent.Alpha(.06), 135).Border(1, accent.Alpha(.25)).Center().Children(func() {
			icon(c, "logo").Size(30, 30).TextColor(accent)
		})
		ui.Text(c, "让每个 Agent，各就其位。").FontSize(22).FontWeight(700).Margin(8, 0, 10, 0)
		a.setupCard(c)
		if a.state.Project(a.state.ActiveProject) != nil {
			ui.PrimaryButton(c, "打开终端").Height(36).PaddingX(22).Margin(6, 0, 0, 0).OnClick(a.createTerminal)
		}
		ui.Row(c).Gap(22).Margin(18, 0, 0, 0).Children(func() {
			hint := func(keys, text string) {
				ui.Row(c).Gap(7).Children(func() {
					kbd(c, keys)
					ui.Text(c, text).FontSize(11).TextColor(faint)
				})
			}
			hint(shortcut("T"), "新建终端")
			hint(map[bool]string{true: "⌘K", false: "Ctrl+Shift+P"}[mac], "命令面板")
			hint(shortcut("B"), "专注模式")
		})
	})
}

func (a *App) previewView(c *ui.Context) {
	p := a.preview
	if p.Doc != nil {
		a.documentView(c, p)
		return
	}
	ui.Row(c).Height(36).Shrink(0).Padding(0, 8, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		icon(c, "file").Size(14, 14).TextColor(muted)
		ui.Text(c, p.Title).FontSize(12).SingleLine().Grow(1)
		iconButton(c, "preview-close", "close", "返回终端").OnClick(a.closePreview)
	})
	ui.List(c.Key("preview-"+p.Title), nil, len(p.Lines), func(i int) {
		ui.Row(c).Height(21).Padding(0, 16).Children(func() {
			ui.Text(c, p.Lines[i]).SingleLine().Font(a.monoFont()).FontSize(12)
		})
	}).Grow(1).RowWidth(1400).Padding(8, 0)
}

func (a *App) statusBar(c *ui.Context) {
	ui.Row(c.Key("statusbar")).Height(24).Shrink(0).Padding(0, 12).Gap(8).Background(bg).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
		icon(c, "branch").Size(12, 12).TextColor(faint)
		ui.Text(c, a.statusText()).FontSize(10).TextColor(muted).SingleLine().MaxWidth(340)
		ui.Row(c.Key("message")).Grow(1).MinWidth(0).Children(func() {
			if a.message != "" && time.Now().Before(a.messageUntil) {
				ui.Text(c.Key(a.message), a.message).FontSize(10).TextColor(yellow).SingleLine().Tooltip(a.message).
					Transition(ui.ElementTransition{Enter: &ui.Motion{Y: 6}, Exit: &ui.Motion{}})
			}
		})
		running := 0
		for _, l := range a.live {
			if l.Running {
				running++
			}
		}
		dot, label := faint, "就绪"
		if running > 0 {
			dot, label = green, fmt.Sprintf("%d 个运行中", running)
		}
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, label).FontSize(10).TextColor(muted).ContentTransition(ui.ContentTransition{Numeric: true})
	})
}
