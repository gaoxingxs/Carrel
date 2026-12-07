package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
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
func (a *App) newChatButton(c *ui.Context) {
	navButton(c, "new-chat-button", T("New conversation"), a.newChatShown()).Children(func() {
		icon(c, "new-chat").Size(15, 15)
		ui.Text(c, T("New conversation")).FontSize(textLabel).FontWeight(500)
	}).OnClick(a.openNewChat).Tooltip(shortcut("L"))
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

// generalChatsSection renders projectless chats in the sidebar below Projects,
// sharing the Projects heading typography and project add-button behavior.
func (a *App) generalChatsSection(c *ui.Context) {
	items := a.generalSessions()
	ui.Column(c.Key("general-chats")).Shrink(0).Padding(4, 0, 4, 0).Gap(1).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
		row := ui.Row(c.Key("general-chats-heading")).Height(heightRow).Shrink(0).Padding(0, 6, 0, 14).Gap(2)
		row.Children(func() {
			title := ui.ButtonBase(c.Key("general-title")).Label(T("Chats")).Height(heightRow).Grow(1).MinWidth(0).Justify(ui.Start).Gap(0).TextColor(muted)
			if len(items) > 0 && title.Hovered() {
				title.TextColor(fg)
			}
			title.Children(func() {
				ui.Text(c, T("Chats")).FontSize(textBody).FontWeight(600).SingleLine()
				if n := len(items); n > 0 {
					ui.Box(c).Height(16).Padding(0, 5).Radius(8).Background(fg.Alpha(.06)).Center().Margin(0, 0, 0, 4).Children(func() {
						ui.Textf(c, "%d", n).FontSize(textMicro).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
					})
				}
				ui.Box(c).Grow(1)
				if a.generalCollapsed && len(items) > 0 {
					a.projectActivity(c, workspace.GeneralProjectID)
				}
			})
			if len(items) > 0 {
				title.OnClick(func() { a.generalCollapsed = !a.generalCollapsed })
			}

			tone := faint
			if row.Hovered() {
				tone = muted
			}
			if len(items) > 0 {
				turn := float32(90)
				foldLabel := T("Collapse chats")
				if a.generalCollapsed {
					turn = 0
					foldLabel = T("Expand chats")
				}
				toneButton(c, "general-fold", foldLabel, tone, func() {
					ic := icon(c, "chevron").Size(12, 12)
					ic.Rotate(ic.AnimateTo("turn", turn, ui.Snappy))
				}).Size(24, 24).OnClick(func() { a.generalCollapsed = !a.generalCollapsed })
			}
			a.addButton(c, "new-general-chat", T("Chats"), 24, func() bool {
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
			ui.Column(c.Key("general-chats-items")).FillWidth().Padding(0, 4, 0, 4).Gap(1).Children(func() {
				for i := 0; i < limit; i++ {
					a.sessionButton(c, items[i])
				}
				if len(items) > sessionsShown {
					if !a.showAll[workspace.GeneralProjectID] {
						rem := len(items) - limit
						label := Tf("Show more · %d", rem)
						e := ui.ButtonBase(c.Key("general-more")).Label(label).Height(heightSmall).Padding(0, 8).Radius(radiusControl).TextColor(faint)
						if e.Hovered() {
							e.Background(fillHover).TextColor(muted)
						}
						e.Children(func() { ui.Text(c, label).FontSize(textSmall) }).OnClick(func() { a.showAll[workspace.GeneralProjectID] = true })
					} else {
						label := T("Show less")
						e := ui.ButtonBase(c.Key("general-less")).Label(label).Height(heightSmall).Padding(0, 8).Radius(radiusControl).TextColor(faint)
						if e.Hovered() {
							e.Background(fillHover).TextColor(muted)
						}
						e.Children(func() { ui.Text(c, label).FontSize(textSmall) }).OnClick(func() { a.showAll[workspace.GeneralProjectID] = false })
					}
				}
			})
		}
		if limit > sessionsShown {
			ui.Scroll(c.Key("general-chats-scroll")).MaxHeight(180).FillWidth().Children(listContent)
		} else {
			listContent()
		}
	})
}

// newChatView renders the dedicated New Conversation page with optional
// project selection, agent selection, and initial prompt composer.
func (a *App) newChatView(c *ui.Context) {
	if a.newChat.Agent == "" {
		a.newChat.Agent = a.defaultNewChatAgent()
	}
	scroll := ui.Scroll(c.Key("new-chat-scroll")).Grow(1).FillWidth().MinHeight(0)
	scroll.Children(func() {
		col := ui.Column(c.Key("new-chat-page")).FillWidth().MinHeight(420).Center().Padding(40, 24).Gap(18)
		appear(c, col, ui.Pose{Y: 8, Fade: 1})
		col.Children(func() {
			ui.Column(c.Key("new-chat-container")).FillWidth().MaxWidth(680).Gap(16).Children(func() {
				// Header
				ui.Column(c.Key("new-chat-header")).FillWidth().Center().Gap(8).Margin(0, 0, 4, 0).Children(func() {
					ui.Image(c, carrelMarkImage()).Size(40, 40).Shrink(0)
					ui.Text(c, T("Start a new conversation")).FontSize(textDisplay).FontWeight(700)
				})

				// Composer card
				composer := ui.Column(c.Key("new-chat-composer")).FillWidth().Radius(radiusDialog).Background(bgSide).Border(1, edge).Padding(14, 16, 12, 16).Gap(12)
				if !dark {
					composer.Shadow(0, 2, 12, -2, ui.RGBA(15, 23, 42, .06))
				} else {
					composer.Shadow(0, 4, 16, -4, ui.RGBA(0, 0, 0, .28))
				}
				composer.Children(func() {
					input := ui.TextArea(c.Key("new-chat-prompt"), &a.newChat.Prompt).
						Label(T("Message")).
						Placeholder(T("Ask anything, or leave empty to start an interactive session…")).
						MinHeight(84).MaxHeight(200).FontSize(textLabel).FillWidth()
					if a.newChat.focusPrompt {
						input.Focus()
						a.newChat.focusPrompt = false
					}

					// Controls row: project picker + agent picker + start button
					ui.Row(c.Key("new-chat-controls")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						a.newChatProjectPicker(c)
						a.newChatAgentPicker(c)
						ui.Spacer(c)
						startLabel := T("Start session")
						if strings.TrimSpace(a.newChat.Prompt) != "" {
							startLabel = T("Send")
						}
						found, known := a.agentsFound[a.newChat.Agent]
						unavailable := a.newChat.Agent != "Shell" && known && !found
						primaryButton(c, "new-chat-start", startLabel).Disabled(unavailable).PaddingX(14).OnClick(a.submitNewChat)
					})
				})

				if a.newChat.Error != "" {
					ui.Row(c.Key("new-chat-error")).FillWidth().Padding(10, 12).Gap(8).Radius(radiusControl).
						Background(danger.step(3)).Border(1, danger.step(6)).AlignItems(ui.Center).Children(func() {
						icon(c, "alert").Size(15, 15).TextColor(danger.step(11))
						ui.Text(c, a.newChat.Error).FontSize(textBody).TextColor(danger.step(11)).Grow(1).MinWidth(0)
					})
				}

				// Quick agent selector chips
				ui.Row(c.Key("new-chat-agents")).FillWidth().Gap(6).Wrap().Justify(ui.Center).Children(func() {
					for _, name := range defaultAgents {
						found, known := a.agentsFound[name]
						usable := !known || found
						active := a.newChat.Agent == name
						e := ui.ButtonBase(c.Key("pick-agent-"+name)).Label(name).Height(30).Padding(0, 10).Gap(6).Radius(15).
							Background(bgSide).Border(1, edge).TextColor(muted).Disabled(!usable)
						switch {
						case !usable:
							e.Opacity(.45)
						case active:
							e.Background(fillActive).Border(1, accent.Alpha(.5)).TextColor(accentInk)
						case e.Hovered():
							e.Background(fillHover).TextColor(fg)
						}
						e.Transition(fade).Children(func() {
							agentIcon(c, name, 16)
							ui.Text(c, name).FontSize(textSmall).SingleLine()
						}).OnClick(func() {
							a.newChat.Agent = name
							a.newChat.Error = ""
						})
					}
					// Terminal option
					shellActive := a.newChat.Agent == "Shell"
					se := ui.ButtonBase(c.Key("pick-agent-Shell")).Label(T("Terminal")).Height(30).Padding(0, 10).Gap(6).Radius(15).
						Background(bgSide).Border(1, edge).TextColor(muted)
					if shellActive {
						se.Background(fillActive).Border(1, accent.Alpha(.5)).TextColor(accentInk)
					} else if se.Hovered() {
						se.Background(fillHover).TextColor(fg)
					}
					se.Transition(fade).Children(func() {
						icon(c, "terminal").Size(14, 14)
						ui.Text(c, T("Terminal")).FontSize(textSmall).SingleLine()
					}).OnClick(func() {
						a.newChat.Agent = "Shell"
						a.newChat.Error = ""
					})
				})

				// Scope hint
				ui.Row(c.Key("new-chat-scope")).FillWidth().Justify(ui.Center).Gap(6).AlignItems(ui.Center).Children(func() {
					if a.newChat.ProjectID == "" || workspace.IsGeneralProject(a.newChat.ProjectID) {
						icon(c, "chat").Size(13, 13).TextColor(faint)
						ui.Text(c, T("Runs in Carrel data directory")).FontSize(textSmall).TextColor(faint)
					} else if p := a.state.Project(a.newChat.ProjectID); p != nil {
						icon(c, "folder").Size(13, 13).TextColor(faint)
						ui.Text(c, p.Root).FontSize(textSmall).TextColor(faint).SingleLine().MaxWidth(520).Tooltip(p.Root)
					}
				})
			})
		})
	})
}

func (a *App) newChatProjectPicker(c *ui.Context) {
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
	sel := ui.SelectBase(c.Key("new-chat-project"), &pick)
	trigger := sel.Trigger.Label(T("Project")).Height(heightRow).Padding(0, 10).Gap(6).Radius(radiusControl).
		Background(controlFace).Border(1, controlBorder).TextColor(fg)
	if sel.Open() {
		trigger.Border(1, accent)
	} else if trigger.Hovered() {
		trigger.Background(fillHover)
	}
	trigger.Transition(fade).Children(func() {
		if pick == "" {
			icon(c, "chat").Size(14, 14).TextColor(muted)
		} else {
			icon(c, "folder").Size(14, 14).TextColor(muted)
		}
		ui.Text(c, labelOf(pick)).FontSize(textBody).SingleLine().MaxWidth(180)
		icon(c, "down").Size(12, 12).TextColor(muted)
	})
	selectOptions(c, sel, pick, ids, labelOf)
	if pick != a.newChat.ProjectID {
		if pick == addProjectChoice {
			a.editProject("")
			return
		}
		a.newChat.ProjectID = pick
		a.newChat.Error = ""
	}
}

func (a *App) newChatAgentPicker(c *ui.Context) {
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
	sel := ui.SelectBase(c.Key("new-chat-agent"), &pick)
	trigger := sel.Trigger.Label(T("Agent")).Height(heightRow).Padding(0, 10).Gap(6).Radius(radiusControl).
		Background(controlFace).Border(1, controlBorder).TextColor(fg)
	if sel.Open() {
		trigger.Border(1, accent)
	} else if trigger.Hovered() {
		trigger.Background(fillHover)
	}
	trigger.Transition(fade).Children(func() {
		if pick == "Shell" {
			icon(c, "terminal").Size(14, 14).TextColor(muted)
		} else {
			agentIcon(c, pick, 16)
		}
		ui.Text(c, labelOf(pick)).FontSize(textBody).SingleLine().MaxWidth(160)
		icon(c, "down").Size(12, 12).TextColor(muted)
	})
	selectOptions(c, sel, pick, options, labelOf)
	if pick != a.newChat.Agent {
		a.newChat.Agent = pick
		a.newChat.Error = ""
	}
}
