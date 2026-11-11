package desktop

import (
	"fmt"
	"github.com/egoist/mygo/ui"
)

func (a *App) terminalTabBar(c *ui.Context) {
	count := 0
	for _, t := range a.terminals {
		if t.ProjectID == a.state.ActiveProject {
			count++
		}
	}
	if count == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key("terminal-tabs")).Height(34).Shrink(0).Background(bg).Children(func() {
		ui.Row(c).Height(34).Gap(1).Children(func() {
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
				ui.Row(c.Key(t.ID)).Height(34).Padding(0, 6, 0, 12).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
					e := ui.ButtonBase(c.Key("select")).Label("终端标签 " + name).Height(32).PaddingX(4).Gap(7).TextColor(muted)
					if a.state.ActiveSession == t.ID {
						e.TextColor(accent).BorderWidth(0, 0, 2, 0).BorderColor(accent)
					} else if t.ID == beside {
						e.TextColor(fg).BorderWidth(0, 0, 2, 0).BorderColor(muted)
					}
					e.ContextMenu(func(m *ui.Menu) {
						if m.Item("在右侧打开").Disabled(t.ID == a.state.ActiveSession || t.ID == beside).Chosen() {
							a.openBeside(t.ID)
						}
						if beside != "" && m.Item("关闭分屏").Chosen() {
							a.splitID = ""
						}
					})
					e.Children(func() {
						icon(c, "terminal").Size(13, 13)
						ui.Text(c, name).FontSize(11).SingleLine().MaxWidth(160)
						if l != nil {
							statusDot(c, l.Status, 6)
						}
					}).OnClick(func() { a.selectTab(t.ID) })
					iconButton(c, "close", "close", "关闭终端 "+name).Size(20, 20).OnClick(func() {
						if l != nil && l.Detected.Name != "" {
							a.ask("关闭终端并停止正在运行的 Agent？", func() { a.closeTerminal(t.ID) })
						} else {
							a.closeTerminal(t.ID)
						}
					})
				})
			}
		})
	})
}
