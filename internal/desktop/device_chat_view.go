package desktop

import (
	"fmt"
	"slices"
	"strings"

	"carrel/internal/remote"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (a *App) deviceConversationView(v *deviceView, e remote.DirectoryEntry) {
	modelDynamic(func() *deviceConversation { return v.conversation() }, func(chat *deviceConversation) {
		if chat == nil {
			return
		}
		ui.Row().Key("remote-chat-title").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(modelValue(func() string { return v.selectedEntry().Name })).Style(themeStyle(func() s.Attr {
				return s.FontSize(textHeading)
			}), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Text(modelValue(func() string { return deviceSessionState(v.selectedEntry().State) })).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
		})
		chat.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55, CodeFont: a.monoFont()}
		// Remote paths and embedded images never enter local file/Git/openers.
		// Copying text remains available; navigation requires a host-side feature.
		chat.md.OnLink = func(string) { a.notify(T("This path belongs to the remote device")) }
		chat.md.LoadImage = func(string) (ui.ImageSource, error) { return nil, errRemoteImage }
		chat.md.WrapCode = true
		ui.Column().Key("remote-chat-content:"+v.target.ID+":"+chat.id).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			modelShow(func() bool { return chat.loading }, func() {
				ui.Text(T("Loading conversation…")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
			})
			modelShow(func() bool { return chat.err != "" || chat.unavailable }, func() {
				ui.Text(T("Couldn't read the conversation")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				})).Tooltip(modelValue(func() string { return chat.err }))
			})
			modelShow(func() bool { return chat.snapshot }, func() {
				ui.Text(T("Conversation history")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
			})
			chat.list.Item = func(i int) any { return chat.entries[i] }
			chat.list.Key = func(i int) any { return chat.base + uint64(i) }
			indexedList(
				&chat.list, func() int {
					return len(chat.entries)
				}, func(i int) {
					m := chat.entries[i]
					ui.Column().Key(fmt.Sprint(chat.base+uint64(i))).Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(4)).Children(func() {
						if m.Kind == "user" {
							ui.Text(m.Text).Style(themeStyle(func() s.Attr {
								return s.FontSize(textTitle)
							}), s.Width(s.Fill), s.Padding(10, 12), s.Radius(radiusSurface), themeStyle(func() s.Attr {
								return s.Background(bgSide)
							})).Selectable()
						} else if m.Kind == "tool" {
							ui.Text(m.Tool).Style(themeStyle(func() s.Attr {
								return s.FontSize(textSmall)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
							ui.Text(m.Text).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), s.Width(s.Fill)).Selectable()
						} else {
							markdown.View(m.Text, &chat.md).Key("remote-markdown").Style(s.Width(s.Fill))
						}
					})
				}).Key("remote-messages").
				Style(s.Grow(1), s.MinHeight(0))
		})
		can := func() bool { return a.deviceCanSend(v, chat) }
		questionCard(&chat.question, can, func(answer chatQuestionAnswer) { a.answerDeviceQuestion(v, chat, answer) }, nil)
		modelShow(func() bool { return chat.diagnostic != "" }, func() {
			ui.Text(modelValue(func() string { return chat.diagnostic })).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(yellow)
			}))
		})
		modelSection(func() deviceSubmission {
			if chat.receipt == nil {
				return deviceSubmission{}
			}
			return *chat.receipt
		}, func() {
			if r := chat.receipt; r != nil {
				ui.Row().Key("remote-receipt").Style(s.Gap(8)).Children(func() {
					label := T("Sending…")
					switch r.state {
					case "sent":
						label = T("Sent")
					case "failed":
						label = T("Message was not sent")
					case "unknown":
						label = T("Delivery could not be confirmed")
					}
					ui.Text(label).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}), s.Grow(1)).Tooltip(r.err)
					if r.state == "unknown" {
						button("review-message", T("Reviewed result")).Style(s.Height(heightSmall)).OnClick(modelAction(func() {
							if chat.receipt == r {
								chat.receipt = nil
							}
						}))
					}
				})
			}
		})
		modelShow(func() bool { return v.selectedEntry().State == "running" || chat.draft != "" }, func() {
			ui.Row().Key("remote-composer").Style(s.Gap(8), s.Align(s.End)).Children(func() {
				ui.TextArea(bindField(&chat.draft)).Placeholder(T("Message remote session")).Lines(2, 5).Key("remote-message").Label(T("Message remote session")).Style(s.MinHeight(58), s.Grow(1), themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}))
				primaryButton("remote-send", T("Send")).Disabled(modelValue(func() bool {
					pending := chat.receipt != nil && (chat.receipt.state == "sending" || chat.receipt.state == "unknown")
					return !can() || pending || chat.question.question != nil || strings.TrimSpace(chat.draft) == "" || !slices.Contains(v.capabilities, remote.CapabilityMessages)
				})).OnClick(modelAction(func() { a.sendDeviceMessage(v, chat) }))
			})
		})
	})
}
