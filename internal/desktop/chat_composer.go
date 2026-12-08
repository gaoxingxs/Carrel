package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentregistry"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (a *App) pasteChat(id string, v *chatView, d transfer.Data) bool {
	if text, err := d.Read(transfer.Text); err == nil && len(text) > 0 {
		return false
	}
	if files, err := d.Files(); err == nil && len(files) > 0 {
		v.attachFiles(files)
		return true
	}
	data, err := d.Read(transfer.PNG)
	if err != nil || len(data) == 0 {
		return false
	}
	v.pasting++
	go func() {
		path, err := savePaste(pasteDir(), data, time.Now())
		a.post(func() {
			// chatFor carries the count over when it rebuilds the view.
			cur := a.chats[id]
			if cur == nil {
				return
			}
			cur.pasting--
			if err != nil {
				cur.inputErr = Tf("Couldn't paste the image: %s", err.Error())
				return
			}
			cur.attachFiles([]string{path})
		})
	}()
	return true
}

func (v *chatView) attachFiles(paths []string) {
	for _, path := range paths {
		if !slices.Contains(v.attachments, path) {
			v.attachments = append(v.attachments, path)
		}
	}
}

func (a *App) pickChatFiles(id string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Attach files"), Multiple: true})
		if err == nil {
			a.post(func() {
				if v := a.chats[id]; v != nil {
					v.attachFiles(paths)
				}
			})
		}
	}()
}

func (v *chatView) contextLabel() (string, string) {
	s := v.status
	if !s.HasUsage {
		return "—", T("Context usage is not reported by this CLI")
	}
	if s.Capacity <= 0 {
		return tokenNumber(s.Used), Tf("Context: %s tokens · capacity not reported", tokenNumber(s.Used))
	}
	return fmt.Sprintf("%.0f%%", float64(s.Used)*100/float64(s.Capacity)), Tf("Context: %s / %s tokens", tokenNumber(s.Used), tokenNumber(s.Capacity))
}

func (a *App) chatLocation(id string, v *chatView) (name, branch, path string) {
	s := a.chatSource(id)
	if s == nil {
		return
	}
	p := a.state.Project(s.ProjectID)
	if p == nil {
		return
	}
	name, path, branch = p.Name, v.cwd, a.mainBranches[p.ID]
	if w := a.state.Worktree(p.ID, a.state.WorktreeFor(p.ID, v.cwd)); w != nil {
		branch = w.Branch
	}
	return
}

// The composer and the person's messages sit on the pane in a tint of its
// text, not the primary, as Lody's: the composer raised white (dark, a
// step up) on a hairline and a soft shadow; a message a gray pill with no
// edge.
func composerFace() (face, edge style.Color) {
	if dark {
		return gray.step(4), style.RGBA(255, 255, 255, .10)
	}
	return gray.step(1), fg.Alpha(.11)
}

func bubbleFace() (face, edge style.Color) {
	if dark {
		return fg.Alpha(.08), style.Transparent
	}
	return fg.Alpha(.06), style.Transparent
}

