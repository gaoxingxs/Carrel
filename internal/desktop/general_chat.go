package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// newChatState holds the state of the dedicated New Conversation page.
type newChatState struct {
	Open        bool
	ProjectID   string // "" or workspace.GeneralProjectID means no project (Carrel data directory)
	Agent       string // built-in agent name or "Shell"
	Prompt      string
	Error       string
	focusPrompt bool
}

// generalChatDir returns the working directory under Carrel's data directory
// used by conversations started without selecting a user project.
func (a *App) generalChatDir() string {
	dir := filepath.Join(a.store.Dir, "chats")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// generalProject returns the virtual project backed by Carrel's data directory.
func (a *App) generalProject() workspace.Project {
	return workspace.Project{
		ID:   workspace.GeneralProjectID,
		Name: T("General"),
		Root: a.generalChatDir(),
	}
}

// sessionProject resolves either a user-configured project or the virtual
// general-chat project.
func (a *App) sessionProject(id string) *workspace.Project {
	if workspace.IsGeneralProject(id) {
		p := a.generalProject()
		return &p
	}
	return a.state.Project(id)
}

// selectGeneralProject switches the active workspace context to Carrel's
// general chat directory without mutating the user's project list.
func (a *App) selectGeneralProject() {
	if a.state.ActiveProject == workspace.GeneralProjectID {
		return
	}
	a.rememberCheckoutView()
	a.state.ActiveProject = workspace.GeneralProjectID
	a.worktreeProject = nil
	a.viewCheckout = checkoutKey{project: workspace.GeneralProjectID}
	p := a.generalProject()
	a.root = p.Root
	a.gitTop = ""
	a.git = gitrepo.Status{}
	a.graph = nil
	a.gitRoots = nil
	a.gitError = ""
	a.commit = nil
	a.files = map[string][]workspace.Entry{}
	a.resetWatch(p)
	a.overview = false
	a.preview = nil
	a.previewRequest++
	a.refresh()
}

// defaultNewChatAgent picks the best default agent for a new conversation.
func (a *App) defaultNewChatAgent() string {
	if slices.Contains(defaultAgents, a.state.LastAgent) {
		return a.state.LastAgent
	}
	for _, name := range defaultAgents {
		if found, known := a.agentsFound[name]; !known || found {
			return name
		}
	}
	return "Claude Code"
}

// openNewChat opens the New Conversation page in the center stage.
func (a *App) openNewChat() {
	a.hideUsage()
	a.tasks.Open = false
	a.overview = false
	a.preview = nil
	a.previewRequest++
	a.focusMode = false
	a.newChat.Open = true
	a.newChat.Error = ""
	a.newChat.focusPrompt = true
	if a.newChat.Agent == "" {
		a.newChat.Agent = a.defaultNewChatAgent()
	}
	if a.newChat.ProjectID != "" && !workspace.IsGeneralProject(a.newChat.ProjectID) && a.state.Project(a.newChat.ProjectID) == nil {
		a.newChat.ProjectID = ""
	}
}

// openNewGeneralChat opens the New Conversation page pre-set to no project.
func (a *App) openNewGeneralChat() {
	a.newChat.ProjectID = ""
	a.openNewChat()
}

// newChatShown reports whether the New Conversation page is currently in front.
func (a *App) newChatShown() bool {
	return a.newChat.Open && !a.usage.Open && !a.tasks.Open && !a.overview && a.preview == nil
}

// submitNewChat launches a conversation using the current newChat form values.
func (a *App) submitNewChat() {
	agent := a.newChat.Agent
	if agent == "" {
		agent = a.defaultNewChatAgent()
	}
	prompt := strings.TrimSpace(a.newChat.Prompt)
	if err := a.startNewConversation(a.newChat.ProjectID, agent, prompt); err != nil {
		a.newChat.Error = err.Error()
		return
	}
	a.newChat.Prompt = ""
	a.newChat.Error = ""
	a.newChat.Open = false
}

// startNewConversation starts an agent (or shell) either in the selected user
// project or, when projectID is empty / GeneralProjectID, in Carrel's data
// directory chats folder.
func (a *App) startNewConversation(projectID, agent, prompt string) error {
	var target workspace.Project
	if projectID == "" || workspace.IsGeneralProject(projectID) {
		target = a.generalProject()
		a.selectGeneralProject()
	} else {
		p := a.state.Project(projectID)
		if p == nil {
			return errors.New(T("Project not found"))
		}
		if a.state.ActiveProject != p.ID {
			a.selectProject(p.ID)
		}
		if cur := a.currentProject(); cur != nil {
			target = *cur
		} else {
			target = *p
		}
	}

	var (
		s   workspace.Session
		err error
	)
	if agent == "" || agent == "Shell" {
		s, err = a.spawnShell(target)
	} else {
		s, err = a.spawnAgentChild(target, agent, "", "", "", "", prompt)
	}
	if err != nil {
		return err
	}
	a.state.ActiveSession = s.ID
	a.newChat.Open = false
	a.overview = false
	a.hideUsage()
	a.tasks.Open = false
	a.preview = nil
	a.previewRequest++
	a.save()
	return nil
}

// newChatButton is the primary "New conversation" entry at the top-left of
// the sidebar, placed above Search.
func (a *App) newChatButton() {
	modelSection(func() any { return a.newChatShown() }, func() {
		navButton("new-chat-button", T("New conversation"), a.newChatShown()).Children(func() {
			icon("new-chat").Style(style.Width(15), style.Height(15))
			ui.Text(T("New conversation")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textLabel)
			}), style.FontWeight(500))
		}).OnClick(modelAction(a.openNewChat)).Tooltip(shortcut("L"))
	})
}

