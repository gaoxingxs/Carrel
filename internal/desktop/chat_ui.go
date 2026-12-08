package desktop

import (
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agents"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// conversationPane is a session's agent as a conversation, over the same
// CLI the terminal shows.
func (a *App) conversationPane(id string, l *liveSession, v *chatView, focus bool) {
	// A terminal started in Chat still needs an initial grid to spawn its
	// PTY. Keep its last real size when switching away from Terminal.
	if l.Term != nil {
		if cols, rows := l.Term.Size(); cols < 2 || rows < 2 {
			l.Term.Resize(100, 30)
		}
	}
	modelShow(
		// A bell or a finished turn asks for nothing here: only a prompt the CLI
		// shows, which the composer cannot answer, sends the person to it.
		func() bool {
			return v.question == nil && l.Status.State == "blocked"
		}, func() {
			modelDynamic(l.Status.describe, func(text string) {
				paneNotice("terminal", text, &yellow, func() {
					button("chat-answer-terminal", T("Open terminal")).Style(s.Height(heightSmall)).OnClick(modelAction(func() { v.terminal = true }))
				})
			})
		})
	modelShow(func() bool {
		return v.err != ""
	}, func() {
		paneNotice("file", T("Couldn't read the conversation"), &red, func() {
			iconButton("chat-read-error", "more", modelValue(func() string {
				return v.err
			})).Style(s.Width(24), s.Height(24))
		})
	})
	a.nativeChatEntry(v)
	v.working = l.Running && !l.History && l.Status.State == "working" && len(v.rows) > 0 && v.refs[len(v.refs)-1].Kind != "error" && a.chatLiveError(id, v) == ""
	v.workingSince = l.Status.Since
	v.settleOutbox()
	a.pumpChat(id, v)
	modelSection(func() uint64 { return v.generation }, func() {
		ui.Box().Key("chat-body").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			modelShow(func() bool { return len(v.refs) == 0 || v.loading && !v.listShown }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					agentIcon(v.agent, 34)
					label := modelValue(func() string {
						label := T("Start a conversation")
						if v.loading {
							label = T("Loading conversation…")
						} else if !l.Running {
							label = T("No conversation recorded")
						}
						return label
					})
					ui.Text(label).Style(themeStyle(func() s.Attr {
						return s.FontSize(textTitle)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}))
					modelShow(func() bool {
						return l.Running && !a.canChatSend(id, v)
					}, func() {
						button("chat-empty-terminal", T("Open terminal")).OnClick(modelAction(func() { v.terminal = true }))
					})
				})
			}, func() {
				if v.md.Theme == nil || v.md.Theme.FontSize != textTitle {
					v.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55}
				}
				v.md.Theme.CodeFont = a.monoFont()
				// The top leaves room for the floating switch, the right for the rail.

				top := modelValue(func() float32 {
					if v.outline {
						return 90
					}
					return 52
				})
				v.listShown = true
				list := indexedList(&v.list, func() int {
					n := len(v.rows)
					if v.working {
						n++
					}
					return n
				}, func(i int) { a.chatRow(v, i) }).Key("chat-messages").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.PaddingTop(top), s.PaddingRight(36), s.PaddingBottom(24), s.PaddingLeft(20))
				// Messages scrolled up fade out under the switch rather than pass
				// behind it.
				size := list.Size()
				ui.Watch(size.Get, func(sz, _ ui.Size) {
					if h := sz.Height; h > 120 {
						black := s.RGB(0, 0, 0)
						list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: s.Transparent, At: 12 / h}, {Color: black, At: top.Peek() / h}, {Color: black, At: 1}}}})
					} else {
						list.Mask()
					}
				})

				a.chatRail(v)
				a.chatSearchBar(v)
				modelShow(func() bool {
					return len(v.refs) > 0 && !v.list.AtEnd()
				}, func() {
					ui.Row().Key("chat-latest").Style(s.Position(s.Absolute), s.Right(22), s.Bottom(14)).Children(func() {
						rim, shadowCol := border, s.RGBA(24, 26, 38, .09)
						if dark {
							rim, shadowCol = fg.Alpha(.12), s.RGBA(0, 0, 0, .42)
						}
						jump := ui.ButtonBase().Key("chat-jump-latest").Label(T("Jump to latest")).Style(s.Height(heightControl), s.Padding(0, 12, 0, 10), s.Gap(6), s.Radius(heightControl/2), themeStyle(func() s.Attr {
							return s.Background(bgElevated)
						}), s.BorderWidth(1), s.BorderColor(rim), themeStyle(func() s.Attr {
							return s.TextColor(fg)
						}), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: -2, Color: shadowCol}))
						jump.Style(themeStyle(func() s.Attr {
							return s.Hover(s.Background(
								bgElevated.Mix(fg, .04)), s.BorderWidth(1), s.BorderColor(controlBorderHover))
						}), themeStyle(func() s.Attr {
							return s.Pressed(s.Background(bgRaised))
						}))

						jump.Style(fade).Children(func() {
							icon("down").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
							ui.Text(T("Jump to latest")).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), s.FontWeight(500), s.SingleLine(true))
						}).OnClick(modelAction(func() { v.highlight = ""; v.list.ScrollToEnd() }))
					})
				})
			})
		})
	})
	if l.Running && !l.History {
		a.chatErrorNotice(id, v)
		a.chatQuestion(id, v)
		a.chatComposer(id, v, focus)
	}
	a.chatDetail(v)
	a.nativeChatDialog(id, v)
}

