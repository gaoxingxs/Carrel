package desktop

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
)

// tabs are the Agents board, the project's terminals, then the files it has
// open in tabs, in the title bar.
func (a *App) tabs(c *ui.Context) {
	index := 0
	beside, _ := a.besideTerminal()
	if a.overview || a.newChat.Open || a.tasks.Open || a.usage.Open {
		beside = ""
	}
	for _, t := range a.terminals {
		if t.ProjectID != a.state.ActiveProject || !a.inCurrentWorktree(t) {
			continue
		}
		index++
		name := t.Name
		if t.Agent == "Shell" {
			name = Tf("Terminal %d", index)
		}
		l := a.live[t.ID]
		name = a.terminalTitle(t.ID, name)
		front := a.state.ActiveSession == t.ID && a.preview == nil && !a.overview && !a.newChat.Open && !a.tasks.Open && !a.usage.Open
		tab := tabLook(c, t.ID, front, t.ID == beside)
		tab.Children(func() {
			tabMarks(c, front, t.ID == beside)
			e := ui.ButtonBase(c.Key("select")).Label(Tf("Terminal tab %s", name)).Height(28).Gap(8).TextColor(muted)
			if front {
				e.TextColor(fg)
			} else if t.ID == beside || tab.Hovered() {
				e.TextColor(fg.Mix(muted, .3))
			}
			contextMenu(e, func(m *ui.Menu) {
				if m.Item(T("Open on the right")).Icon(menuIcon("split")).Disabled(t.ID == a.state.ActiveSession || t.ID == beside).Chosen() {
					a.openBeside(t.ID)
				}
				if beside != "" && m.Item(T("Close split")).Icon(menuIcon("close")).Chosen() {
					a.splitID = ""
				}
				m.Separator()
				if s := a.state.Session(t.ID); s != nil && m.Item(resumeLabel(*s)).Icon(menuIcon("play")).Disabled(l != nil && l.Running).Chosen() {
					a.restartSession(s.ID)
				}
				if m.Item(T("Stop process")).Icon(menuIcon("stop")).Disabled(l == nil || !l.Running).Chosen() {
					a.ask(T("Stop this terminal's process?"), func() { a.stopLocalTerminal(t.ID, true) })
				}
			})
			e.Transition(fade).Children(func() {
				if l != nil && l.Detected.Name != "" {
					agentIcon(c, l.Detected.Name, 18)
				} else {
					icon(c, "terminal").Size(14, 14)
				}
				ui.Text(c, name).FontSize(textBody).SingleLine().MaxWidth(170)
			}).OnClick(func() { a.selectTab(t.ID) })
			// The close button takes the place of the status dot under the pointer.
			ui.Box(c.Key("end")).Size(20, 20).Center().Shrink(0).Children(func() {
				if front || tab.Hovered() || l == nil {
					iconButton(c, "close", "close", Tf("Close terminal %s", name)).Size(20, 20).OnClick(func() {
						if l != nil && l.Running && l.Detected.Name != "" {
							a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(t.ID, false) })
						} else {
							a.stopLocalTerminal(t.ID, false)
						}
					})
				} else {
					statusDot(c, l.Status, 6)
				}
			})
		})
	}
	for _, p := range a.fileTabs {
		if p.ProjectID != a.state.ActiveProject || p.Worktree != a.selectedWorktree() {
			continue
		}
		front := a.preview == p && !a.newChat.Open && !a.tasks.Open && !a.usage.Open
		tab := tabLook(c, p, front, false)
		tab.Children(func() {
			tabMarks(c, front, false)
			e := ui.ButtonBase(c.Key("select")).Label(Tf("File tab %s", p.Title)).Height(28).Gap(8).TextColor(muted)
			if front {
				e.TextColor(fg)
			} else if tab.Hovered() {
				e.TextColor(fg.Mix(muted, .3))
			}
			e.Transition(fade).Children(func() {
				fileGlyph(c, p.Doc.Path, 14)
				ui.Text(c, p.Title).FontSize(textBody).SingleLine().MaxWidth(200)
			}).Tooltip(p.Doc.Path).OnClick(func() { a.hideUsage(); a.tasks.Open = false; a.newChat.Open = false; a.preview = p })
			ui.Box(c.Key("end")).Size(20, 20).Center().Shrink(0).Children(func() {
				if front || tab.Hovered() || !p.Doc.dirty() {
					iconButton(c, "close", "close", Tf("Close %s", p.Title)).Size(20, 20).OnClick(func() { a.closeFileTab(p) })
				} else {
					ui.Box(c).Size(7, 7).Radius(4).Background(muted).Tooltip(T("Unsaved"))
				}
			})
		})
	}
}

