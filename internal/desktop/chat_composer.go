package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentregistry"

	"github.com/egoist/mygo"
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
func composerFace() (face, edge ui.Color) {
	if dark {
		return gray.step(4), ui.RGBA(255, 255, 255, .10)
	}
	return gray.step(1), fg.Alpha(.11)
}

func bubbleFace() (face, edge ui.Color) {
	if dark {
		return fg.Alpha(.08), ui.Transparent
	}
	return fg.Alpha(.06), ui.Transparent
}

func (a *App) chatComposer(c *ui.Context, id string, v *chatView, focus bool) {
	svc := c.Services()
	ui.Row(c.Key("chat-composer-wrap")).FillWidth().Justify(ui.Center).Padding(4, 20, 10, 20).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(820).MinWidth(0).Gap(6).Children(func() {
			a.chatOutbox(c, id, v)
			if v.inputErr != "" {
				ui.Row(c.Key("chat-input-error")).FillWidth().Gap(6).PaddingX(4).Children(func() {
					icon(c, "alert").Size(13, 13).TextColor(red)
					ui.Text(c, v.inputErr).FontSize(textSmall).TextColor(red).Grow(1).MinWidth(0)
				})
			}
			face, edge := composerFace()
			card := ui.Column(c.Key("chat-composer")).FillWidth().Padding(8, 8, 6, 8).Gap(4).Radius(radiusSurface+6).Background(face).Border(1, edge).
				Shadow(0, 4, 16, -2, ui.RGBA(15, 23, 42, shadowAlpha()*.45))
			if card.FocusWithin() {
				card.Border(1.5, accent.Alpha(.65)).Shadow(0, 4, 18, -2, accent.Alpha(.16))
			}
			card.Transition(fade).Children(func() {
				if len(v.attachments) > 0 {
					ui.Row(c.Key("chat-attachments")).FillWidth().Wrap().Gap(6).Padding(4, 4, 2, 4).Children(func() {
						for _, path := range v.attachments {
							ui.Row(c.Key(path)).Height(26).MaxWidth(260).Padding(0, 2, 0, 8).Gap(6).Radius(radiusControl+2).Background(fillHover).Border(1, edge).Children(func() {
								icon(c, "file").Size(13, 13).TextColor(muted)
								ui.Text(c, filepath.Base(path)).FontSize(textSmall).TextColor(fg).SingleLine().Shrink(1).MinWidth(0).Tooltip(path)
								iconButton(c, "remove-attachment", "close", Tf("Remove attachment %s", filepath.Base(path))).Size(20, 20).OnClick(func() {
									v.attachments = slices.DeleteFunc(v.attachments, func(p string) bool { return p == path })
								})
							})
						}
					})
				}
				input := ui.TextArea(c.Key("chat-input"), &v.draft).Label(T("Message")).Placeholder(Tf("Message %s…", v.agent)).FillWidth().MinWidth(0).
					Lines(2, 8).MinHeight(52).Padding(6, 8).FontSize(textLabel).Background(ui.Transparent).Border(0, ui.Transparent).
					OnPaste(func(text string) bool {
						if text != "" {
							return false
						}
						return a.pasteChat(id, v, svc.ReadClipboardData())
					})
				a.chatHistoryInput(v, input)
				start, end := input.TextSelection()
				frameText := v.draft
				input.OnTextKey(func(k ui.TextKey) bool {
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
				v.composerFocused = input.Focused()
				a.chatCompletion(id, v, input)
				ui.Row(c.Key("chat-composer-tools")).FillWidth().Height(32).Gap(6).Children(func() {
					iconButton(c, "attach-files", "plus", T("Attach files")).Size(30, 30).Radius(15).TextColor(muted).Disabled(v.pasting > 0).OnClick(func() { a.pickChatFiles(id) })
					model := v.status.Model
					if model == "" {
						model = v.agent
					}
					ui.Row(c.Key("chat-model")).Grow(1).MinWidth(0).Height(26).Gap(6).Children(func() {
						busy := !a.canChatSend(id, v) || v.sending || v.working || len(v.outbox) > 0
						ui.ButtonBase(c.Key("choose-model")).Label(T("Choose model")).Height(26).PaddingX(8).Gap(5).Radius(13).Background(fillHover).Border(1, edge).Shrink(1).MinWidth(0).Disabled(busy || !agentregistry.Get(v.agent).Capabilities().Model).
							Tooltip(strings.Trim(model+" · "+v.status.Provider, " ·")).Children(func() {
							agentIcon(c, v.agent, 14)
							ui.Text(c, model).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Shrink(1)
							icon(c, "down").Size(10, 10).TextColor(faint)
						}).OnClick(func() { a.openChatSetting(id, v, false) })
						if chatEffortAvailable(v.agent, v.status.Effort) {
							effort := effortName(v.status.Effort)
							if effort == "" {
								effort = T("Thinking")
							}
							ui.ButtonBase(c.Key("chat-effort")).Label(T("Choose thinking effort")).Height(26).Padding(0, 8, 0, 7).Gap(4).Radius(13).Background(fillHover).Border(1, edge).Shrink(0).Disabled(busy).
								Children(func() {
									icon(c, "brain").Size(12, 12).TextColor(muted)
									ui.Text(c, effort).FontSize(textSmall).TextColor(muted).SingleLine()
									icon(c, "down").Size(10, 10).TextColor(faint)
								}).OnClick(func() { a.openChatSetting(id, v, true) })
						}
					})
					usage, tip := v.contextLabel()
					ui.Text(c, usage).Label(T("Context usage")).FontSize(textSmall).TextColor(faint).Tooltip(tip).Shrink(0)
					can := a.canChatSend(id, v)
					if !can && v.question == nil {
						iconButton(c, "chat-input-terminal", "terminal", T("Open terminal")).Size(30, 30).Radius(15).OnClick(func() { v.terminal = true })
					}
					empty := strings.TrimSpace(v.draft) == "" && len(v.attachments) == 0
					send := iconButton(c, "chat-send", "send", T("Send message")).Size(30, 30).Radius(15).Background(inkFill).TextColor(onInk).
						Disabled(!can || empty).Tooltip(T("Enter to send · Shift+Enter for a new line")).OnClick(func() { a.sendChat(id, v, v.draft) })
					if !can || empty {
						send.Background(fillPressed).TextColor(faint)
					} else if send.Hovered() {
						send.Background(inkHover)
					}
					send.Transition(fade)
				})
			})
			a.chatSuggestions(c, v, card)
			name, branch, path := a.chatLocation(id, v)
			ui.Row(c.Key("chat-location")).FillWidth().Height(20).Gap(8).PaddingX(8).Children(func() {
				icon(c, "folder").Size(12, 12).TextColor(faint)
				ui.Text(c, name).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Shrink(1).Tooltip(path)
				if path != "" {
					if branch == "" && v.branches.current != "" {
						branch = v.branches.current
					}
					if branch == "" {
						branch = T("Branch")
					}
					ui.ButtonBase(c.Key("chat-branch")).Label(T("Choose branch")).Height(20).PaddingX(4).Gap(4).Radius(radiusSmall).MinWidth(0).Shrink(1).Tooltip(path).Children(func() {
						icon(c, "branch").Size(12, 12).TextColor(faint)
						ui.Text(c, branch).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Shrink(1)
						icon(c, "down").Size(10, 10).TextColor(faint)
					}).OnClick(func() { a.openChatBranches(id, v) })
				}
			})
		})
	})
	a.chatBranchDialog(c, id, v)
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
func (a *App) chatOutbox(c *ui.Context, id string, v *chatView) {
	if len(v.outbox) == 0 {
		return
	}
	face, edge := bubbleFace()
	ui.Column(c.Key("chat-outbox")).FillWidth().Gap(8).Padding(0, 0, 4, 0).Children(func() {
		for _, o := range v.outbox {
			ui.Column(c.Key(o.key)).FillWidth().AlignItems(ui.End).Gap(4).Transition(tabMotion).Children(func() {
				bubble := ui.Column(c.Key("bubble")).MaxWidthPercent(82).MinWidth(0).Padding(8, 12).Gap(4).Radius(radiusSurface+4).Background(face).Border(1, edge)
				if o.state == outFailed {
					bubble.Border(1, red.Alpha(.45))
				}
				bubble.Children(func() {
					if o.draft != "" {
						ui.Text(c.Key("text"), o.draft).FontSize(textLabel).TextColor(fg).MaxLines(4).FillWidth()
					}
					for _, path := range o.attachments {
						ui.Row(c.Key(path)).Gap(6).Children(func() {
							icon(c, "file").Size(12, 12).TextColor(muted)
							ui.Text(c, filepath.Base(path)).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Tooltip(path)
						})
					}
				})
				ui.Row(c.Key("state")).Height(22).Gap(6).PaddingX(4).Children(func() {
					a.chatOutState(c, id, v, o)
				})
			})
		}
	})
}

func (a *App) chatOutState(c *ui.Context, id string, v *chatView, o *chatOutgoing) {
	remove := func(label string) {
		iconButton(c, "out-remove", "close", label).Size(20, 20).OnClick(func() {
			v.outbox = slices.DeleteFunc(v.outbox, func(p *chatOutgoing) bool { return p == o })
			a.pumpChat(id, v)
		})
	}
	note := func(text string, col ui.Color) {
		ui.Text(c.Key("note"), text).FontSize(textSmall).TextColor(col).SingleLine().MinWidth(0).Shrink(1).Tooltip(text)
	}
	link := func(key, text string, fn func()) {
		ui.ButtonBase(c.Key(key)).Label(text).Height(20).Padding(0, 4).Radius(radiusSmall).Background(fillHover.Alpha(0)).Children(func() {
			ui.Text(c, text).FontSize(textSmall).FontWeight(500).TextColor(accentInk)
		}).OnClick(fn)
	}
	switch o.state {
	case outWaiting:
		note(T("Waiting to send"), faint)
		remove(T("Cancel message"))
	case outSending, outEntered:
		spinner(c, 11)
		note(T("Sending…"), faint)
	case outRecorded:
		if v.working {
			note(T("Queued"), faint)
		} else {
			icon(c, "check").Size(12, 12).TextColor(faint)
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
