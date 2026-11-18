package desktop

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *App) conversationPane(c *ui.Context, id string, l *liveSession, focus bool) bool {
	v := a.chatFor(id)
	if v == nil {
		return false
	}
	// A terminal started in Chat still needs an initial grid to spawn its
	// PTY. Keep its last real size when switching away from Terminal.
	if l.Term != nil {
		if cols, rows := l.Term.Size(); cols < 2 || rows < 2 {
			l.Term.Resize(100, 30)
		}
	}
	ui.Row(c.Key("chat-toolbar")).Height(40).Shrink(0).Padding(0, 12).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(edge).Children(func() {
		for _, mode := range []struct {
			label    string
			terminal bool
		}{{"Chat", false}, {"Terminal", true}} {
			b := button(c, "mode-"+mode.label, T(mode.label)).Height(heightSmall).PaddingX(12).FontSize(textBody)
			if mode.terminal == v.terminal {
				b.Background(fillSelected).TextColor(fg)
			} else {
				b.Background(ui.Transparent).TextColor(muted)
			}
			b.OnClick(func() { v.terminal = mode.terminal })
		}
		statusDot(c, l.Status, 7)
		ui.Box(c).Grow(1)
		if !v.terminal && len(v.users) > 0 {
			at := v.currentUser()
			iconButton(c, "chat-prev", "up", T("Previous message")).Size(26, 26).Disabled(at <= 0).OnClick(func() { v.jumpUser(at - 1) })
			button(c, "chat-anchors", fmt.Sprintf("%d / %d", at+1, len(v.users))).Label(T("User messages")).Height(heightSmall).FontSize(textSmall).Tooltip(T("User messages") + " · " + shortcut("F")).OnClick(v.showAnchors)
			iconButton(c, "chat-next", "down", T("Next message")).Size(26, 26).Disabled(at >= len(v.users)-1).OnClick(func() { v.jumpUser(at + 1) })
		}
	})
	if v.terminal {
		return false
	}
	if v.question == nil && (l.Status.State == "blocked" || l.Status.State == stateAttention) {
		paneNotice(c, "terminal", l.Status.describe(), yellow, func() {
			button(c, "chat-answer-terminal", T("Open terminal")).Height(heightSmall).OnClick(func() { v.terminal = true })
		})
	}
	if v.err != "" {
		paneNotice(c, "file", T("Couldn't read the conversation"), red, func() { iconButton(c, "chat-read-error", "more", v.err).Size(24, 24) })
	}
	ui.Box(c.Key("chat-body")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		if len(v.refs) == 0 {
			ui.Column(c).Fill().Center().Gap(10).Children(func() {
				agentIcon(c, v.agent, 34)
				label := T("Start a conversation")
				if v.loading {
					label = T("Loading conversation…")
				} else if !l.Running {
					label = T("No conversation recorded")
				}
				ui.Text(c, label).FontSize(textTitle).TextColor(muted)
				if l.Running && !a.canChatSend(id, v) {
					button(c, "chat-empty-terminal", T("Open terminal")).OnClick(func() { v.terminal = true })
				}
			})
		}
		if v.md.Theme == nil {
			v.md.Theme = &markdown.Theme{FontSize: 14, LineHeight: 1.55}
		}
		v.md.Theme.CodeFont = a.monoFont()
		ui.List(c.Key("chat-messages"), &v.list, len(v.refs), func(i int) { a.chatRow(c, v, i) }).Grow(1).FillWidth().MinHeight(0).Padding(16, 20, 24, 20)
		if len(v.refs) > 0 && !v.list.AtEnd() {
			ui.Row(c.Key("chat-latest")).Absolute().Right(22).Bottom(12).Children(func() {
				button(c, "chat-jump-latest", T("Jump to latest")).Height(heightControl).PaddingX(12).Radius(heightControl/2).Background(bgSide).Border(1, border).OnClick(func() { v.highlight = ""; v.list.ScrollToEnd() })
			})
		}
	})
	if l.Running && !l.History {
		a.chatQuestion(c, id, v)
		a.chatComposer(c, id, v, focus)
	}
	a.chatAnchors(c, v)
	a.chatDetail(c, v)
	return true
}

