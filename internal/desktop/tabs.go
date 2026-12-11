package desktop

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tabs are the Agents board, the project's terminals, then the files it has
// open in tabs, in the title bar.
func (a *App) tabs() {
	modelItems(a.projectTabs, func(id string) string { return id }, func(id string) {
		modelSection(func() any {
			index := slices.Index(a.projectTabs(), id)
			if index < 0 {
				return nil
			}
			t := a.terminalInfo(id)
			if t == nil {
				return nil
			}
			l := a.live[id]
			var status any
			if l != nil {
				status = []any{l.Detected, l.Status, l.Running, l.History}
			}
			return []any{*t, index, status, a.state.ActiveSession, a.preview, a.splitID, a.overview, a.newChat.Open, a.tasks.Open, a.usage.Open, a.terminalTitle(id, t.Name)}
		}, func() {
			index := slices.Index(a.projectTabs(), id) + 1
			record := a.terminalInfo(id)
			// A saved history record is not an open tab. A leaving row may
			// still receive a publication while its exit animation finishes.
			if index == 0 || record == nil {
				return
			}
			// Removing a preceding tab shifts/clears the slice's backing array.
			// Callbacks must retain this tab's identity through that mutation.
			t := *record
			beside, _ := a.besideTerminal()
			if a.overview || a.newChat.Open || a.tasks.Open || a.usage.Open {
				beside = ""
			}

			name := t.Name
			if t.Agent == "Shell" {
				name = Tf("Terminal %d", index)
			}
			l := a.live[t.ID]
			name = a.terminalTitle(t.ID, name)
			front := a.state.ActiveSession == t.ID && a.preview == nil && !a.overview && !a.newChat.Open && !a.tasks.Open && !a.usage.Open
			tab := tabLook(t.ID, front, t.ID == beside).Group()
			hovered := hoverSignal(tab)
			tab.Children(func() {
				tabMarks(front, t.ID == beside)
				e := ui.ButtonBase().Key("select").Label(Tf("Terminal tab %s", name)).Style(style.Height(28), style.Gap(8), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
				if front {
					e.Style(themeStyle(func() style.Attr {
						return style.TextColor(fg)
					}))
				} else if t.ID == beside {
					e.Style(themeStyle(func() style.Attr {
						return style.TextColor(fg.Mix(muted, .3))
					}))
				}
				contextMenu(e, func(m *appMenu) {
					m.Item(T("Open on the right")).Icon(menuIcon("split")).Disabled(t.ID == a.state.ActiveSession || t.ID == beside).OnClick(modelAction(func() {
						a.openBeside(t.ID)
					}))
					if beside != "" {
						m.Item(T("Close split")).Icon(menuIcon("close")).OnClick(modelAction(func() {
							a.splitID = ""
						}))
					}
					m.Separator()
					if s := a.state.Session(t.ID); s != nil {
						m.Item(resumeLabel(*s)).Icon(menuIcon("play")).Disabled(l != nil && l.Running).OnClick(modelAction(func() {
							a.restartSession(s.ID)
						}))
					}
					m.Item(T("Stop process")).Icon(menuIcon("stop")).Disabled(l == nil || !l.Running).OnClick(modelAction(func() {
						a.ask(T("Stop this terminal's process?"), func() { a.stopLocalTerminal(t.ID, true) })
					}))
				})
				e.Style(themeStyle(func() style.Attr {
					return style.GroupHover(style.TextColor(fg.Mix(muted, .3)))
				}), fade).Children(func() {
					if l != nil && l.Detected.Name != "" {
						agentIcon(l.Detected.Name, 18)
					} else {
						icon("terminal").Style(style.Width(14), style.Height(14))
					}
					ui.Text(name).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), style.SingleLine(true), style.MaxWidth(170))
				}).OnClick(modelAction(func() { a.selectTab(t.ID) }))
				// The close button takes the place of the status dot under the pointer.
				ui.Box().Key("end").Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return front || hovered.Get() || l == nil }, func() {
						iconButton("close", "close", Tf("Close terminal %s", name)).Style(style.Width(20), style.Height(20)).OnClick(modelAction(func() {
							if l != nil && l.Running && l.Detected.Name != "" {
								a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(t.ID, false) })
							} else {
								a.stopLocalTerminal(t.ID, false)
							}
						}))
					}, func() {
						statusDot(l.Status, 6)
					})
				})
			})
		})
	})
	modelItems(func() []*preview {
		var tabs []*preview
		for _, p := range a.fileTabs {
			if p.ProjectID == a.state.ActiveProject && p.Worktree == a.selectedWorktree() {
				tabs = append(tabs, p)
			}
		}
		return tabs
	}, func(p *preview) *preview { return p }, func(p *preview) {
		modelSection(func() any {
			return []any{p.Title, p.Doc.dirty(), a.preview == p, a.newChat.Open, a.tasks.Open, a.usage.Open}
		}, func() {

			front := a.preview == p && !a.newChat.Open && !a.tasks.Open && !a.usage.Open
			tab := tabLook(p, front, false).Group()
			hovered := hoverSignal(tab)
			tab.Children(func() {
				tabMarks(front, false)
				e := ui.ButtonBase().Key("select").Label(modelValue(func() string {
					return Tf("File tab %s", p.Title)
				})).Style(style.Height(28), style.Gap(8), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
				if front {
					e.Style(themeStyle(func() style.Attr {
						return style.TextColor(fg)
					}))
				} else {
					tab.Group()
					e.Style(themeStyle(func() style.Attr {
						return style.GroupHover(style.TextColor(fg.Mix(muted, .3)))
					}))
				}
				e.Style(themeStyle(func() style.Attr {
					return style.GroupHover(style.TextColor(fg.Mix(muted, .3)))
				}), fade).Children(func() {
					fileGlyph(p.Doc.Path, 14)
					ui.Text(modelValue(func() string {
						return p.Title
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), style.SingleLine(true), style.MaxWidth(200))
				}).Tooltip(modelValue(func() string {
					return p.Doc.Path
				})).OnClick(modelAction(func() { a.hideUsage(); a.tasks.Open = false; a.newChat.Open = false; a.preview = p }))
				ui.Box().Key("end").Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return front || hovered.Get() || !p.Doc.dirty() }, func() {
						iconButton("close", "close", modelValue(func() string {
							return Tf("Close %s", p.Title)
						})).Style(style.Width(20), style.Height(20)).OnClick(modelAction(func() { a.closeFileTab(p) }))
					}, func() {
						ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), themeStyle(func() style.Attr {
							return style.Background(muted)
						})).Tooltip(T("Unsaved"))
					})
				})
			})
		})
	})
}

