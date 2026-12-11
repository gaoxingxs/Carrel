package desktop

import (
	"cmp"
	"slices"
	"strings"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func operationLabel(action string) string {
	switch action {
	case "create":
		return T("New session")
	case "stop":
		return T("Stop process")
	case "resume":
		return T("Resume")
	default:
		return T("Restart")
	}
}

func operationStateLabel(state string) string {
	switch state {
	case "sending":
		return T("Submitting…")
	case "accepted":
		return T("Accepted")
	case "executing":
		return T("Executing…")
	case "succeeded":
		return T("Succeeded")
	case "failed":
		return T("Failed")
	default:
		return T("Outcome unknown. Check the session state before starting another operation.")
	}
}

func (a *App) deviceOperationStatus(v *deviceView) {
	modelShow(
		func() bool {
			return v.operationErr != ""
		}, func() {
			ui.Text(modelValue(func() string {
				return v.operationErr
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), themeStyle(func() s.Attr {
				return s.TextColor(red)
			}))
		})
	modelDynamic(func() *deviceOperation { return v.operation }, func(p *deviceOperation) {
		if p == nil {
			return
		}
		ui.Row().Key("device-operation-status").Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 10), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(fg.Alpha(.04))
		}), s.BorderWidth(1), themeStyle(func() s.Attr {
			return s.BorderColor(edge)
		})).Children(func() {
			ui.Text(modelValue(func() string {
				return operationLabel(p.request.Operation.Action) + " · " + operationStateLabel(p.state)
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), s.Grow(1), s.MinWidth(0)).Tooltip(modelValue(
				func() string {
					return p.err
				}))
			modelShow(func() bool {
				return p.err != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return p.err
				})).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(red)
				}), s.MaxWidth(220))
			})
			modelSection(func() any { return []any{p.state, p.result.SessionID, slices.Clone(v.entries)} }, func() {
				if p.state == "succeeded" && p.result.SessionID != "" {
					for _, e := range v.entries {
						if e.Kind == "session" && e.ID == p.result.SessionID {
							button("open-operation-result", T("Open")).OnClick(modelAction(func() { a.selectDeviceSession(v, e) }))
							break
						}
					}
				}
			})
			modelShow(func() bool {
				return p.state == "succeeded" || p.state == "failed" || p.state == "unknown"
			}, func() {
				button("review-operation", T("Reviewed result")).Disabled(modelValue(func() bool {
					return p.saving
				})).OnClick(modelAction(func() { a.reviewDeviceOperation(v) }))
			})
		})
	})
}

func (a *App) deviceOperateNotice(v *deviceView) {
	modelShow(func() bool {
		return !a.deviceCanOperate(v)
	}, func() {
		ui.Row().Key("device-operate-notice").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			icon("alert").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
			ui.Text(modelValue(func() string {
				return a.deviceOperateBlockReason(v)
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
		})
	})
}

func (a *App) deviceSessionActions(v *deviceView, e remote.DirectoryEntry) {
	if !slices.Contains(v.capabilities, remote.CapabilityOperations) {
		ui.Row().Key("device-session-actions").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			button("remote-detach", T("Close view")).OnClick(modelAction(func() { v.session = ""; a.syncDeviceConversation() }))
		})
		return
	}
	can := func() bool { return a.deviceCanOperate(v) }
	reason := func() string { return a.deviceOperateBlockReason(v) }
	ui.Row().Key("device-session-actions").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		if e.State == "running" || e.State == "starting" || e.State == "unknown" {
			button("remote-stop", T("Stop process")).Disabled(modelValue(func() bool {
				return !can() || e.State != "running" || v.stopPreview != nil
			})).Tooltip(modelValue(reason)).OnClick(modelAction(func() { a.previewDeviceStop(v, e) }))
		} else if e.Resume == "resume" || e.Resume == "restart" {
			button("remote-resume", operationLabel(e.Resume)).Disabled(modelValue(func() bool {
				return !can() || e.State != "stopped"
			})).Tooltip(modelValue(reason)).OnClick(modelAction(func() {
				a.submitDeviceOperation(v, remote.Operation{Action: e.Resume, SessionID: e.ID})
			}))
		}
		button("remote-detach", T("Close view")).OnClick(modelAction(func() { v.session = ""; a.syncDeviceConversation() }))
	})
}

