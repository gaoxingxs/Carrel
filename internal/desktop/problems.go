package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// problemPanel says what went wrong in a panel, the error's own words when
// they help, and what can be done.
func (a *App) problemPanel(c *ui.Context, ic, title, detail string, actions func()) {
	ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(20).Children(func() {
		emptyIcon(c, ic, yellow)
		ui.Text(c, title).FontSize(textBody).FontWeight(600).TextAlign(ui.Center)
		if detail != "" {
			ui.Text(c, detail).FontSize(textSmall).TextColor(muted).TextAlign(ui.Center).MaxWidth(320).Selectable()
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
	case notRepository(err):
		return T("Not a Git repository"), ""
	case strings.Contains(err, "executable file not found"), strings.Contains(err, "file does not exist"):
		return T("Git not found"), ""
	}
	return T("Couldn't read Git"), err
}

// notRepository: Git failed as the folder is in no repository.
func notRepository(err string) bool { return strings.Contains(err, "not a git repository") }

// relaunch replaces a terminal that could not start with a new one.
func (a *App) relaunch(id string) {
	for _, task := range a.state.Tasks {
		if task.TerminalID == id && task.Started.IsZero() {
			a.openTaskStart(task.ID)
			return
		}
	}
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