func (a *App) chatRow(v *chatView, i int) {
	if i >= len(v.rows) {
		a.chatWorking(v)
		return
	}
	span := v.rows[i]
	r := v.refs[span.first]
	latest := func() agents.ChatRef {
		if n, ok := v.ids[r.ID]; ok {
			return v.refs[n]
		}
		return r
	}
	ui.Row().Key(r.ID).Style(s.Width(s.Fill), s.Justify(s.Center), s.PaddingBottom(modelValue(func() float32 {
		if i+1 < len(v.rows) && v.refs[v.rows[i+1].first].Kind == "user" {
			return 32
		}
		return 14
	}))).Children(func() {
		box := ui.Column().Key("message").Group().Style(s.Width(s.Fill), s.MaxWidth(820), s.MinWidth(0), s.Gap(6))
		box.Children(func() {
			if chatCall(r) {
				modelSection(func() any {
					if i >= len(v.rows) {
						return nil
					}
					row := v.rows[i]
					refs := append([]agents.ChatRef(nil), v.refs[row.first:row.last+1]...)
					results := make([]agents.ChatRef, len(refs))
					for n, ref := range refs {
						results[n] = v.results[ref.CallID]
					}
					return []any{refs, results, v.working}
				}, func() {
					if i < len(v.rows) {
						a.chatRun(v, i, v.rows[i])
					}
				})
				return
			}
			text := modelValue(func() messageText { value, ready := v.body(latest()); return messageText{value, ready} })
			if r.Kind == "large" {
				ui.Text(T("This record is too large to display. Use the terminal."))
				return
			}
			if r.Kind == "user" {
				modelSection(func() any { return []any{text.Get(), v.open[r.ID], v.outline, v.find.search.query, v.highlight} }, func() { value := text.Peek(); a.chatUser(v, latest(), value.text, value.ready) })
				return
			}
			if r.Kind == "attachment" {
				modelSection(func() any { return []any{text.Get(), v.pics(latest())} }, func() {
					if pics := v.pics(latest()); len(pics) > 0 {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() { a.chatPicturesRow(v, pics) })
					} else if text.Peek().ready {
						ui.Text(T("Attachment · view in terminal"))
					}
				})
				return
			}
			modelShow(func() bool {
				return v.outline && v.find.search.query != "" && text.Get().ready && (v.find.matches[r.ID] || v.find.focusHit != nil && v.find.focusHit.Ref.ID == r.ID)
			}, func() {
				modelSection(func() any { return []any{text.Get(), v.find.search.query, v.find.focusHit} }, func() { value := text.Peek(); a.chatSearchText(v, latest(), value.text, value.ready) })
			}, func() { a.chatReactiveText(v, text, r.Kind != "error") })
			modelSection(func() any { return v.pics(latest()) }, func() { a.chatPicturesRow(v, v.pics(latest())) })
			a.chatReactiveActions(r, text, false)
		})
	})
}

type messageText struct {
	text  string
	ready bool
}