// generalSessions returns all conversations under Carrel's data directory,
// newest first.
func (a *App) generalSessions() []workspace.Session {
	all := a.state.ProjectSessions(workspace.GeneralProjectID)
	out := make([]workspace.Session, 0, len(all))
	for _, s := range all {
		if s.Origin == "terminal" && s.Agent == "Shell" {
			continue
		}
		out = append(out, s)
	}
	return out
}

// generalChatsHeight includes the heading, gaps and the bounded chat list,
// so the section can be a row of the sidebar's virtualized scroll surface.
func (a *App) generalChatsHeight() float32 {
	height := float32(heightRow + 12)
	count := len(a.generalSessions())
	if a.generalCollapsed || count == 0 {
		return height
	}
	limit := count
	if !a.showAll[workspace.GeneralProjectID] {
		limit = min(limit, sessionsShown)
	}
	body := float32(limit*heightRow + limit - 1)
	if count > sessionsShown {
		body += heightSmall + 1
	}
	if limit > sessionsShown {
		body = min(body, 180)
	}
	return height + 1 + body
}

// generalChatsSection renders projectless chats after the project rows,
// sharing the Projects heading typography and project add-button behavior.
func (a *App) generalChatsSection() {
	modelSection(func() any {
		return []any{a.generalSessions(), a.generalCollapsed, a.showAll[workspace.GeneralProjectID], a.state.ActiveSession, a.newChatShown(), a.tasks.Open, a.usage.Open, a.preview}
	}, func() {
		items := a.generalSessions()
		ui.Column().Key("general-chats").Style(style.NoShrink(true), style.Padding(8, 0, 4, 0), style.Gap(1)).Children(func() {
			row := ui.Row().Key("general-chats-heading").Style(style.Height(heightRow), style.NoShrink(true), style.Padding(0, 2, 0, 10), style.Gap(2))
			row.Children(func() {
				title := ui.ButtonBase().Key("general-title").Label(T("Chats")).Style(style.Height(heightRow), style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Gap(0), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
				if len(items) > 0 {
					title.Style(themeStyle(func() style.Attr {
						return style.Hover(style.TextColor(fg))
					}))
				}
				title.Children(func() {
					ui.Text(T("Chats")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), style.FontWeight(600), style.SingleLine(true))
					if n := len(items); n > 0 {
						ui.Box().Style(style.Height(16), style.Padding(0, 5), style.Radius(8), themeStyle(func() style.Attr {
							return style.Background(fg.Alpha(.06))
						}), style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, 0, 4)).Children(func() {
							ui.Textf("%d", n).Style(themeStyle(func() style.Attr {
								return style.FontSize(textMicro)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							})).ContentTransition(ui.ContentTransition{Numeric: true})
						})
					}
					ui.Box().Style(style.Grow(1))
					if a.generalCollapsed && len(items) > 0 {
						a.projectActivity(workspace.GeneralProjectID)
					}
				})
				if len(items) > 0 {
					title.OnClick(modelAction(func() { a.generalCollapsed = !a.generalCollapsed }))
				}

				tone := faint
				row.Group()
				if len(items) > 0 {

					foldLabel := T("Collapse chats")
					if a.generalCollapsed {

						foldLabel = T("Expand chats")
					}
					toneButton("general-fold", foldLabel, tone, func() {
						ic := icon("chevron").Style(style.Width(12), style.Height(12))
						foldChevron(ic, func() bool { return !a.generalCollapsed })
					}).Style(style.Width(24), style.Height(24), themeStyle(func() style.Attr {
						return style.GroupHover(style.TextColor(muted))
					})).OnClick(modelAction(func() { a.generalCollapsed = !a.generalCollapsed }))
				}
				a.addButton("new-general-chat", T("Chats"), 24, func() bool {
					a.selectGeneralProject()
					return workspace.IsGeneralProject(a.state.ActiveProject)
				})
			})
			if len(items) == 0 || a.generalCollapsed {
				return
			}
			limit := len(items)
			if !a.showAll[workspace.GeneralProjectID] && limit > sessionsShown {
				limit = sessionsShown
			}
			listContent := func() {
				ui.Column().Key("general-chats-items").Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
					for i := 0; i < limit; i++ {
						a.sessionButton(items[i])
					}
					if len(items) > sessionsShown {
						modelShow(func() bool {
							return !a.showAll[workspace.GeneralProjectID]
						}, func() {
							rem := len(items) - limit
							label := Tf("Show more · %d", rem)
							e := ui.ButtonBase().Key("general-more").Label(label).Style(style.Height(heightSmall), style.Padding(0, 8), style.Radius(radiusControl), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
							e.Style(themeStyle(func() style.Attr {
								return style.Hover(style.
									Background(fillHover), style.TextColor(muted))
							}))

							e.Children(func() {
								ui.Text(label).Style(themeStyle(func() style.Attr {
									return style.FontSize(textSmall)
								}))
							}).OnClick(modelAction(func() { a.showAll[workspace.GeneralProjectID] = true }))
						}, func() {
							label := T("Show less")
							e := ui.ButtonBase().Key("general-less").Label(label).Style(style.Height(heightSmall), style.Padding(0, 8), style.Radius(radiusControl), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
							e.Style(themeStyle(func() style.Attr {
								return style.Hover(style.
									Background(fillHover), style.TextColor(muted))
							}))

							e.Children(func() {
								ui.Text(label).Style(themeStyle(func() style.Attr {
									return style.FontSize(textSmall)
								}))
							}).OnClick(modelAction(func() { a.showAll[workspace.GeneralProjectID] = false }))
						})
					}
				})
			}
			if limit > sessionsShown {
				ui.ScrollView().Key("general-chats-scroll").Style(style.MaxHeight(180), style.Width(style.Fill)).Children(listContent)
			} else {
				listContent()
			}
		})
	})
}

