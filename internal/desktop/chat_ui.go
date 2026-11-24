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

// conversationPane is a session's agent as a conversation, over the same
// CLI the terminal shows.
func (a *App) conversationPane(c *ui.Context, id string, l *liveSession, v *chatView, focus bool) {
	// A terminal started in Chat still needs an initial grid to spawn its
	// PTY. Keep its last real size when switching away from Terminal.
	if l.Term != nil {
		if cols, rows := l.Term.Size(); cols < 2 || rows < 2 {
			l.Term.Resize(100, 30)
		}
	}
	// A bell or a finished turn asks for nothing here: only a prompt the CLI
	// shows, which the composer cannot answer, sends the person to it.
	if v.question == nil && l.Status.State == "blocked" {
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
		if v.md.Theme == nil || v.md.Theme.FontSize != textTitle {
			v.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55}
		}
		v.md.Theme.CodeFont = a.monoFont()
		// The top leaves room for the floating switch, the right for the rail.
		v.working = l.Running && !l.History && l.Status.State == "working" && len(v.rows) > 0
		v.workingSince = l.Status.Since
		v.settleOutbox()
		a.pumpChat(id, v)
		n := len(v.rows)
		if v.working {
			n++
		}
		list := ui.List(c.Key("chat-messages"), &v.list, n, func(i int) { a.chatRow(c, v, i) }).Grow(1).FillWidth().MinHeight(0).Padding(52, 36, 24, 20)
		// Messages scrolled up fade out under the switch rather than pass
		// behind it.
		if h := v.list.Bounds(c).H; h > 120 {
			black := ui.RGB(0, 0, 0)
			list.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: ui.Transparent, At: 12 / h}, {Color: black, At: 52 / h}, {Color: black, At: 1}}})
		}
		a.chatRail(c, v)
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
}

func (a *App) chatRow(c *ui.Context, v *chatView, i int) {
	if i >= len(v.rows) {
		a.chatWorking(c, v)
		return
	}
	span := v.rows[i]
	r := v.refs[span.first]
	// A turn reads as one: the person's message opens it, and the agent's
	// prose and runs sit close under it.
	below := float32(14)
	if i+1 < len(v.rows) && v.refs[v.rows[i+1].first].Kind == "user" {
		below = 32
	}
	ui.Row(c.Key(r.ID)).FillWidth().Justify(ui.Center).Padding(0, 0, below, 0).Children(func() {
		box := ui.Column(c.Key("message")).FillWidth().MaxWidth(820).MinWidth(0).Gap(6)
		box.Children(func() {
			if chatCall(r) {
				a.chatRun(c, v, i, span)
				return
			}
			if r.Kind == "large" {
				ui.Text(c, T("This record is too large to display. Use the terminal.")).FontSize(textBody).TextColor(muted)
				return
			}
			text, ready := v.body(r)
			if r.Kind == "attachment" {
				if pics := v.pics(r); len(pics) > 0 {
					ui.Row(c.Key("attachment")).FillWidth().Justify(ui.End).Children(func() { a.chatPicturesRow(c, v, pics) })
				} else if ready {
					ui.Text(c, T("Attachment · view in terminal")).FontSize(textBody).TextColor(muted)
				}
				return
			}
			hot := box.Hovered()
			if r.Kind == "user" {
				a.chatUser(c, v, r, text, ready, hot)
				return
			}
			a.chatText(c, v, text, ready, true)
			a.chatPicturesRow(c, v, v.pics(r))
			a.chatMessageActions(c, r, text, ready, hot, false)
		})
	})
}

// chatUserFold is how much of a long message of the person's shows until
// it is opened.
const chatUserFold, chatUserFoldLines = 900, 12

