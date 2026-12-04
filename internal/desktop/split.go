package desktop

import (
	"slices"
	"time"

	"carrel/internal/workspace"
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
	if i < 0 || l == nil || a.terminals[i].ProjectID != a.state.ActiveProject || !a.inCurrentWorktree(a.terminals[i]) {
		return "", nil
	}
	return id, l
}

func (a *App) openBeside(id string) {
	if id == a.state.ActiveSession {
		return
	}
	a.splitID = id
	a.overview = false
	a.preview = nil
	a.previewRequest++
	a.focusMode = false
}

// toggleSplit closes the split, or opens beside the front terminal the
// project's most recently opened other one, else a new terminal.
func (a *App) toggleSplit() {
	if id, _ := a.besideTerminal(); id != "" {
		a.splitID = ""
		return
	}
	for i := len(a.terminals) - 1; i >= 0; i-- {
		t := a.terminals[i]
		if t.ProjectID == a.state.ActiveProject && a.inCurrentWorktree(t) && t.ID != a.state.ActiveSession && a.live[t.ID] != nil {
			a.openBeside(t.ID)
			return
		}
	}
	front := a.state.ActiveSession
	if a.live[front] == nil || a.state.Project(a.state.ActiveProject) == nil {
		return
	}
	a.createTerminal()
	if added := a.state.ActiveSession; added != front {
		a.state.ActiveSession = front
		a.openBeside(added)
	}
}

// selectTab brings a tab to front; the one beside swaps places with it.
func (a *App) selectTab(id string) {
	a.hideUsage()
	a.tasks.Open = false
	if t := a.terminalInfo(id); t != nil {
		a.followWorktree(t.ProjectID, t.Cwd)
	}
	if id == a.splitID {
		a.splitID = a.state.ActiveSession
	}
	a.state.ActiveSession = id
	a.newChat.Open = false
	a.overview = false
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

// terminalPane is a terminal and the line that says it is not running;
// alone, the Terminal and Chat switch floats over it, and split, each
// pane's header holds it instead (paneHeader).
func (a *App) terminalPane(c *ui.Context, id string, l *liveSession, focus bool) {
	a.terminalPaneWith(c, id, l, focus, true)
}

func (a *App) terminalPaneWith(c *ui.Context, id string, l *liveSession, focus, floating bool) {
	if l.StartErr != "" && !l.Running {
		a.problemPanel(c, "terminal", T("Couldn't start"), l.StartErr, func() {
			button(c, "relaunch-"+id, T("Retry")).OnClick(func() { a.relaunch(id) })
		})
		return
	}
	// A pane whose agent waits on the person wears a ring, as cmux marks it.
	ring := lamp.Alpha(0)
	if l.Running && l.Status.State == "blocked" {
		ring = lamp.Alpha(.75)
	}
	ui.Column(c.Key("pane-"+id)).Grow(1).FillWidth().MinHeight(0).Radius(cardRadius-cardInset).Border(1.5, ring).Transition(ui.ElementTransition{Colors: true, Duration: 220 * time.Millisecond}).Children(func() {
		if l.Lost {
			paneNotice(c, "refresh", T("Reconnecting to herdr-core…"), muted, nil)
		} else if !l.Running {
			if l.History {
				var resume func()
				if s := a.state.Session(id); s != nil {
					resume = func() {
						button(c, "resume-"+id, resumeLabel(*s)).Height(heightSmall).FontSize(textSmall).OnClick(func() { a.restartSession(id) })
					}
				}
				paneNotice(c, "file", T("History snapshot"), muted, resume)
			} else {
				col := muted
				if l.ExitCode != 0 {
					col = red
				}
				paneNotice(c, "stop", Tf("Exited · %d", l.ExitCode), col, func() {
					label, run := T("Restart"), func() { a.relaunch(id) }
					if s := a.state.Session(id); s != nil {
						label, run = resumeLabel(*s), func() { a.restartSession(id) }
					}
					button(c, "restart-"+id, label).Height(heightSmall).FontSize(textSmall).OnClick(run)
				})
			}
		}
		// Chat and the terminal show the same CLI; a switch floating over
		// them changes which, and the one coming in fades up.
		v := a.chatFor(id)
		ui.Box(c.Key("pane-body")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			if v != nil && !v.terminal {
				pane := ui.Column(c.Key("chat-view")).Absolute().Fill().Transition(paneEnter).Children(func() { a.conversationPane(c, id, l, v, focus) })
				// The composer handles Escape through OnTextKey so IME and
				// completions keep their keys. Other controls use the pane.
				if !v.composerFocused {
					pane.OnShortcut(0, ui.KeyEscape, func() { a.escapeChat(id, v) })
				}
			} else {
				ui.Column(c.Key("terminal-view")).Absolute().Fill().Transition(paneEnter).Children(func() {
					tv := terminal.View(c.Key("term-"+id), l.Term).Grow(1).FillWidth().MinHeight(0)
					if l.Conn != nil {
						tv.ObserveInput(l.Conn.desktopInput)
					}
					if focus {
						tv.AutoFocus()
					}
				})
			}
			if v != nil && floating {
				a.modeSwitch(c, v, false)
			}
		})
	})
}