// newChatView renders the dedicated New Conversation page with optional
// project selection, agent selection, and initial prompt composer.
func (a *App) newChatView() {
	if a.newChat.Agent == "" {
		a.newChat.Agent = a.defaultNewChatAgent()
	}
	scroll := ui.ScrollView().Key("new-chat-scroll").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
	scroll.Children(func() {
		col := ui.Column().Key("new-chat-page").Style(style.Width(style.Fill), style.MinHeight(420), style.Align(style.Center), style.Justify(style.Center), style.Padding(40, 24), style.Gap(18))
		appear(col, style.Transform{Y: 8})
		col.Children(func() {
			ui.Column().Key("new-chat-container").Style(style.Width(style.Fill), style.MaxWidth(680), style.Gap(16)).Children(func() {
				// Header
				ui.Column().Key("new-chat-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Margin(0, 0, 4, 0)).Children(func() {
					ui.Image(func() ui.ImageSource {
						currentModel().appearance.Get()
						return carrelMarkImage()
					}).Style(style.Width(40), style.Height(40), style.NoShrink(true))
					ui.Text(T("Start a new conversation")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textDisplay)
					}), style.FontWeight(700))
				})

				// Composer card
				composer := ui.Column().Key("new-chat-composer").Style(style.Width(style.Fill), style.Radius(radiusDialog), themeStyle(func() style.Attr {
					return style.Background(bgSide)
				}), style.BorderWidth(1), themeStyle(func() style.Attr {
					return style.BorderColor(edge)
				}), style.Padding(14, 16, 12, 16), style.Gap(12))
				if !dark {
					composer.Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: -2, Color: style.RGBA(15, 23, 42, .06)}))
				} else {
					composer.Style(style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: -4, Color: style.RGBA(0, 0, 0, .28)}))
				}
				composer.Children(func() {
					input := ui.TextArea(bindField(&a.newChat.Prompt)).
						Placeholder(T("Ask anything, or leave empty to start an interactive session…")).Key("new-chat-prompt").
						Label(T("Message")).
						Style(style.MinHeight(84), style.MaxHeight(200), themeStyle(func() style.Attr {
							return style.FontSize(textLabel)
						}), style.Width(style.Fill))
					if a.newChat.focusPrompt {
						input.Focus()
						a.newChat.focusPrompt = false
					}

					// Controls row: project picker + agent picker + start button
					ui.Row().Key("new-chat-controls").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						a.newChatProjectPicker()
						a.newChatAgentPicker()
						ui.Spacer()
						startLabel := T("Start session")
						if strings.TrimSpace(a.newChat.Prompt) != "" {
							startLabel = T("Send")
						}
						found, known := a.agentsFound[a.newChat.Agent]
						unavailable := a.newChat.Agent != "Shell" && known && !found
						primaryButton("new-chat-start", startLabel).Disabled(unavailable).Style(style.Padding(0, 14, 0, 14)).OnClick(modelAction(a.submitNewChat))
					})
				})
				modelShow(func() bool {
					return a.newChat.Error != ""
				}, func() {
					ui.Row().Key("new-chat-error").Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
						return style.Background(danger.step(3))
					}), style.BorderWidth(1), themeStyle(func() style.Attr {
						return style.BorderColor(danger.step(6))
					}), style.Align(style.Center)).Children(func() {
						icon("alert").Style(style.Width(15), style.Height(15), themeStyle(func() style.Attr {
							return style.TextColor(danger.step(11))
						}))
						ui.Text(modelValue(func() string {
							return a.newChat.Error
						})).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), themeStyle(func() style.Attr {
							return style.TextColor(danger.step(11))
						}), style.Grow(1), style.MinWidth(0))
					})
				})

				// Quick agent selector chips
				ui.Row().Key("new-chat-agents").Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
					for _, name := range defaultAgents {
						found, known := a.agentsFound[name]
						usable := !known || found
						active := a.newChat.Agent == name
						e := ui.ButtonBase().Key("pick-agent-"+name).Label(name).Style(style.Height(30), style.Padding(0, 10), style.Gap(6), style.Radius(15), themeStyle(func() style.Attr {
							return style.Background(bgSide)
						}), style.BorderWidth(1), themeStyle(func() style.Attr {
							return style.BorderColor(edge)
						}), themeStyle(func() style.Attr {
							return style.TextColor(muted)
						})).Disabled(!usable)
						switch {
						case !usable:
							e.Style(ui.LiveOpacity(.45))
						case active:
							e.Style(themeStyle(func() style.Attr {
								return style.Background(fillActive)
							})).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
								return style.BorderColor(accent.Alpha(.5))
							})).Style(themeStyle(func() style.Attr {
								return style.TextColor(accentInk)
							}))
						default:

							e.Style(themeStyle(func() style.Attr {
								return style.Hover(style.Background(fillHover), style.TextColor(fg))
							}))
						}
						e.Style(fade).Children(func() {
							agentIcon(name, 16)
							ui.Text(name).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), style.SingleLine(true))
						}).OnClick(modelAction(func() {
							a.newChat.Agent = name
							a.newChat.Error = ""
						}))
					}
					// Terminal option
					shellActive := a.newChat.Agent == "Shell"
					se := ui.ButtonBase().Key("pick-agent-Shell").Label(T("Terminal")).Style(style.Height(30), style.Padding(0, 10), style.Gap(6), style.Radius(15), themeStyle(func() style.Attr {
						return style.Background(bgSide)
					}), style.BorderWidth(1), themeStyle(func() style.Attr {
						return style.BorderColor(edge)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					if shellActive {
						se.Style(themeStyle(func() style.Attr {
							return style.Background(fillActive)
						})).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
							return style.BorderColor(accent.Alpha(.5))
						})).Style(themeStyle(func() style.Attr {
							return style.TextColor(accentInk)
						}))
					} else {
						se.Style(themeStyle(func() style.Attr {
							return style.Hover(style.
								Background(fillHover), style.TextColor(fg))
						}))
					}

					se.Style(fade).Children(func() {
						icon("terminal").Style(style.Width(14), style.Height(14))
						ui.Text(T("Terminal")).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.SingleLine(true))
					}).OnClick(modelAction(func() {
						a.newChat.Agent = "Shell"
						a.newChat.Error = ""
					}))
				})

				// Scope hint
				ui.Row().Key("new-chat-scope").Style(style.Width(style.Fill), style.Justify(style.Center), style.Gap(6), style.Align(style.Center)).Children(func() {
					if a.newChat.ProjectID == "" || workspace.IsGeneralProject(a.newChat.ProjectID) {
						icon("chat").Style(style.Width(13), style.Height(13), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
						ui.Text(T("Runs in Carrel data directory")).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
					} else if p := a.state.Project(a.newChat.ProjectID); p != nil {
						icon("folder").Style(style.Width(13), style.Height(13), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
						ui.Text(modelValue(func() string {
							return p.Root
						})).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}), style.SingleLine(true), style.MaxWidth(520)).Tooltip(modelValue(func() string {
							return p.Root
						}))
					}
				})
			})
		})
	})
}

