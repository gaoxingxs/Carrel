package desktop

import (
	"slices"
	"strings"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// problemPanel says what went wrong in a panel, the error's own words when
// they help, and what can be done.
func (a *App) problemPanel(c *ui.Context, ic, title, detail string, actions func()) {
	ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(20).Children(func() {
		icon(c, ic).Size(28, 28).TextColor(muted)
		ui.Text(c, title).FontSize(12).TextColor(muted).TextAlign(ui.Center)
		if detail != "" {
			ui.Text(c, detail).FontSize(10).TextColor(muted).TextAlign(ui.Center).MaxWidth(320).Selectable()
		}
		if actions != nil {
			ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(actions)
		}
	})
}

// gitProblem names a Git failure: a folder outside any repository is not
// an error, and a missing Git needs no error text.
func gitProblem(err string) (title, detail string) {
	switch {
	case strings.Contains(err, "not a git repository"):
		return "不是 Git 仓库", ""
	case strings.Contains(err, "executable file not found"), strings.Contains(err, "file does not exist"):
		return "未找到 Git", ""
	}
	return "无法读取 Git 信息", err
}

// relaunch replaces a terminal that could not start with a new one.
func (a *App) relaunch(id string) {
	i := slices.IndexFunc(a.terminals, func(t workspace.Session) bool { return t.ID == id })
	if i < 0 {
		return
	}
	s := a.terminals[i]
	p := a.state.Project(s.ProjectID)
	if p == nil {
		return
	}
	a.closeTerminal(id)
	s.ID, s.Created, s.Updated = workspace.ID(), time.Now(), time.Now()
	if err := a.launch(s, *p); err != nil {
		a.notify(err.Error())
		return
	}
	a.terminals = append(a.terminals, s)
	a.state.ActiveSession = s.ID
	a.syncProcessTargets()
}
