package desktop

import (
	"fmt"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// terminalTabBar is the project's terminals as tabs, and what can be done
// with the one in front, in one strip.
func (a *App) terminalTabBar(c *ui.Context, s *workspace.Session) {
	ui.Row(c.Key("terminal-header")).Height(38).Shrink(0).Padding(0, 8, 0, 6).Gap(4).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		ui.ScrollHorizontal(c.Key("terminal-tabs")).Grow(1).MinWidth(0).Height(38).Children(func() {
			ui.Row(c).Height(38).Gap(2).Children(func() { a.terminalTabs(c) })
		})
		if s != nil {
			l := a.live[s.ID]
			if l != nil && l.Running {
				iconButton(c, "stop", "stop", "停止会话").OnClick(func() {
					id := s.ID
					a.ask("关闭当前终端并停止进程？", func() { a.closeTerminal(id) })
				})
			} else if a.state.Session(s.ID) != nil {
				button(c, "restart", resumeLabel(*s)).Height(26).OnClick(func() { a.restartSession(s.ID) })
			}
		}
		iconButton(c, "agent", "spark", "启动 Agent…").OnClick(a.newSessionForm)
		iconButton(c, "new", "plus", "新建终端 · "+shortcut("T")).OnClick(a.createTerminal)
	})
}

func (a *App) terminalTabs(c *ui.Context) {
	index := 0
	beside, _ := a.besideTerminal()
	for _, t := range a.terminals {
		if t.ProjectID != a.state.ActiveProject {
			continue
		}
		index++
		name := t.Name
		if t.Agent == "Shell" {
			name = fmt.Sprintf("终端 %d", index)
		}
		l := a.live[t.ID]
		name = a.terminalTitle(t.ID, name)
		front := a.state.ActiveSession == t.ID && a.preview == nil
		tab := ui.Row(c.Key(t.ID)).Height(30).Padding(0, 4, 0, 10).Gap(4).Radius(7).Background(hover.Alpha(0))
		if front {
			tab.Background(bgRaised.Alpha(.7))
		} else if tab.Hovered() {
			tab.Background(hover)
		}
		tab.Transition(tabMotion).Children(func() {
			e := ui.ButtonBase(c.Key("select")).Label("终端标签 " + name).Height(30).Gap(7).TextColor(muted)
			if front {
				e.TextColor(fg)
			} else if t.ID == beside || tab.Hovered() {
				e.TextColor(fg.Mix(muted, .3))
			}
			e.ContextMenu(func(m *ui.Menu) {
				if m.Item("在右侧打开").Disabled(t.ID == a.state.ActiveSession || t.ID == beside).Chosen() {
					a.openBeside(t.ID)
				}
				if beside != "" && m.Item("关闭分屏").Chosen() {
					a.splitID = ""
				}
			})
			e.Transition(fade).Children(func() {
				if l != nil && l.Detected.Name != "" {
					agentIcon(c, l.Detected.Name, 18)
				} else {
					icon(c, "terminal").Size(14, 14)
				}
				ui.Text(c, name).FontSize(12).SingleLine().MaxWidth(170)
			}).OnClick(func() { a.selectTab(t.ID) })
			// The close button takes the place of the status dot under the pointer.
			ui.Box(c.Key("end")).Size(20, 20).Center().Shrink(0).Children(func() {
				if front || tab.Hovered() || l == nil {
					iconButton(c, "close", "close", "关闭终端 "+name).Size(20, 20).OnClick(func() {
						if l != nil && l.Detected.Name != "" {
							a.ask("关闭终端并停止正在运行的 Agent？", func() { a.closeTerminal(t.ID) })
						} else {
							a.closeTerminal(t.ID)
						}
					})
				} else {
					statusDot(c, l.Status, 6)
				}
			})
			if front {
				ui.Box(c.Key("mark")).Absolute().Left(10).Right(10).Bottom(-4).Height(2).Radius(1).Background(accent).
					IgnoreInput(true).Transition(ui.ElementTransition{Animation: &slide, Match: tabMark{}})
			} else if t.ID == beside {
				ui.Box(c.Key("beside-mark")).Absolute().Left(10).Right(10).Bottom(-4).Height(2).Radius(1).Background(faint).IgnoreInput(true)
			}
		})
	}
}
