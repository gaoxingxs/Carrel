package desktop

import (
	"fmt"
	"slices"
	"strings"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *App) deviceConversationView(c *ui.Context, v *deviceView, e remote.DirectoryEntry) {
	chat := v.conversation()
	if chat == nil {
		return
	}
	ui.Row(c.Key("remote-chat-title")).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, e.Name).FontSize(textHeading).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
		ui.Text(c, deviceSessionState(e.State)).FontSize(textSmall).TextColor(muted)
	})
	chat.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55, CodeFont: a.monoFont()}
	// Remote paths and embedded images never enter local file/Git/openers.
	// Copying text remains available; navigation requires a host-side feature.
	chat.md.OnLink = func(string) { a.notify(T("This path belongs to the remote device")) }
	chat.md.LoadImage = func(string) (ui.ImageSource, error) { return nil, errRemoteImage }
	chat.md.WrapCode = true
	ui.Column(c.Key("remote-chat-content:" + v.target.ID + ":" + chat.id)).Grow(1).MinHeight(0).Children(func() {
		if chat.loading {
			ui.Text(c, T("Loading conversation…")).FontSize(textBody).TextColor(muted)
		}
		if chat.err != "" || chat.unavailable {
			ui.Text(c, T("Couldn't read the conversation")).FontSize(textBody).TextColor(muted).Tooltip(chat.err)
		}
		if chat.snapshot {
			ui.Text(c, T("Conversation history")).FontSize(textSmall).TextColor(muted)
		}
		chat.list.Key = func(i int) any { return chat.base + uint64(i) }
		ui.List(c.Key("remote-messages"), &chat.list, len(chat.entries), func(i int) {
			m := chat.entries[i]
			ui.Column(c.Key(fmt.Sprint(chat.base+uint64(i)))).FillWidth().Padding(8, 12).Gap(4).Children(func() {
				if m.Kind == "user" {
					ui.Text(c, m.Text).FontSize(textTitle).Selectable().FillWidth().Padding(10, 12).Radius(radiusSurface).Background(bgSide)
				} else if m.Kind == "tool" {
					ui.Text(c, m.Tool).FontSize(textSmall).TextColor(muted)
					ui.Text(c, m.Text).FontSize(textBody).Selectable().FillWidth()
				} else {
					markdown.View(c.Key("remote-markdown"), m.Text, &chat.md).FillWidth()
				}
			})
		}).Grow(1).MinHeight(0)
	})
	can := a.deviceCanSend(v, chat)
	questionCard(c, &chat.question, can, func(answer chatQuestionAnswer) { a.answerDeviceQuestion(v, chat, answer) }, nil)
	if chat.diagnostic != "" {
		ui.Text(c, chat.diagnostic).FontSize(textSmall).TextColor(yellow)
	}
	if r := chat.receipt; r != nil {
		ui.Row(c.Key("remote-receipt")).Gap(8).Children(func() {
			label := T("Sending…")
			switch r.state {
			case "sent":
				label = T("Sent")
			case "failed":
				label = T("Message was not sent")
			case "unknown":
				label = T("Delivery could not be confirmed")
			}
			ui.Text(c, label).FontSize(textSmall).TextColor(muted).Grow(1).Tooltip(r.err)
			if r.state == "unknown" {
				button(c, "review-message", T("Reviewed result")).Height(heightSmall).OnClick(func() {
					if chat.receipt == r {
						chat.receipt = nil
					}
				})
			}
		})
	}
	if e.State == "running" || chat.draft != "" {
		pending := chat.receipt != nil && (chat.receipt.state == "sending" || chat.receipt.state == "unknown")
		ui.Row(c.Key("remote-composer")).Gap(8).AlignItems(ui.End).Children(func() {
			ui.TextArea(c.Key("remote-message"), &chat.draft).Label(T("Message remote session")).Placeholder(T("Message remote session")).Lines(2, 5).MinHeight(58).Grow(1).FontSize(textBody)
			primaryButton(c, "remote-send", T("Send")).Disabled(!can || pending || chat.question.question != nil || strings.TrimSpace(chat.draft) == "" || !slices.Contains(v.capabilities, remote.CapabilityMessages)).OnClick(func() { a.sendDeviceMessage(v, chat) })
		})
	}
}
