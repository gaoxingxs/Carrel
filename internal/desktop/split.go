package desktop

import (
	"slices"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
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
func (a *App) terminalPane(id string, l *liveSession, focus bool) {
	a.terminalPaneWith(id, l, focus, true)
}

func (a *App) terminalPaneWith(id string, l *liveSession, focus, floating bool) {
	modelShow(func() bool { return l.StartErr != "" && !l.Running }, func() {
		a.problemPanel("terminal", T("Couldn't start"), l.StartErr, func() {
			button("relaunch-"+id, T("Retry")).OnClick(modelAction(func() { a.relaunch(id) }))
		})
	})
	ring := modelValue(func() style.Color {
		if l.Running && l.Status.State == "blocked" {
			return lamp.Alpha(.75)
		}
		return lamp.Alpha(0)
	})

	ui.Column().Key("pane-"+id).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Radius(cardRadius-cardInset), style.BorderWidth(1.5), style.BorderColor(ring), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Children(func() {
		modelSection(func() any { return []any{l.Lost, l.Running, l.History, l.ExitCode} }, func() {
			if l.Lost {
				paneNotice("refresh", T("Reconnecting to herdr-core…"), &muted, nil)
			} else if !l.Running {
				modelShow(func() bool {
					return l.History
				}, func() {
					var resume func()
					if s := a.state.Session(id); s != nil {
						resume = func() {
							button("resume-"+id, resumeLabel(*s)).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							})).OnClick(modelAction(func() { a.restartSession(id) }))
						}
					}
					paneNotice("file", T("History snapshot"), &muted, resume)
				}, func() {
					col := &muted
					if l.ExitCode != 0 {
						col = &red
					}
					paneNotice("stop", Tf("Exited · %d", l.ExitCode), col, func() {
						label, run := T("Restart"), func() { a.relaunch(id) }
						if s := a.state.Session(id); s != nil {
							label, run = resumeLabel(*s), func() { a.restartSession(id) }
						}
						button("restart-"+id, label).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						})).OnClick(modelAction(run))
					})
				})
			}
		})
		// Chat and the terminal show the same CLI; a switch floating over
		// them changes which, and the one coming in fades up.
		a.chatFor(id)
		modelDynamic(func() *chatView { return a.chats[id] }, func(v *chatView) {
			ui.Box().Key("pane-body").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				modelShow(func() bool { return v != nil && !v.terminal }, func() {
					pane := ui.Column().Key("chat-view").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Style(paneEnter).Children(func() { a.conversationPane(id, l, v, focus) })
					// The composer handles Escape through OnTextKey so IME and
					// completions keep their keys. Other controls use the pane.
					pane.OnShortcut(0, ui.KeyEscape, modelAction(func() {
						if !v.composerFocused {
							a.escapeChat(id, v)
						}
					}))
				}, func() {
					ui.Column().Key("terminal-view").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Style(paneEnter).Children(func() {
						modelDynamic(func() *terminal.Terminal { return l.Term }, func(term *terminal.Terminal) {
							if term == nil {
								return
							}
							tv := terminal.View(term).Key("term-" + id).Style(style.Grow(1)).Style(style.Width(style.Fill)).Style(style.MinHeight(0))
							if l.Conn != nil {
								tv.ObserveInput(l.Conn.desktopInput)
							}
							if focus {
								tv.AutoFocus()
							}
						})
					})
				})
				if v != nil && floating {
					a.modeSwitch(v, false)
				}
			})
		})
	})
}

// paneNotice is a line above a terminal that says what state it is in,
// and what can be done about it.
func paneNotice(ic, text string, col *style.Color, action func()) {
	ui.Row().Style(style.Height(30), style.NoShrink(true), style.Padding(0, 4, 0, 14), style.Gap(8), style.Radius(cardRadius-cardInset), themeStyle(func() style.Attr { return style.Background(col.Alpha(.08)) })).Children(func() {
		icon(ic).Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr { return style.TextColor(*col) }))
		ui.Text(text).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr { return style.TextColor(*col) }), style.Grow(1))
		if action != nil {
			action()
		}
	})
}

func (a *App) besidePane(id string, l *liveSession) {
	ui.Column().Key("beside").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), themeStyle(func() style.Attr {
		return style.BorderColor(border)
	}), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		a.paneHeader(id, l, func() {
			iconButton("swap", "arrow", T("Bring to front")).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { a.selectTab(id) }))
			iconButton("unsplit", "close", T("Close split")+" · "+shortcut("\\")).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { a.splitID = "" }))
		})
		a.terminalPaneWith(id, l, false, false)
	})
}

// frontPane is the terminal in front while another is beside it: headed
// as that one is, so the two panes line up.
func (a *App) frontPane(id string, l *liveSession) {
	ui.Column().Key("front").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)).Children(func() {
		a.paneHeader(id, l, nil)
		a.terminalPaneWith(id, l, true, false)
	})
}

// paneHeader names a split pane's terminal, with its state, the Terminal
// and Chat switch, and what actions builds.
func (a *App) paneHeader(id string, l *liveSession, actions func()) {
	modelSection(func() any { return []any{a.terminalTitle(id, ""), l.Detected.Name, l.Status, a.chats[id]} }, func() {
		name := T("Terminal")
		if t := a.terminalInfo(id); t != nil && t.Name != "" && t.Agent != "Shell" {
			name = t.Name
		}
		name = a.terminalTitle(id, name)
		ui.Row().Key("pane-head").Style(style.Height(heightBar), style.NoShrink(true), style.Padding(0, 6, 0, 12), style.Gap(8), themeStyle(func() style.Attr {
			return style.BorderColor(border)
		}), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			if l.Detected.Name != "" {
				agentIcon(l.Detected.Name, 18)
			}
			ui.Text(name).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.FontWeight(500), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			statusDot(l.Status, 6)
			if v := a.chatFor(id); v != nil {
				a.modeSwitch(v, true)
			}
			if actions != nil {
				actions()
			}
		})
	})
}