func (a *App) chatRow(c *ui.Context, v *chatView, i int) {
	r := v.refs[i]
	ui.Row(c.Key(r.ID)).FillWidth().Justify(ui.Center).Padding(0, 0, 20, 0).Children(func() {
		box := ui.Column(c.Key("message")).FillWidth().MaxWidth(820).MinWidth(0).Gap(8)
		box.Children(func() {
			if r.Kind == "tool" || r.Kind == "result" {
				a.chatTool(c, v, r)
				return
			}
			if r.Kind == "large" {
				ui.Text(c, T("This record is too large to display. Use the terminal.")).FontSize(textBody).TextColor(muted)
				return
			}
			if r.Kind == "attachment" {
				ui.Text(c, T("Attachment · view in terminal")).FontSize(textBody).TextColor(muted)
				return
			}
			text, ready := v.body(r)
			if r.Kind == "user" {
				bubble := ui.Column(c.Key("user")).FillWidth().Padding(14, 18).Gap(8).Radius(radiusSurface).Background(primary.step(3)).Border(1, primary.step(5))
				if v.highlight == r.ID {
					bubble.Border(1, primary.step(8)).Background(primary.step(4))
				}
				bubble.Children(func() {
					a.chatText(c, v, text, ready, false)
					a.chatMessageActions(c, r, text, ready)
				})
			} else {
				ui.Row(c).Height(22).Gap(8).Children(func() {
					agentIcon(c, v.agent, 17)
					ui.Text(c, v.agent).FontSize(textSmall).TextColor(muted)
					ui.Box(c).Grow(1)
					a.chatMessageActions(c, r, text, ready)
				})
				a.chatText(c, v, text, ready, true)
			}
		})
	})
}

func (a *App) chatMessageActions(c *ui.Context, r agents.ChatRef, text string, ready bool) {
	ui.Row(c.Key("message-actions")).Height(20).Gap(8).Children(func() {
		if r.At > 0 {
			ui.Text(c, time.UnixMilli(r.At).Format("15:04")).FontSize(textMicro).TextColor(faint)
		}
		ui.Box(c).Grow(1)
		iconButton(c, "copy-message", "copy", T("Copy message")).Size(20, 20).Disabled(!ready).OnClick(func() { c.WriteClipboard(text) })
	})
}

func chatExcerpt(text string) (string, bool) {
	const limit = 12000
	if len(text) <= limit {
		return text, false
	}
	n := limit
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n], true
}

func (a *App) chatText(c *ui.Context, v *chatView, text string, ready, md bool) {
	if text == "" && !ready {
		ui.Text(c, T("Loading…")).FontSize(textBody).TextColor(faint)
		return
	}
	shown, long := chatExcerpt(text)
	if md {
		markdown.View(c.Key("text"), shown, &v.md).FillWidth()
	} else {
		ui.Text(c.Key("text"), shown).FontSize(textTitle).TextColor(fg).Selectable().FillWidth()
	}
	if long {
		button(c, "full-message", T("Read full message")).Height(heightSmall).FontSize(textSmall).OnClick(func() { a.openChatDetail(v, text) })
	}
}

func (a *App) chatTool(c *ui.Context, v *chatView, r agents.ChatRef) {
	name := r.Tool
	if name == "" {
		name = T("Tool output")
	}
	result, hasResult := v.results[r.CallID]
	ui.Column(c.Key("tool")).FillWidth().Radius(radiusSurface).Border(1, edge).Background(bgSide.Alpha(.6)).Children(func() {
		ui.ButtonBase(c.Key("tool-toggle")).Label(Tf("Tool %s", name)).FillWidth().Height(36).Padding(0, 12).Gap(8).Children(func() {
			ic := "chevron"
			if v.open[r.ID] {
				ic = "down"
			}
			icon(c, ic).Size(12, 12).TextColor(faint)
			ui.Text(c, name).Font(a.monoFont()).FontSize(textSmall).TextColor(muted).Shrink(0)
			ui.Text(c, r.Preview).FontSize(textSmall).TextColor(faint).SingleLine().Grow(1).MinWidth(0)
			if hasResult {
				col := green
				if result.Error {
					col = red
				}
				icon(c, "check").Size(12, 12).TextColor(col)
			}
		}).OnClick(func() { v.list.HoldPlace(); v.open[r.ID] = !v.open[r.ID] })
		if v.open[r.ID] {
			ui.Column(c.Key("tool-detail")).Padding(0, 14, 12, 14).Gap(10).Children(func() {
				ui.Column(c.Key("input")).FillWidth().Gap(8).Children(func() {
					text, ready := v.body(r)
					if !ready || !a.chatToolDiff(c, v, r.ID, text) {
						a.chatText(c, v, text, ready, false)
					}
				})
				if hasResult {
					ui.Box(c).Height(1).FillWidth().Background(border)
					ui.Column(c.Key("output")).FillWidth().Gap(8).Children(func() {
						text, ready := v.body(result)
						a.chatText(c, v, text, ready, false)
					})
				}
			})
		}
	})
}