func (a *App) chatReactiveText(v *chatView, text ui.Reader[messageText], md bool) {
	ui.Show(func() bool { x := text.Get(); return x.text == "" && !x.ready }, func() { ui.Text(T("Loading…")) }, func() {
		shown := func() string { value, _ := chatExcerpt(text.Get().text); return value }
		if md {
			markdown.View(shown, &v.md).Key("text").Style(s.Width(s.Fill))
		} else {
			ui.Text(shown).Key("text").Style(s.FontSize(textTitle), s.TextColor(red), s.Width(s.Fill)).Selectable()
		}
		ui.Show(func() bool { _, long := chatExcerpt(text.Get().text); return long }, func() {
			button("full-message", T("Read full message")).OnClick(modelAction(func() { a.openChatDetail(v, text.Peek().text) }))
		})
	})
}

func (a *App) chatReactiveActions(r agents.ChatRef, text ui.Reader[messageText], beside bool) {
	c := ui.Current()
	row := ui.Row().Key("message-actions").Style(s.Height(24), s.Gap(4), s.NoShrink(true))
	if !beside {
		row.Style(s.Position(s.Absolute), s.Right(0), s.Top(-4), s.Padding(0, 2, 0, 8), s.Radius(radiusControl), s.Background(bgCenter))
	}
	row.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Opacity: true})).Children(func() {
		if r.At > 0 {
			ui.Text(time.UnixMilli(r.At).Format("15:04")).Style(s.FontSize(textMicro), s.TextColor(faint))
		}
		iconButton("copy-message", "copy", T("Copy message")).Style(s.Width(22), s.Height(22)).Disabled(func() bool { return !text.Get().ready }).OnClick(func() { c.WriteClipboard(text.Peek().text) })
	})
}

// chatUserFold is how much of a long message of the person's shows until
// it is opened.
const chatUserFold, chatUserFoldLines = 900, 12

// chatUser is the person's message: a bubble to the right, a long one
// folded.
func (a *App) chatUser(v *chatView, r agents.ChatRef, text string, ready bool) {
	ui.Row().Key("user-row").Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.End), s.Gap(6)).Children(func() {
		a.chatMessageActions(r, text, ready, true)
		face := themeStyle(func() s.Attr { face, edge := bubbleFace(); return s.Of(s.Background(face), s.BorderColor(edge)) })
		bubble := ui.Column().Key("user").Style(s.MaxWidth(s.Percent(82)), s.MinWidth(0), s.Padding(10, 16), s.Gap(8), s.Radius(radiusDialog+4), face, s.BorderWidth(1))
		if v.highlight == r.ID {
			bubble.Style(s.BorderWidth(1), themeStyle(func() s.Attr {
				return s.BorderColor(accent)
			}))
		}
		bubble.Style(fade).Children(func() {
			if a.chatSearchText(v, r, text, ready) {
				return
			}
			shown, folded := text, false
			if ready && !v.open[r.ID] {
				shown, folded = foldText(text, chatUserFold, chatUserFoldLines)
			}
			if !folded && !(ready && v.open[r.ID]) {
				a.chatText(v, shown, ready, false)
				a.chatPicturesRow(v, v.pics(r))
				return
			}
			// A long message opens to its end and folds back, its height
			// moving with it, under a control whose chevron turns.
			growBox("fold-body", func() { a.chatText(v, shown, ready, false) })
			a.chatPicturesRow(v, v.pics(r))
			label := T("Show more")
			if !folded {
				label = T("Show less")
			}
			b := ui.ButtonBase().Key("fold").Label(label).Style(s.Height(24), s.Padding(0, 8, 0, 6), s.Gap(4), s.Radius(12), s.Margin(-2, 0, -4, -6))
			b.Style(themeStyle(func() s.Attr {
				return s.Hover(s.Background(
					fillHover))
			}))

			b.Style(fade).Children(func() {
				chev := icon("down").Style(s.Width(13), s.Height(13), themeStyle(func() s.Attr {
					return s.TextColor(accentInk)
				}))
				chev.Style(s.Rotate(modelValue(func() float32 { return 180 * openness(v.open[r.ID]) })), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
				ui.Text(label).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), s.FontWeight(500), themeStyle(func() s.Attr {
					return s.TextColor(accentInk)
				}), s.SingleLine(true))
			}).OnClick(modelAction(func() { v.list.HoldPlace(); v.open[r.ID] = folded }))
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
func (a *App) chatMessageActions(r agents.ChatRef, text string, ready, beside bool) {
	c := ui.Current()
	row := ui.Row().Key("message-actions").Style(s.Height(24), s.Gap(4), s.NoShrink(true))
	if !beside {
		row.Style(s.Position(s.Absolute)).Style(s.Right(0)).Style(s.Top(-4)).Style(s.Padding(0, 2, 0, 8)).Style(s.Radius(radiusControl)).Style(themeStyle(func() s.Attr {
			return s.Background(bgCenter)
		}))
	}
	row.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusWithin(s.Opacity(1)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Opacity: true})).Children(func() {
		if r.At > 0 {
			ui.Text(time.UnixMilli(r.At).Format("15:04")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
		}
		iconButton("copy-message", "copy", T("Copy message")).Style(s.Width(22), s.Height(22)).Disabled(!ready).OnClick(modelAction(func() { c.WriteClipboard(text) }))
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

func (a *App) chatText(v *chatView, text string, ready, md bool) {
	if text == "" && !ready {
		ui.Text(T("Loading…")).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}))
		return
	}
	shown, long := chatExcerpt(text)
	if md {
		markdown.View(shown, &v.md).Key("text").Style(s.Width(s.Fill))
	} else {
		ui.Text(shown).Key("text").Style(themeStyle(func() s.Attr {
			return s.FontSize(textTitle)
		}), themeStyle(func() s.Attr {
			return s.TextColor(fg)
		}), s.Width(s.Fill)).Selectable()
	}
	if long {
		button("full-message", T("Read full message")).Style(s.Height(heightSmall), themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		})).OnClick(modelAction(func() { a.openChatDetail(v, text) }))
	}
}

