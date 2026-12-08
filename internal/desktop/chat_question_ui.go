package desktop

import (
	"carrel/internal/remote"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The compact card remains above the composer while the conversation can be
// scrolled independently. Answers are drafts until an explicit submit.
func (a *App) chatQuestion(id string, v *chatView) {
	questionCard(v, func() bool { return true }, func(answer chatQuestionAnswer) { a.runChatQuestion(id, v, answer) }, func() { v.terminal = true })
}

// questionCard consumes question state and explicit actions. Remote callers do
// not receive local session IDs, file openers or input adapters.
func questionCard(v *chatView, can func() bool, answer func(chatQuestionAnswer), openTerminal func()) {
	modelSection(func() *remote.Question {
		if v.question == nil {
			return nil
		}
		q := *v.question
		q.Options = slices.Clone(q.Options)
		q.Checked = slices.Clone(q.Checked)
		q.Custom = slices.Clone(q.Custom)
		q.Fields = slices.Clone(q.Fields)
		return &q
	}, func() {
		q := v.question
		if q == nil {
			return
		}
		d := v.questionDraft()
		busy := modelValue(func() bool { return !can() || v.sending || v.questionSent == q.FP })
		complex := q.Multi || q.Notes || q.InputActive || q.Review || len(q.Fields) > 0 || slices.Contains(q.Custom, true)
		ui.Row().Key("chat-question-wrap").Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(8, 20, 0, 20), s.NoShrink(true)).Children(func() {
			ui.Column().Key("chat-question").Style(s.Width(s.Fill), s.MaxWidth(820), s.Padding(12, 14), s.Gap(10), s.Radius(radiusSurface), themeStyle(func() s.Attr {
				return s.Background(bgSide)
			}), s.BorderWidth(1), themeStyle(func() s.Attr {
				return s.BorderColor(primary.step(7))
			})).Children(func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					title := T("Your answer")
					if q.Editor == "picker" {
						title = T(strings.Split(q.Context, "\n")[0])
					}
					if q.Review {
						title = T("Review answers")
					}
					ui.Text(title).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.FontWeight(600), s.Grow(1))
					if q.Total > 0 {
						ui.Text(Tf("%d of %d", q.Step, q.Total)).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(muted)
						}))
					}
					if openTerminal != nil {
						iconButton("question-terminal", "terminal", T("Open terminal")).Style(s.Width(24), s.Height(24)).OnClick(modelAction(openTerminal))
					}
				})
				ui.ScrollView().Key("question-options").Style(s.Width(s.Fill), s.MaxHeight(280), s.Gap(8)).Children(func() {
					if q.Editor != "picker" {
						ui.Text(q.Context).Style(themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						}), themeStyle(func() s.Attr {
							return s.TextColor(fg)
						}), s.Width(s.Fill)).Selectable()
					}
					for i, o := range q.Options {
						if complex {
							ui.Column().Key(o.Key).Style(s.Width(s.Fill)).Children(func() {
								if q.Multi {
									ui.Checkbox(bindField(&d.Checks[i]), o.Label).Style(themeStyle(func() s.Attr {
										return s.FontSize(textBody)
									}), s.Width(s.Fill)).Disabled(busy)
								} else {
									ui.Radio(bindField(&d.Choice), i, o.Label).Style(themeStyle(func() s.Attr {
										return s.FontSize(textBody)
									}), s.Width(s.Fill)).Disabled(busy)
								}
							})
						} else {
							row := ui.ButtonBase().Key(o.Key).Label(o.Label).Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(9, 12), s.Radius(radiusControl), s.BorderWidth(1), themeStyle(func() s.Attr {
								return s.BorderColor(border)
							}), themeStyle(func() s.Attr {
								return s.Background(bgCenter)
							})).Disabled(busy)
							if q.Editor == "picker" && i == q.Selected {
								row.Style(s.BorderWidth(1), themeStyle(func() s.Attr {
									return s.BorderColor(primary.step(7))
								})).Style(themeStyle(func() s.Attr {
									return s.Background(fillActive)
								}))
							}
							row.Children(func() {
								ui.Text(o.Label).Style(themeStyle(func() s.Attr {
									return s.FontSize(textBody)
								}), themeStyle(func() s.Attr {
									return s.TextColor(fg)
								}), s.Width(s.Fill))
							}).OnClick(modelAction(func() { answer(chatQuestionAnswer{Choice: i}) }))
						}
					}
					for i, f := range q.Fields {
						ui.Column().Key("question-field-"+f.Label).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							ui.Text(modelValue(func() string {
								return f.Label
							})).Style(themeStyle(func() s.Attr {
								return s.FontSize(textSmall)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
							ui.TextInputBase(bindField(&d.Fields[i])).Label(modelValue(func() string {
								return f.Label
							})).Style(s.Width(s.Fill), s.Height(heightControl), themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							})).Disabled(busy)
						})
					}
					custom := modelValue(func() bool {
						custom := d.Choice >= 0 && d.Choice < len(q.Custom) && q.Custom[d.Choice]
						if q.Multi {
							for i, checked := range d.Checks {
								if checked && q.Custom[i] {
									custom = true
								}
							}
						}
						return custom
					})
					modelShow(func() bool { return q.Notes && !custom.Get() }, func() {
						ui.Checkbox(bindField(&d.Notes), T("Add notes")).Key("question-notes").Style(themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						})).Disabled(busy)
					})
					modelShow(func() bool { return q.InputActive || custom.Get() || d.Notes }, func() {
						ui.TextArea(bindField(&d.Text)).Placeholder(T("Type your answer…")).Lines(2, 5).Key("question-answer-text").Label(T("Answer text")).Style(s.Width(s.Fill), s.MinHeight(58), themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						})).Disabled(busy)
					})
				})
				ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Wrap(true)).Children(func() {
					if q.Previous != "" {
						label := T("Previous question")
						if q.Editor == "picker" {
							label = T("Previous option")
						}
						button("question-previous", label).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						})).Disabled(func() bool { return busy.Get() || q.Step == 1 }).OnClick(modelAction(func() { answer(chatQuestionAnswer{Navigate: q.Previous}) }))
					}
					if q.Next != "" {
						label := T("Next question")
						if q.Editor == "picker" {
							label = T("Next option")
						}
						button("question-next", label).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						})).Disabled(func() bool { return busy.Get() || q.Total > 0 && q.Step == q.Total }).OnClick(modelAction(func() { answer(chatQuestionAnswer{Navigate: q.Next}) }))
					}
					if q.Editor == "picker" && strings.Contains(q.Context, "←/→") {
						iconButton("effort-less", "back", T("Lower thinking effort")).Disabled(busy).OnClick(modelAction(func() { answer(chatQuestionAnswer{Navigate: "\x1b[D"}) }))
						ui.Text(strings.SplitN(q.Context, "\n", 2)[1]).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(muted)
						}), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
						iconButton("effort-more", "chevron", T("Higher thinking effort")).Disabled(busy).OnClick(modelAction(func() { answer(chatQuestionAnswer{Navigate: "\x1b[C"}) }))
					}
					ui.Spacer().Style(s.Grow(1))
					if q.Cancel {
						label := T("Cancel")
						if q.InputActive && len(q.Options) > 0 && q.Editor != "codebuddy" {
							label = T("Back to choices")
						}
						button("question-cancel", label).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						})).Disabled(busy).OnClick(modelAction(func() { answer(chatQuestionAnswer{Navigate: "\x1b"}) }))
					}
					if complex {
						label := T("Submit answer")
						if q.Review || q.Final {
							label = T("Submit all answers")
						}
						missing := modelValue(func() bool { return len(q.Options) > 0 && !q.Multi && d.Choice < 0 })
						button("question-submit", label).Style(themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						})).Disabled(func() bool { return busy.Get() || missing.Get() }).OnClick(modelAction(func() {
							answer(chatQuestionAnswer{Choice: d.Choice, Checks: slices.Clone(d.Checks), Text: d.Text, Notes: d.Notes, Fields: slices.Clone(d.Fields)})
						}))
					}
				})
				modelShow(
					func() bool {
						return v.questionSent == q.FP
					}, func() {
						ui.Text(T("Answer sent — waiting for CLI")).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(muted)
						}))
					})
				modelShow(
					func() bool {
						return v.sending
					}, func() {
						ui.Text(T("Sending answer…")).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(muted)
						}))
					})
				modelShow(
					func() bool {
						return v.questionErr != ""
					}, func() {
						ui.Text(modelValue(func() string {
							return v.questionErr
						})).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(yellow)
						}), s.Width(s.Fill))
					})
			})
		})
	})
}