// tabLook is a tab's row, which grows in and collapses out.
func tabLook(key any, front, beside bool) ui.Element {
	tab := ui.Row().Key(key).Style(style.Height(28), style.Padding(0, 4, 0, 10), style.Gap(4), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fg.Alpha(0))
	}))
	if !front {
		tab.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}
	return tab.Style(tabMotion)
}

// tabMarks: the tab in front lies on a card that slides from tab to tab;
// the one beside it is underlined.
func tabMarks(front, beside bool) {
	if front {
		vibrant := ui.Current().Vibrancy()
		ui.Box().Key("mark").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Radius(radiusControl), themeStyle(func() style.Attr {
			c := tabFront()
			if vibrant.Get() {
				if dark {
					c = c.Alpha(.82)
				} else {
					c = c.Alpha(.76)
				}
			}
			return style.Background(c)
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			if dark {
				return style.BorderColor(style.RGBA(255, 255, 255, .14))
			}
			return style.BorderColor(edge)
		}), themeStyle(func() style.Attr {
			if !dark {
				return style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: style.RGBA(15, 23, 42, .08)})
			}
			return style.Attr{}
		}), style.ZIndex(-1), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Colors: true, Shadow: true, Match: tabMark{}})).IgnoreInput(true)
	} else if beside {
		ui.Box().Key("beside-mark").Style(style.Position(style.Absolute), style.Left(10), style.Right(10), style.Bottom(1), style.Height(2), style.Radius(1), themeStyle(func() style.Attr {
			return style.Background(faint)
		})).IgnoreInput(true)
	}
}

// tabFront is the card under the tab in front: the panes' canvas in light mode,
// and a lifted surface step in dark mode so it separates cleanly from the bar.
func tabFront() style.Color {
	if dark {
		return gray.step(5)
	}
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