func (a *App) chatComposer(id string, v *chatView, focus bool) {
	c := ui.Current()
	modelState := currentModel()
	ui.Row().Key("chat-composer-wrap").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(4, 20, 10, 20), style.NoShrink(true)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(820), style.MinWidth(0), style.Gap(6)).Children(func() {
			a.chatOutbox(id, v)
			modelShow(
				func() bool {
					return v.inputErr != ""
				}, func() {
					ui.Row().Key("chat-input-error").Style(style.Width(style.Fill), style.Gap(6), style.Padding(0, 4, 0, 4)).Children(func() {
						icon("alert").Style(style.Width(13), style.Height(13), themeStyle(func() style.Attr {
							return style.TextColor(red)
						}))
						ui.Text(modelValue(func() string {
							return v.inputErr
						})).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(red)
						}), style.Grow(1), style.MinWidth(0))
					})
				})
			face := func() style.Color { face, _ := composerFace(); return face }
			edge := func() style.Color { _, edge := composerFace(); return edge }
			card := ui.Column().Key("chat-composer").Style(style.Width(style.Fill), style.Padding(8, 8, 6, 8), style.Gap(4), style.Radius(radiusSurface+6), themeStyle(func() style.Attr { return style.Background(face()) }), style.BorderWidth(1), themeStyle(func() style.Attr {
				return style.BorderColor(edge())
			}), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: -2, Color: style.RGBA(15, 23, 42, shadowAlpha()*.45)}))
			card.Style(themeStyle(func() style.Attr {
				return style.FocusWithin(

					style.BorderWidth(1.5), style.BorderColor(accent.Alpha(.65)), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: -2, Color: accent.Alpha(.16)}))
			}))

			completionVersion := ui.NewSignal(uint64(0))
			card.Style(fade).Children(func() {
				modelShow(
					func() bool {
						return len(v.attachments) > 0
					}, func() {
						ui.Row().Key("chat-attachments").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Padding(4, 4, 2, 4)).Children(func() {
							modelItems(func() []string { return slices.Clone(v.attachments) }, func(path string) string { return path }, func(path string) {
								ui.Row().Key(path).Style(style.Height(26), style.MaxWidth(260), style.Padding(0, 2, 0, 8), style.Gap(6), style.Radius(radiusControl+2), themeStyle(func() style.Attr {
									return style.Background(fillHover)
								}), style.BorderWidth(1), themeStyle(func() style.Attr {
									return style.BorderColor(edge())
								})).Children(func() {
									icon("file").Style(style.Width(13), style.Height(13), themeStyle(func() style.Attr {
										return style.TextColor(muted)
									}))
									ui.Text(filepath.Base(path)).Style(themeStyle(func() style.Attr {
										return style.FontSize(textSmall)
									}), themeStyle(func() style.Attr {
										return style.TextColor(fg)
									}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(path)
									iconButton("remove-attachment", "close", Tf("Remove attachment %s", filepath.Base(path))).Style(style.Width(20), style.Height(20)).OnClick(modelAction(func() {
										v.attachments = slices.DeleteFunc(v.attachments, func(p string) bool { return p == path })
									}))
								})
							})
						})
					})
				draft := bindField(&v.draft)
				input := ui.TextArea(draft).Placeholder(Tf("Message %s…", v.agent)).Lines(2, 8)
				input.OnPaste(func(text string) bool {
					if text != "" {
						return false
					}
					defer modelState.publish()
					return a.pasteChat(id, v, c.Clipboard().Data())
				}).Key("chat-input").Label(T("Message")).Style(style.Width(style.Fill), style.MinWidth(0), style.MinHeight(52), style.Padding(6, 8), themeStyle(func() style.Attr {
					return style.FontSize(textLabel)
				}), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent))

				refreshInput := func() {
					a.chatHistoryInput(v, input)
					a.chatCompletion(id, v, input)
					completionVersion.Update(func(n uint64) uint64 { return n + 1 })
				}
				ui.Watch(modelState.version.Get, func(_, _ uint64) { refreshInput() })
				input.OnTextKey(func(k ui.TextKey) bool {
					defer modelState.schedule()
					if k.Key == ui.KeyV && k.Mods == appMod {
						if !a.pasteChat(id, v, c.Clipboard().Data()) {
							start, end := input.TextSelection()
							input.ReplaceText(start, end, c.Clipboard().Text())
						}
						return true
					}
					start, end := input.TextSelection()
					frameText := k.Text()
					if v.chatCompleteKey(k) {
						return true
					}
					if k.Mods == 0 && k.Key == ui.KeyEscape {
						return a.escapeChat(id, v)
					}
					if v.chatHistoryKey(k, frameText, start, end) {
						return true
					}
					if k.Key != ui.KeyEnter || k.Mods != 0 {
						return false
					}
					v.draft = k.Text()
					if a.sendChat(id, v, v.draft) {
						k.SetText("")
					}
					return true
				})
				if focus {
					input.AutoFocus()
				}
				input.OnFocus(func(focused bool) { v.composerFocused = focused; modelState.schedule() })
				input.OnPointer(func(ui.PointerEvent) { modelState.schedule() })
				modelSection(func() any {
					return []any{v.status, a.canChatSend(id, v), v.sending, v.working, len(v.outbox), v.pasting, strings.TrimSpace(v.draft) == "" && len(v.attachments) == 0, v.question != nil}
				}, func() {
					ui.Row().Key("chat-composer-tools").Style(style.Width(style.Fill), style.Height(32), style.Gap(6)).Children(func() {
						iconButton("attach-files", "plus", T("Attach files")).Style(style.Width(30), style.Height(30), style.Radius(15), themeStyle(func() style.Attr {
							return style.TextColor(muted)
						})).Disabled(modelValue(func() bool {
							return v.pasting > 0
						})).OnClick(modelAction(func() { a.pickChatFiles(id) }))
						model := v.status.Model
						if model == "" {
							model = v.agent
						}
						ui.Row().Key("chat-model").Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.Gap(6)).Children(func() {
							busy := !a.canChatSend(id, v) || v.sending || v.working || len(v.outbox) > 0
							ui.ButtonBase().Key("choose-model").Label(T("Choose model")).Style(style.Height(26), style.Padding(0, 8, 0, 8), style.Gap(5), style.Radius(13), themeStyle(func() style.Attr {
								return style.Background(fillHover)
							}), style.BorderWidth(1), themeStyle(func() style.Attr {
								return style.BorderColor(edge())
							}), style.Shrink(1), style.MinWidth(0)).Disabled(busy || !agentregistry.Get(v.agent).Capabilities().Model).
								Tooltip(modelValue(func() string {
									return strings.Trim(model+" · "+v.status.Provider, " ·")
								})).Children(func() {
								agentIcon(v.agent, 14)
								ui.Text(model).Style(themeStyle(func() style.Attr {
									return style.FontSize(textSmall)
								}), themeStyle(func() style.Attr {
									return style.TextColor(muted)
								}), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
								icon("down").Style(style.Width(10), style.Height(10), themeStyle(func() style.Attr {
									return style.TextColor(faint)
								}))
							}).OnClick(modelAction(func() { a.openChatSetting(id, v, false) }))
							modelShow(
								func() bool {
									return chatEffortAvailable(v.agent, v.status.Effort)
								}, func() {
									effort := effortName(v.status.Effort)
									if effort == "" {
										effort = T("Thinking")
									}
									ui.ButtonBase().Key("chat-effort").Label(T("Choose thinking effort")).Style(style.Height(26), style.Padding(0, 8, 0, 7), style.Gap(4), style.Radius(13), themeStyle(func() style.Attr {
										return style.Background(fillHover)
									}), style.BorderWidth(1), themeStyle(func() style.Attr {
										return style.BorderColor(edge())
									}), style.NoShrink(true)).Disabled(busy).
										Children(func() {
											icon("brain").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
												return style.TextColor(muted)
											}))
											ui.Text(effort).Style(themeStyle(func() style.Attr {
												return style.FontSize(textSmall)
											}), themeStyle(func() style.Attr {
												return style.TextColor(muted)
											}), style.SingleLine(true))
											icon("down").Style(style.Width(10), style.Height(10), themeStyle(func() style.Attr {
												return style.TextColor(faint)
											}))
										}).OnClick(modelAction(func() { a.openChatSetting(id, v, true) }))
								})
						})
						usage, tip := v.contextLabel()
						ui.Text(usage).Label(T("Context usage")).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}), style.NoShrink(true)).Tooltip(tip)
						can := a.canChatSend(id, v)
						modelShow(func() bool {
							return !can && v.question == nil
						}, func() {
							iconButton("chat-input-terminal", "terminal", T("Open terminal")).Style(style.Width(30), style.Height(30), style.Radius(15)).OnClick(modelAction(func() { v.terminal = true }))
						})
						empty := strings.TrimSpace(v.draft) == "" && len(v.attachments) == 0
						send := iconButton("chat-send", "send", T("Send message")).Style(style.Width(30), style.Height(30), style.Radius(15), themeStyle(func() style.Attr {
							return style.Background(inkFill)
						}), themeStyle(func() style.Attr {
							return style.TextColor(onInk)
						})).
							Disabled(!can || empty).Tooltip(T("Enter to send · Shift+Enter for a new line")).OnClick(modelAction(func() { a.sendChat(id, v, v.draft) }))
						if !can || empty {
							send.Style(themeStyle(func() style.Attr {
								return style.Background(fillPressed)
							})).Style(themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
						} else {
							send.Style(themeStyle(func() style.Attr {
								return style.Hover(style.
									Background(inkHover))
							}))
						}

						send.Style(fade)
					})
				})
			})
			ui.DynamicOn(completionVersion.Get, func(uint64) { a.chatSuggestions(v, card) })
			modelSection(func() any { n, b, p := a.chatLocation(id, v); return []string{n, b, p, v.branches.current} }, func() {
				name, branch, path := a.chatLocation(id, v)
				ui.Row().Key("chat-location").Style(style.Width(style.Fill), style.Height(20), style.Gap(8), style.Padding(0, 8, 0, 8)).Children(func() {
					icon("folder").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
					ui.Text(name).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(path)
					if path != "" {
						if branch == "" && v.branches.current != "" {
							branch = v.branches.current
						}
						if branch == "" {
							branch = T("Branch")
						}
						ui.ButtonBase().Key("chat-branch").Label(T("Choose branch")).Style(style.Height(20), style.Padding(0, 4, 0, 4), style.Gap(4), style.Radius(radiusSmall), style.MinWidth(0), style.Shrink(1)).Tooltip(path).Children(func() {
							icon("branch").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
							ui.Text(branch).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(muted)
							}), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
							icon("down").Style(style.Width(10), style.Height(10), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
						}).OnClick(modelAction(func() { a.openChatBranches(id, v) }))
					}
				})
			})
		})
	})
	a.chatBranchDialog(id, v)
}