func (a *App) chatDetail(v *chatView) {
	c := ui.Current()
	opened := bindField(&v.detailOpen)
	ui.Watch(opened.Get, func(open, old bool) {
		if old && !open {
			v.detail = nil
		}
	})
	ui.DialogBase(opened, func(backdrop, panel ui.Element) {
		panel.Key(struct {
			kind string
			view *chatView
		}{"chat-full-message", v})
		dialogLook(backdrop, panel)
		panel.Style(s.Width(900), s.MaxWidth(s.Percent(92)), s.Height(650), s.MaxHeight(s.Percent(88)), s.Overflow(s.Clip))
		ui.Row().Style(s.Height(46), s.Padding(0, 12, 0, 18), s.Gap(4), themeStyle(func() s.Attr { return s.BorderColor(edge) }), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(T("Full message")).Style(themeStyle(func() s.Attr { return s.FontSize(textTitle) }), s.FontWeight(600), s.Grow(1))
			modelDynamic(func() bool { return v.detail != nil && v.detail.preview }, func(preview bool) {
				glyph, label := "eye", T("Show preview")
				if preview {
					glyph, label = "code", T("Show source")
				}
				iconButton("full-message-mode", glyph, label).OnClick(modelAction(func() {
					if d := v.detail; d != nil {
						d.preview = !d.preview
					}
				}))
			})
			iconButton("copy-full-message", "copy", T("Copy message")).OnClick(func() {
				if d := v.detail; d != nil {
					c.WriteClipboard(d.text)
				}
			})
			iconButton("close-full-message", "close", T("Close")).OnClick(modelAction(func() { v.detailOpen = false }))
		})
		modelDynamic(func() bool { return v.detail != nil && v.detail.preview }, func(preview bool) {
			d := v.detail
			if d == nil {
				return
			}
			if preview {
				if d.md.Theme == nil {
					d.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55}
				}
				d.md.Theme.CodeFont = a.monoFont()
				ui.ScrollView().Key("full-message-preview").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() { markdown.View(d.rendered, &d.md).Key(d).Style(s.Width(s.Fill), s.Padding(12, 24, 24, 24)) })
			} else {
				ui.Watch(modelValue(func() editor.Font { return editor.Font{Family: a.monoFont(), Size: textLabel} }).Get, func(font, _ editor.Font) { d.Font = font; d.Theme = a.codeTheme(); d.Refresh() })
				editor.View(d.State).Key(d).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
			}
		})
	})
}