func (a *App) newChatProjectPicker() {
	ids := make([]string, 0, len(a.state.Projects)+2)
	ids = append(ids, "")
	for _, p := range a.state.Projects {
		ids = append(ids, p.ID)
	}
	ids = append(ids, addProjectChoice)

	labelOf := func(id string) string {
		if id == "" || workspace.IsGeneralProject(id) {
			return T("No project")
		}
		if id == addProjectChoice {
			return T("Add project") + "…"
		}
		if p := a.state.Project(id); p != nil {
			if p.GroupID != "" {
				if g := a.state.ProjectGroup(p.GroupID); g != nil {
					return g.Name + " / " + p.Name
				}
			}
			return p.Name
		}
		return id
	}

	pick := a.newChat.ProjectID
	if workspace.IsGeneralProject(pick) {
		pick = ""
	}
	sel := ui.SelectBase(bindField(&pick))
	sel.Trigger.Key("new-chat-project")
	trigger := sel.Trigger.Label(T("Project")).Style(style.Height(heightRow)).Style(style.Padding(0, 10)).Style(style.Gap(6)).Style(style.Radius(radiusControl)).Style(themeStyle(func() style.Attr {
		return style.Background(controlFace)
	})).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(controlBorder)
	})).Style(themeStyle(func() style.Attr {
		return style.TextColor(fg)
	}))
	if sel.Open() {
		trigger.Style(style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(accent)
		}))
	} else {
		trigger.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}

	trigger.Style(fade).Children(func() {
		if pick == "" {
			icon("chat").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		} else {
			icon("folder").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}
		ui.Text(labelOf(pick)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.MaxWidth(180))
		icon("down").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	selectOptions(sel, pick, ids, labelOf)
	if pick != a.newChat.ProjectID {
		if pick == addProjectChoice {
			a.editProject("")
			return
		}
		a.newChat.ProjectID = pick
		a.newChat.Error = ""
	}
}

func (a *App) newChatAgentPicker() {
	options := make([]string, 0, len(defaultAgents)+1)
	options = append(options, defaultAgents...)
	options = append(options, "Shell")
	labelOf := func(id string) string {
		if id == "Shell" {
			return T("Terminal")
		}
		if found, known := a.agentsFound[id]; known && !found {
			return id + " · " + T("Not installed")
		}
		return id
	}
	pick := a.newChat.Agent
	if pick == "" {
		pick = a.defaultNewChatAgent()
	}
	sel := ui.SelectBase(bindField(&pick))
	sel.Trigger.Key("new-chat-agent")
	trigger := sel.Trigger.Label(T("Agent")).Style(style.Height(heightRow)).Style(style.Padding(0, 10)).Style(style.Gap(6)).Style(style.Radius(radiusControl)).Style(themeStyle(func() style.Attr {
		return style.Background(controlFace)
	})).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(controlBorder)
	})).Style(themeStyle(func() style.Attr {
		return style.TextColor(fg)
	}))
	if sel.Open() {
		trigger.Style(style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(accent)
		}))
	} else {
		trigger.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}

	trigger.Style(fade).Children(func() {
		if pick == "Shell" {
			icon("terminal").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		} else {
			agentIcon(pick, 16)
		}
		ui.Text(labelOf(pick)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.MaxWidth(160))
		icon("down").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	selectOptions(sel, pick, options, labelOf)
	if pick != a.newChat.Agent {
		a.newChat.Agent = pick
		a.newChat.Error = ""
	}
}