// effortName is a thinking level as the CLIs write it, in words: high,
// xhigh as "Extra high".
func effortName(e string) string {
	switch strings.ToLower(e) {
	case "minimal":
		return T("Minimal")
	case "low":
		return T("Low")
	case "medium":
		return T("Medium")
	case "high":
		return T("High")
	case "xhigh":
		return T("Extra high")
	case "max":
		return T("Max")
	case "off", "none":
		return T("Off")
	}
	return e
}

// chatOutbox shows the messages sent but not yet in the conversation, as
// the person's own, each with where it is: sending, queued behind the
// agent's turn, or what went wrong and what can be done.
func (a *App) chatOutbox(id string, v *chatView) {
	modelSection(func() any {
		out := make([]chatOutgoing, len(v.outbox))
		for i, o := range v.outbox {
			out[i] = *o
		}
		return []any{out, v.working}
	}, func() {
		if len(v.outbox) == 0 {
			return
		}
		face := func() style.Color { face, _ := bubbleFace(); return face }
		edge := func() style.Color { _, edge := bubbleFace(); return edge }
		ui.Column().Key("chat-outbox").Style(style.Width(style.Fill), style.Gap(8), style.Padding(0, 0, 4, 0)).Children(func() {
			for _, o := range v.outbox {
				ui.Column().Key(o.key).Style(style.Width(style.Fill), style.Align(style.End), style.Gap(4)).Style(tabMotion).Children(func() {
					bubble := ui.Column().Key("bubble").Style(style.MaxWidth(style.Percent(82)), style.MinWidth(0), style.Padding(8, 12), style.Gap(4), style.Radius(radiusSurface+4), themeStyle(func() style.Attr { return style.Background(face()) }), style.BorderWidth(1), themeStyle(func() style.Attr {
						return style.BorderColor(edge())
					}))
					if o.state == outFailed {
						bubble.Style(style.BorderWidth(1), themeStyle(func() style.Attr {
							return style.BorderColor(red.Alpha(.45))
						}))
					}
					bubble.Children(func() {
						if o.draft != "" {
							ui.Text(o.draft).Key("text").Style(themeStyle(func() style.Attr {
								return style.FontSize(textLabel)
							}), themeStyle(func() style.Attr {
								return style.TextColor(fg)
							}), style.MaxLines(4), style.Width(style.Fill))
						}
						for _, path := range o.attachments {
							ui.Row().Key(path).Style(style.Gap(6)).Children(func() {
								icon("file").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
									return style.TextColor(muted)
								}))
								ui.Text(filepath.Base(path)).Style(themeStyle(func() style.Attr {
									return style.FontSize(textSmall)
								}), themeStyle(func() style.Attr {
									return style.TextColor(muted)
								}), style.SingleLine(true), style.MinWidth(0)).Tooltip(path)
							})
						}
					})
					ui.Row().Key("state").Style(style.Height(22), style.Gap(6), style.Padding(0, 4, 0, 4)).Children(func() {
						a.chatOutState(id, v, o)
					})
				})
			}
		})
	})
}