func (v *deviceView) launchableAgents() []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range v.entries {
		if e.Kind != "checkout" {
			continue
		}
		for _, ag := range e.Launch {
			if ag != "" && !seen[ag] {
				seen[ag] = true
				out = append(out, ag)
			}
		}
	}
	return out
}

func (a *App) deviceTargetView(v *deviceView, e remote.DirectoryEntry) {
	can := func() bool { return a.deviceCanOperate(v) }
	ui.Column().Key("remote-target:"+e.Kind+":"+e.ID).Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16, 20, 40, 20)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(600), s.Gap(14)).Children(func() {
			// Target header
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				glyph := "folder"
				if e.Kind == "checkout" {
					glyph = "branch"
				}
				icon(glyph).Style(s.Width(20), s.Height(20), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(cmp.Or(e.Name, e.ID)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textHeading)
					}), s.FontWeight(600), s.SingleLine(true))
					if e.Path != "" {
						ui.Text(e.Path).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}), s.SingleLine(true)).Tooltip(e.Path)
					}
				})
			})
			if e.Missing {
				ui.Text(T("Remote folder is unavailable")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), themeStyle(func() s.Attr {
					return s.TextColor(red)
				}))
			}
			if !slices.Contains(v.capabilities, remote.CapabilityOperations) {
				ui.Text(T("This device does not support session lifecycle operations")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
				return
			}
			type targetCheckoutSnap struct {
				id, label string
				missing   bool
				launch    string
			}
			targetCheckouts := func() ([]remote.DirectoryEntry, []targetCheckoutSnap) {
				var checkouts []remote.DirectoryEntry
				var snaps []targetCheckoutSnap
				for _, entry := range v.entries {
					if entry.Kind == "checkout" && (e.Kind == "checkout" && entry.ID == e.ID || e.Kind == "project" && entry.Project == e.ID) {
						checkouts = append(checkouts, entry)
						snaps = append(snaps, targetCheckoutSnap{
							id:      entry.ID,
							label:   cmp.Or(entry.Branch, entry.Name, entry.ID),
							missing: entry.Missing,
							launch:  strings.Join(entry.Launch, "\x00"),
						})
					}
				}
				return checkouts, snaps
			}
			modelSection(func() any {
				_, snaps := targetCheckouts()
				return []any{v.createCheckout, v.createAgent, snaps}
			}, func() {
				checkouts, _ := targetCheckouts()
				var choices []string
				labels := map[string]string{}
				for _, entry := range checkouts {
					choices = append(choices, entry.ID)
					labels[entry.ID] = cmp.Or(entry.Branch, entry.Name, entry.ID)
				}
				if !slices.ContainsFunc(checkouts, func(c remote.DirectoryEntry) bool { return c.ID == v.createCheckout }) {
					v.createCheckout = ""
					if len(checkouts) > 0 {
						v.createCheckout = checkouts[0].ID
					}
				}
				var checkout remote.DirectoryEntry
				for _, c := range checkouts {
					if c.ID == v.createCheckout {
						checkout = c
					}
				}
				if !slices.Contains(checkout.Launch, v.createAgent) {
					v.createAgent = ""
					if len(checkout.Launch) > 0 {
						v.createAgent = checkout.Launch[0]
					}
				}
				agents := checkout.Launch
				submit := func() {
					if !can() || checkout.Missing || v.createAgent == "" {
						return
					}
					a.submitDeviceOperation(v, remote.Operation{
						Action:   "create",
						Project:  checkout.Project,
						Checkout: checkout.ID,
						Agent:    v.createAgent,
						Prompt:   strings.TrimSpace(v.createPrompt),
					})
				}
				face := func() s.Color { c, _ := composerFace(); return c }
				rim := func() s.Color { _, r := composerFace(); return r }
				composer := ui.Column().Key("remote-target-composer").Style(
					s.Width(s.Fill), s.Radius(radiusSurface+4), s.Padding(10, 10, 8, 10), s.Gap(8),
					themeStyle(func() s.Attr { return s.Background(face()) }),
					s.BorderWidth(1), themeStyle(func() s.Attr { return s.BorderColor(rim()) }),
				)
				composer.Children(func() {
					input := ui.TextArea(bindField(&v.createPrompt)).
						Placeholder(T("Ask anything, or leave empty to start an interactive session…")).
						Lines(2, 6)
					modelState := currentModel()
					input.OnTextKey(func(k ui.TextKey) bool {
						if k.Key != ui.KeyEnter || k.Mods != 0 {
							return false
						}
						v.createPrompt = k.Text()
						submit()
						modelState.publish()
						return true
					})
					input.Key("remote-target-prompt").Label(T("Message")).Style(
						s.Width(s.Fill), s.MinWidth(0), s.MinHeight(52),
						s.Padding(4, 6), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent),
						themeStyle(func() s.Attr { return s.FontSize(textBody) }),
					)
					ui.Row().Key("remote-create").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						if e.Kind == "project" && len(choices) > 1 {
							dropdownOf("remote-checkout", &v.createCheckout, choices, func(id string) string { return labels[id] }, "").Label(T("Worktree")).Style(s.Grow(1), s.MinWidth(0)).Disabled(modelValue(func() bool { return !can() }))
						}
						if len(agents) > 0 {
							dropdownOf("remote-agent", &v.createAgent, agents, agentLabel, "").Label(T("Agent")).Style(s.Width(160)).Disabled(modelValue(func() bool { return !can() }))
						}
						ui.Spacer()
						primaryButton("remote-create-session", T("New session")).Disabled(modelValue(func() bool {
							return !can() || checkout.Missing || v.createAgent == ""
						})).Tooltip(modelValue(func() string { return a.deviceOperateBlockReason(v) })).OnClick(modelAction(submit))
					})
				})
				a.deviceOperateNotice(v)
			})
		})
	})
}