// paneNotice is a line above a terminal that says what state it is in,
// and what can be done about it.
func paneNotice(c *ui.Context, ic, text string, col ui.Color, action func()) {
	ui.Row(c).Height(30).Shrink(0).Padding(0, 4, 0, 14).Gap(8).Radius(cardRadius - cardInset).Background(col.Alpha(.08)).Children(func() {
		icon(c, ic).Size(12, 12).TextColor(col)
		ui.Text(c, text).FontSize(textSmall).TextColor(col).Grow(1)
		if action != nil {
			action()
		}
	})
}

func (a *App) besidePane(c *ui.Context, id string, l *liveSession) {
	ui.Column(c.Key("beside")).Fill().MinWidth(0).MinHeight(0).BorderWidth(0, 0, 0, 1).BorderColor(border).Children(func() {
		a.paneHeader(c, id, l, func() {
			iconButton(c, "swap", "arrow", T("Bring to front")).Size(22, 22).OnClick(func() { a.selectTab(id) })
			iconButton(c, "unsplit", "close", T("Close split")+" · "+shortcut("\\")).Size(22, 22).OnClick(func() { a.splitID = "" })
		})
		a.terminalPaneWith(c, id, l, false, false)
	})
}

// frontPane is the terminal in front while another is beside it: headed
// as that one is, so the two panes line up.
func (a *App) frontPane(c *ui.Context, id string, l *liveSession) {
	ui.Column(c.Key("front")).Fill().MinWidth(0).MinHeight(0).Children(func() {
		a.paneHeader(c, id, l, nil)
		a.terminalPaneWith(c, id, l, true, false)
	})
}

// paneHeader names a split pane's terminal, with its state, the Terminal
// and Chat switch, and what actions builds.
func (a *App) paneHeader(c *ui.Context, id string, l *liveSession, actions func()) {
	name := T("Terminal")
	if t := a.terminalInfo(id); t != nil && t.Name != "" && t.Agent != "Shell" {
		name = t.Name
	}
	name = a.terminalTitle(id, name)
	ui.Row(c.Key("pane-head")).Height(heightBar).Shrink(0).Padding(0, 6, 0, 12).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		if l.Detected.Name != "" {
			agentIcon(c, l.Detected.Name, 18)
		}
		ui.Text(c, name).FontSize(textSmall).FontWeight(500).TextColor(muted).SingleLine().Grow(1).MinWidth(0)
		statusDot(c, l.Status, 6)
		if v := a.chatFor(id); v != nil {
			a.modeSwitch(c, v, true)
		}
		if actions != nil {
			actions()
		}
	})
}