// chatUser is the person's message: a bubble to the right, a long one
// folded.
func (a *App) chatUser(c *ui.Context, v *chatView, r agents.ChatRef, text string, ready, hot bool) {
	ui.Row(c.Key("user-row")).FillWidth().Justify(ui.End).AlignItems(ui.End).Gap(6).Children(func() {
		a.chatMessageActions(c, r, text, ready, hot, true)
		face, edge := bubbleFace()
		bubble := ui.Column(c.Key("user")).MaxWidthPercent(82).MinWidth(0).Padding(10, 16).Gap(8).Radius(radiusDialog+4).
			Background(face).Border(1, edge)
		if v.highlight == r.ID {
			bubble.Border(1, accent)
		}
		bubble.Transition(fade).Children(func() {
			shown, folded := text, false
			if ready && !v.open[r.ID] {
				shown, folded = foldText(text, chatUserFold, chatUserFoldLines)
			}
			if !folded && !(ready && v.open[r.ID]) {
				a.chatText(c, v, shown, ready, false)
				a.chatPicturesRow(c, v, v.pics(r))
				return
			}
			// A long message opens to its end and folds back, its height
			// moving with it, under a control whose chevron turns.
			growBox(c, "fold-body", func() { a.chatText(c, v, shown, ready, false) })
			a.chatPicturesRow(c, v, v.pics(r))
			label := T("Show more")
			if !folded {
				label = T("Show less")
			}
			b := ui.ButtonBase(c.Key("fold")).Label(label).Height(24).Padding(0, 8, 0, 6).Gap(4).Radius(12).Margin(-2, 0, -4, -6)
			if b.Hovered() {
				b.Background(fillHover)
			}
			b.Transition(fade).Children(func() {
				chev := icon(c, "down").Size(13, 13).TextColor(accentInk)
				chev.Rotate(chev.AnimateTo("turn", 180*(1-openness(folded)), ui.Snappy))
				ui.Text(c, label).FontSize(textSmall).FontWeight(500).TextColor(accentInk).SingleLine()
			}).OnClick(func() { v.list.HoldPlace(); v.open[r.ID] = folded })
		})
	})
}

// foldText is text's first lines, at most n bytes of them, and whether it
// is cut.
func foldText(text string, n, lines int) (string, bool) {
	cut := len(text)
	for i, k := 0, 0; i < len(text); i++ {
		if text[i] == '\n' {
			if k++; k == lines {
				cut = i
				break
			}
		}
	}
	if cut > n {
		cut = n
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
	}
	if cut >= len(text) {
		return text, false
	}
	return strings.TrimRight(text[:cut], " \n") + "…", true
}

// chatMessageActions are a message's time and copy, shown under the
// pointer and taking no room: beside the person's bubble (beside), over the
// top corner of the agent's prose.
func (a *App) chatMessageActions(c *ui.Context, r agents.ChatRef, text string, ready, hot, beside bool) {
	row := ui.Row(c.Key("message-actions")).Height(24).Gap(4).Shrink(0)
	if !beside {
		row.Absolute().Right(0).Top(-4).Padding(0, 2, 0, 8).Radius(radiusControl).Background(bgCenter)
	}
	row.Opacity(row.Animate("shown", map[bool]float32{true: 1, false: 0}[hot], 120*time.Millisecond)).Children(func() {
		if r.At > 0 {
			ui.Text(c, time.UnixMilli(r.At).Format("15:04")).FontSize(textMicro).TextColor(faint)
		}
		iconButton(c, "copy-message", "copy", T("Copy message")).Size(22, 22).Disabled(!ready).OnClick(func() { c.WriteClipboard(text) })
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
				ui.Text(c, v.userRef(n).Preview).FontSize(textBody).TextColor(fg).SingleLine().Grow(1).MinWidth(0)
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
			v.detail.Font = ui.Font{Family: a.monoFont(), Size: textLabel}
			v.detail.Theme = a.codeTheme()
			editor.View(c, v.detail).Grow(1).FillWidth().MinHeight(0)
		}
	})
	if !v.detailOpen {
		v.detail = nil
	}
}