func (a *App) deviceNewChatView(v *deviceView) {
	can := func() bool { return a.deviceCanOperate(v) }
	modelState := currentModel()
	ui.Column().Key("remote-new-chat-page").Style(
		s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
		s.Align(s.Center), s.Justify(s.Center),
		s.Padding(20, 24, 48, 24), s.Gap(16),
	).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Align(s.Center), s.Gap(16)).Children(func() {
			// Header
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				ui.Image(func() ui.ImageSource {
					currentModel().appearance.Get()
					return carrelMarkImage()
				}).Style(s.Width(42), s.Height(42), s.NoShrink(true))
				ui.Text(Tf("Start a session on %s", cmp.Or(v.target.Name, v.target.Endpoint))).Style(themeStyle(func() s.Attr {
					return s.FontSize(textDisplay)
				}), s.FontWeight(700), s.SingleLine(true))
			})

			type targetChoice struct {
				id       string
				label    string
				project  string
				checkout string
				missing  bool
				launch   []string
			}
			type targetChoiceSnap struct {
				id, label, project, checkout string
				missing                      bool
				launch                       string
			}
			buildChoices := func() ([]targetChoice, []targetChoiceSnap) {
				projectNames := map[string]string{}
				for _, e := range v.entries {
					if e.Kind == "project" {
						projectNames[e.ID] = cmp.Or(e.Name, e.ID)
					}
				}
				hostAgents := v.launchableAgents()
				choices := []targetChoice{{
					id:       workspace.GeneralProjectID,
					label:    T("No project"),
					project:  workspace.GeneralProjectID,
					checkout: workspace.CheckoutKey(workspace.GeneralProjectID, ""),
					launch:   hostAgents,
				}}
				for _, e := range v.entries {
					if e.Kind != "checkout" || workspace.IsGeneralProject(e.Project) {
						continue
					}
					pName := cmp.Or(projectNames[e.Project], e.Project)
					lbl := pName
					if e.ID != workspace.CheckoutKey(e.Project, "") {
						lbl = pName + " / " + cmp.Or(e.Branch, e.Name, e.ID)
					}
					choices = append(choices, targetChoice{
						id:       e.ID,
						label:    lbl,
						project:  e.Project,
						checkout: e.ID,
						missing:  e.Missing,
						launch:   e.Launch,
					})
				}
				snaps := make([]targetChoiceSnap, len(choices))
				for i, c := range choices {
					snaps[i] = targetChoiceSnap{
						id:       c.id,
						label:    c.label,
						project:  c.project,
						checkout: c.checkout,
						missing:  c.missing,
						launch:   strings.Join(c.launch, "\x00"),
					}
				}
				return choices, snaps
			}

			modelSection(func() any {
				_, snaps := buildChoices()
				return []any{v.createProject, v.createCheckout, v.newChatAgent, snaps, slices.Clone(v.capabilities)}
			}, func() {
				choices, _ := buildChoices()

				selectedID := v.createCheckout
				if selectedID == "" && v.createProject != "" {
					for _, c := range choices {
						if c.project == v.createProject {
							selectedID = c.id
							break
						}
					}
				}
				var cur targetChoice
				foundChoice := false
				for _, c := range choices {
					if c.id == selectedID {
						cur = c
						foundChoice = true
						break
					}
				}
				if !foundChoice {
					if len(choices) > 1 {
						cur = choices[1]
					} else {
						cur = choices[0]
					}
					v.createProject, v.createCheckout = cur.project, cur.id
				}

				agents := cur.launch
				if !slices.Contains(agents, v.newChatAgent) {
					v.newChatAgent = ""
					for _, ag := range agents {
						if ag != "Shell" {
							v.newChatAgent = ag
							break
						}
					}
					if v.newChatAgent == "" && len(agents) > 0 {
						v.newChatAgent = agents[0]
					}
				}

				submit := func() {
					if !can() || cur.missing || v.newChatAgent == "" {
						return
					}
					a.submitDeviceOperation(v, remote.Operation{
						Action:   "create",
						Project:  cur.project,
						Checkout: cur.checkout,
						Agent:    v.newChatAgent,
						Prompt:   strings.TrimSpace(v.createPrompt),
					})
				}

				face := func() s.Color { c, _ := composerFace(); return c }
				rim := func() s.Color { _, r := composerFace(); return r }
				composer := ui.Column().Key("remote-new-chat-composer").Style(
					s.Width(s.Fill), s.Radius(radiusSurface+6), s.Padding(10, 10, 8, 10), s.Gap(6),
					themeStyle(func() s.Attr { return s.Background(face()) }),
					s.BorderWidth(1), themeStyle(func() s.Attr { return s.BorderColor(rim()) }),
					s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: -2, Color: s.RGBA(15, 23, 42, shadowAlpha()*.45)}),
				)
				composer.Style(themeStyle(func() s.Attr {
					return s.FocusWithin(
						s.BorderWidth(1.5),
						s.BorderColor(accent.Alpha(.65)),
						s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 20, Spread: -2, Color: accent.Alpha(.16)}),
					)
				}))
				composer.Style(fade).Children(func() {
					input := ui.TextArea(bindField(&v.createPrompt)).
						Placeholder(T("Ask anything, or leave empty to start an interactive session…")).
						Lines(3, 8)
					input.OnTextKey(func(k ui.TextKey) bool {
						if k.Key != ui.KeyEnter || k.Mods != 0 {
							return false
						}
						v.createPrompt = k.Text()
						submit()
						modelState.publish()
						return true
					})
					input.Key("remote-new-chat-prompt").Label(T("Message")).Style(
						s.Width(s.Fill), s.MinWidth(0), s.MinHeight(64),
						s.Padding(6, 8), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent),
						themeStyle(func() s.Attr { return s.FontSize(textLabel) }),
					)
					if v.createFocusPrompt {
						input.Focus()
						v.createFocusPrompt = false
					}

					ui.Row().Key("remote-new-chat-controls").Style(s.Width(s.Fill), s.Padding(2, 4), s.Gap(8), s.Align(s.Center)).Children(func() {
						ids := make([]string, len(choices))
						labels := make(map[string]string, len(choices))
						for i, c := range choices {
							ids[i] = c.id
							labels[c.id] = c.label
						}
						pick := cur.id
						sel := ui.SelectBase(bindField(&pick))
						sel.Trigger.Key("remote-new-chat-project").Label(T("Project")).Style(
							s.Height(28), s.Padding(0, 8), s.Gap(6), s.Radius(radiusControl),
							themeStyle(func() s.Attr { return s.Background(fillHover.Alpha(0)) }),
							themeStyle(func() s.Attr {
								if workspace.IsGeneralProject(cur.project) {
									return s.TextColor(muted)
								}
								return s.TextColor(fg)
							}),
							themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover), s.TextColor(fg)) }),
							fade,
						).Children(func() {
							glyph := "folder"
							if workspace.IsGeneralProject(cur.project) {
								glyph = "chat"
							}
							icon(glyph).Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr { return s.TextColor(muted) }))
							ui.Text(cur.label).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.SingleLine(true), s.MaxWidth(220))
							icon("down").Style(s.Width(12), s.Height(12), themeStyle(func() s.Attr { return s.TextColor(faint) }))
						}).OnChange(modelAction(func() {
							for _, c := range choices {
								if c.id == pick {
									v.createProject, v.createCheckout = c.project, c.id
									break
								}
							}
						}))
						selectOptions(sel, pick, ids, func(id string) string { return labels[id] })

						ui.Spacer()
						modelDynamic(func() bool { return strings.TrimSpace(v.createPrompt) != "" }, func(hasPrompt bool) {
							startLabel := T("Start session")
							startIcon := "arrow"
							if hasPrompt {
								startLabel = T("Send")
								startIcon = "send"
							}
							btn := ui.ButtonBase().Key("remote-new-chat-start").Label(startLabel).Disabled(modelValue(func() bool {
								return !can() || cur.missing || v.newChatAgent == ""
							})).Tooltip(modelValue(func() string { return a.deviceOperateBlockReason(v) })).Style(
								s.Height(30), s.Padding(0, 12, 0, 14), s.Gap(6), s.Radius(15),
								themeStyle(func() s.Attr { return s.Background(accent) }),
								themeStyle(func() s.Attr { return s.TextColor(onAccent) }),
								themeStyle(func() s.Attr { return s.Hover(s.Background(accentHover)) }),
								themeStyle(func() s.Attr { return s.Pressed(s.Background(accentPressed)) }),
								fade,
							)
							btn.Children(func() {
								ui.Text(startLabel).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(500), s.SingleLine(true))
								icon(startIcon).Style(s.Width(13), s.Height(13))
							}).OnClick(modelAction(submit))
						})
					})
				})

				// Agent pill selector row
				if len(agents) > 0 {
					ui.Row().Key("remote-new-chat-agents").Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Justify(s.Center)).Children(func() {
						for _, ag := range agents {
							name := ag
							active := v.newChatAgent == name
							label := agentLabel(name)
							e := ui.ButtonBase().Key("remote-pick-agent-"+name).Label(label).Style(
								s.Height(30), s.Padding(0, 11, 0, 8), s.Gap(6), s.Radius(15), s.BorderWidth(1),
								themeStyle(func() s.Attr {
									if active {
										bg := primary.step(3)
										if dark {
											bg = accent.Alpha(.16)
										}
										return s.Of(s.Background(bg), s.BorderColor(accent.Alpha(.45)), s.TextColor(accentInk))
									}
									return s.Of(s.Background(fg.Alpha(.03)), s.BorderColor(edge), s.TextColor(muted))
								}),
							)
							if !active {
								e.Style(themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover), s.TextColor(fg)) }))
							}
							e.Style(fade).Children(func() {
								if name == "Shell" {
									icon("terminal").Style(s.Width(14), s.Height(14))
								} else {
									agentIcon(name, 16)
								}
								txt := ui.Text(label).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.SingleLine(true))
								if active {
									txt.Style(s.FontWeight(500))
								}
							}).OnClick(modelAction(func() { v.newChatAgent = name }))
						}
					})
				} else if v.state == remote.ConnectionOnline && slices.Contains(v.capabilities, remote.CapabilityOperations) {
					ui.Text(T("No launchable agents on this device")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}))
				}

				a.deviceOperateNotice(v)
			})
		})
	})
}
