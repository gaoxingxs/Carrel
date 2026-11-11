package desktop

import (
	"fmt"
	"slices"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// A second terminal tab of the project can sit beside the one in front, so
// two agents are watched at once.

// besideTerminal is the terminal shown beside the one in front, if any.
func (a *App) besideTerminal() (string, *liveSession) {
	id := a.splitID
	if id == "" || id == a.state.ActiveSession {
		return "", nil
	}
	i := slices.IndexFunc(a.terminals, func(t workspace.Session) bool { return t.ID == id })
	l := a.live[id]
	if i < 0 || l == nil || a.terminals[i].ProjectID != a.state.ActiveProject {
		return "", nil
	}
	return id, l
}

func (a *App) openBeside(id string) {
	if id == a.state.ActiveSession {
		return
	}
	a.splitID = id
	a.preview = nil
	a.previewRequest++
	a.focusMode = false
}

// toggleSplit closes the split, or opens beside the front terminal the
// project's most recently opened other one.
func (a *App) toggleSplit() {
	if id, _ := a.besideTerminal(); id != "" {
		a.splitID = ""
		return
	}
	for i := len(a.terminals) - 1; i >= 0; i-- {
		t := a.terminals[i]
		if t.ProjectID == a.state.ActiveProject && t.ID != a.state.ActiveSession && a.live[t.ID] != nil {
			a.openBeside(t.ID)
			return
		}
	}
}

// selectTab brings a tab to front; the one beside swaps places with it.
func (a *App) selectTab(id string) {
	if id == a.splitID {
		a.splitID = a.state.ActiveSession
	}
	a.state.ActiveSession = id
	a.preview = nil
	a.previewRequest++
	a.releaseHistories()
}

// terminalTitle names a terminal by the conversation in it, else by its
// agent, else fallback.
func (a *App) terminalTitle(id, fallback string) string {
	if l := a.live[id]; l != nil {
		if s := a.state.Session(l.SessionID); s != nil && s.Name != "" {
			return s.Name
		}
		if l.Detected.Name != "" {
			return l.Detected.Name
		}
	}
	return fallback
}

// terminalPane is a terminal and the line that says it is not running.
func (a *App) terminalPane(c *ui.Context, id string, l *liveSession, focus bool) {
	if l.StartErr != "" && !l.Running {
		a.problemPanel(c, "terminal", "无法启动", l.StartErr, func() {
			button(c, "relaunch-"+id, "重试").OnClick(func() { a.relaunch(id) })
		})
		return
	}
	if l.Lost {
		ui.Text(c, "正在重新连接 herdr-core…").FontSize(11).TextColor(muted).Padding(7, 20).Background(bg)
	} else if !l.Running {
		text := "历史快照"
		if !l.History {
			text = fmt.Sprintf("进程已退出 · %d", l.ExitCode)
		}
		ui.Text(c, text).FontSize(11).TextColor(muted).Padding(7, 20).Background(bg)
	}
	v := terminal.View(c.Key("term-"+id), l.Term).Grow(1).FillWidth().MinHeight(0)
	if focus {
		v.AutoFocus()
	}
}

func (a *App) besidePane(c *ui.Context, id string, l *liveSession) {
	ui.Column(c.Key("beside")).Fill().MinWidth(0).MinHeight(0).BorderWidth(0, 0, 0, 1).BorderColor(border).Children(func() {
		name := "终端"
		if t := a.terminalInfo(id); t != nil && t.Name != "" && t.Agent != "Shell" {
			name = t.Name
		}
		name = a.terminalTitle(id, name)
		ui.Row(c).Height(30).Shrink(0).Padding(0, 6, 0, 14).Gap(8).Background(bg).Children(func() {
			statusDot(c, l.Status, 6)
			ui.Text(c, name).FontSize(11).TextColor(muted).SingleLine().Grow(1)
			iconButton(c, "swap", "arrow", "移到前面").Size(22, 22).OnClick(func() { a.selectTab(id) })
			iconButton(c, "unsplit", "close", "关闭分屏 · "+shortcut("\\")).Size(22, 22).OnClick(func() { a.splitID = "" })
		})
		a.terminalPane(c, id, l, false)
	})
}