func (a *App) chatComposer(c *ui.Context, id string, v *chatView, focus bool) {
	ui.Row(c.Key("chat-composer-wrap")).FillWidth().Justify(ui.Center).Padding(8, 20, 14, 20).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(820).Gap(6).Children(func() {
			if v.inputErr != "" {
				ui.Text(c, v.inputErr).FontSize(textSmall).TextColor(yellow)
			}
			ui.Row(c.Key("chat-composer")).FillWidth().AlignItems(ui.End).Padding(7).Gap(8).Radius(radiusSurface).Background(bgSide).Border(1, border).Children(func() {
				input := ui.TextArea(c.Key("chat-input"), &v.draft).Label(T("Message")).Placeholder(Tf("Message %s…", v.agent)).Grow(1).MinWidth(0).
					Lines(1, 5).MinHeight(34).FontSize(textLabel).Background(ui.Transparent).Border(0, ui.Transparent).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key != ui.KeyEnter || k.Mods != 0 {
							return false
						}
						v.draft = k.Text()
						a.sendChat(id, v, v.draft)
						return true
					})
				if focus {
					input.AutoFocus()
				}
				can := a.canChatSend(id, v)
				iconButton(c, "chat-send", "arrow", T("Send message")).Size(32, 32).Radius(radiusControl).Background(accent).TextColor(onAccent).
					Disabled(!can || strings.TrimSpace(v.draft) == "").Tooltip(T("Enter to send · Shift+Enter for a new line")).OnClick(func() { a.sendChat(id, v, v.draft) })
				if !can && !v.sending && v.question == nil {
					iconButton(c, "chat-input-terminal", "terminal", T("Open terminal")).Size(30, 30).OnClick(func() { v.terminal = true })
				}
			})
		})
	})
}

func (a *App) chatAnchors(c *ui.Context, v *chatView) {
	if !v.outline {
		return
	}
	ui.DialogBase(c.Key(struct {
		kind string
		view *chatView
	}{"chat-outline", v}), &v.outline, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(560).MaxWidthPercent(90).MaxHeightPercent(80).Clip()
		ui.Row(c).Height(48).Padding(0, 16).Gap(10).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
			icon(c, "search").Size(16, 16).TextColor(faint)
			ui.TextInputBase(c.Key("chat-anchor-search"), &v.query).Label(T("Search messages")).Placeholder(T("Search your messages…")).AutoFocus().Grow(1).OnChange(v.filterAnchors)
			iconButton(c, "chat-outline-close", "close", T("Close messages")).Size(24, 24).OnClick(func() { v.outline = false })
		})
		v.filterAnchors()
		ui.List(c.Key("chat-anchor-list"), &v.anchors, len(v.filtered), func(i int) {
			n := v.filtered[i]
			b := ui.ButtonBase(c.Key(n)).Label(chatAnchorLabel(v, n)).Height(50).FillWidth().Padding(0, 12).Gap(12).Radius(radiusControl)
			if n == v.currentUser() {
				b.Background(fillSelected)
			} else if b.Hovered() {
				b.Background(fillHover)
			}
			b.Children(func() {
				ui.Text(c, fmt.Sprint(n+1)).FontSize(textSmall).TextColor(faint).Width(28)
				ui.Text(c, v.refs[v.users[n]].Preview).FontSize(textBody).TextColor(fg).SingleLine().Grow(1).MinWidth(0)
			}).
				OnClick(func() { v.jumpUser(n); v.outline = false })
		}).Height(float32(max(1, min(8, len(v.filtered))))*50 + 12).Padding(6).Children(func() {
			if len(v.filtered) == 0 {
				ui.Text(c, T("No matches")).Padding(14).TextColor(muted)
			}
		})
	})
}

func (a *App) openChatDetail(v *chatView, text string) {
	go func() {
		state := &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, SoftWrap: true, Label: T("Full message")}
		a.post(func() { v.detail = state; v.detailOpen = true })
	}()
}

func (a *App) chatDetail(c *ui.Context, v *chatView) {
	if !v.detailOpen {
		v.detail = nil
		return
	}
	ui.DialogBase(c.Key(struct {
		kind string
		view *chatView
	}{"chat-full-message", v}), &v.detailOpen, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(900).MaxWidthPercent(92).Height(650).MaxHeightPercent(88).Clip()
		ui.Row(c).Height(38).Padding(0, 12).Children(func() {
			ui.Text(c, T("Full message")).FontSize(textBody).Grow(1)
			iconButton(c, "close-full-message", "close", T("Close")).OnClick(func() { v.detailOpen = false })
		})
		if v.detail != nil {
			v.detail.Font = ui.Font{Family: a.monoFont(), Size: 13}
			v.detail.Theme = a.codeTheme()
			editor.View(c, v.detail).Grow(1).FillWidth().MinHeight(0)
		}
	})
	if !v.detailOpen {
		v.detail = nil
	}
}