// tabLook is a tab's row, which grows in and collapses out.
func tabLook(c *ui.Context, key any, front, beside bool) ui.Element {
	tab := ui.Row(c.Key(key)).Height(28).Padding(0, 4, 0, 10).Gap(4).Radius(radiusControl).Background(fg.Alpha(0))
	if !front && tab.Hovered() {
		tab.Background(fillHover)
	}
	return tab.Transition(tabMotion)
}

// tabMarks: the tab in front lies on a card that slides from tab to tab;
// the one beside it is underlined.
func tabMarks(c *ui.Context, front, beside bool) {
	if front {
		mark := ui.Box(c.Key("mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(radiusControl).Background(tabFront()).Border(1, edge).
			IgnoreInput(true).ZIndex(-1).Transition(ui.ElementTransition{Animation: &slide, Match: tabMark{}})
		if !dark {
			mark.Shadow(0, 1, 3, 0, ui.RGBA(15, 23, 42, .08))
		}
	} else if beside {
		ui.Box(c.Key("beside-mark")).Absolute().Left(10).Right(10).Bottom(1).Height(2).Radius(1).Background(faint).IgnoreInput(true)
	}
}

// tabFront is the card under the tab in front: the panes' canvas, a
// shade off the ground, as the pane it opens.
func tabFront() ui.Color {
	return bgCenter
}

// showDocument puts a file in front: in the popup, or in its tab, which
// opening it again brings back.
func (a *App) showDocument(p *preview) {
	p.ProjectID = a.state.ActiveProject
	p.Worktree = a.selectedWorktree()
	if a.state.FilePopup {
		a.popup, a.popupOpen = p, true
		return
	}
	a.preview = p
	for i, t := range a.fileTabs {
		same := t.Doc == p.Doc || t.Doc.rev != "" && t.Doc.rev == p.Doc.rev && t.Doc.Path == p.Doc.Path
		if t.ProjectID == p.ProjectID && t.Worktree == p.Worktree && same && t.Title == p.Title {
			a.fileTabs[i] = p
			for key, v := range a.checkoutViews {
				if v.File == t {
					v.File = p
					a.checkoutViews[key] = v
				}
			}
			return
		}
	}
	a.fileTabs = append(a.fileTabs, p)
}

// closeFileTab closes a file's tab: its edits are saved first with auto
// save, else dropping them is asked.
func (a *App) closeFileTab(p *preview) {
	d := p.Doc
	if !d.dirty() || a.docShownElsewhere(d, p) {
		a.dropFileTab(p)
		return
	}
	if a.state.AutoSave && !d.stale && !d.state.ReadOnly {
		a.saveDocument(d, false)
		a.dropFileTab(p)
		return
	}
	a.ask(Tf("Discard the unsaved changes to %s?", filepath.Base(d.Path)), func() {
		delete(a.docs, d.Path)
		for _, t := range slices.Clone(a.fileTabs) {
			if t.Doc == d {
				a.dropFileTab(t)
			}
		}
	})
}

// docShownElsewhere: another tab or the popup shows d, which keeps its
// edits.
func (a *App) docShownElsewhere(d *document, p *preview) bool {
	if a.popup != nil && a.popup.Doc == d {
		return true
	}
	return slices.ContainsFunc(a.fileTabs, func(t *preview) bool { return t != p && t.Doc == d })
}

// dropFileTab removes a tab; when it was in front, the tab before it, or
// the terminal, comes in front.
func (a *App) dropFileTab(p *preview) {
	i := slices.Index(a.fileTabs, p)
	if i < 0 {
		return
	}
	a.fileTabs = slices.Delete(a.fileTabs, i, i+1)
	for key, v := range a.checkoutViews {
		if v.File == p {
			v.File = nil
			a.checkoutViews[key] = v
		}
	}
	if a.preview != p {
		return
	}
	a.preview = nil
	a.previewRequest++
	for j := min(i, len(a.fileTabs)) - 1; j >= 0; j-- {
		if a.fileTabs[j].ProjectID == p.ProjectID && a.fileTabs[j].Worktree == p.Worktree {
			a.preview = a.fileTabs[j]
			return
		}
	}
}

// closePopup closes the file shown over the window: its edits are saved
// first with auto save, else dropping them is asked.
func (a *App) closePopup() {
	p := a.popup
	if p == nil {
		return
	}
	d := p.Doc
	if d.dirty() && !a.docInTab(d) {
		if !a.state.AutoSave || d.stale || d.state.ReadOnly {
			a.popupOpen = true
			a.ask(Tf("Discard the unsaved changes to %s?", filepath.Base(d.Path)), func() {
				delete(a.docs, d.Path)
				a.popupLeaving = a.popup
				a.popup, a.popupOpen = nil, false
			})
			return
		}
		a.saveDocument(d, false)
	}
	a.popupLeaving = a.popup
	a.popup, a.popupOpen = nil, false
}

func (a *App) docInTab(d *document) bool {
	return slices.ContainsFunc(a.fileTabs, func(t *preview) bool { return t.Doc == d })
}