func (a *App) chatOutState(id string, v *chatView, o *chatOutgoing) {
	remove := func(label string) {
		iconButton("out-remove", "close", label).Style(style.Width(20), style.Height(20)).OnClick(modelAction(func() {
			v.outbox = slices.DeleteFunc(v.outbox, func(p *chatOutgoing) bool { return p == o })
			a.pumpChat(id, v)
		}))
	}
	note := func(text string, col style.Color) {
		ui.Text(text).Key("note").Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.TextColor(col), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(text)
	}
	link := func(key, text string, fn func()) {
		ui.ButtonBase().Key(key).Label(text).Style(style.Height(20), style.Padding(0, 4), style.Radius(radiusSmall), themeStyle(func() style.Attr {
			return style.Background(fillHover.Alpha(0))
		})).Children(func() {
			ui.Text(text).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.FontWeight(500), themeStyle(func() style.Attr {
				return style.TextColor(accentInk)
			}))
		}).OnClick(modelAction(fn))
	}
	switch o.state {
	case outWaiting:
		note(T("Waiting to send"), faint)
		remove(T("Cancel message"))
	case outSending, outEntered:
		spinner(11)
		note(T("Sending…"), faint)
	case outRecorded:
		if v.working {
			note(T("Queued"), faint)
		} else {
			icon("check").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
			note(T("Sent"), faint)
		}
	case outUnconfirmed:
		note(T("Not confirmed by the CLI"), muted)
		link("out-terminal", T("Open terminal"), func() { v.terminal = true })
		remove(T("Dismiss"))
	case outFailed:
		note(o.err, red)
		link("out-retry", T("Retry"), func() { a.retryChat(id, v, o) })
		link("out-edit", T("Edit"), func() { a.editChat(v, o) })
		remove(T("Discard message"))
	}
}

func chatEffortAvailable(agent, observed string) bool {
	a := agentregistry.Get(agent)
	return a != nil && a.Commands != nil && a.Commands.Effort != "" && (!a.Commands.EffortWhenReported || observed != "")
}
