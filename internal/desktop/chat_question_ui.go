package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The compact card remains above the composer while the conversation can be
// scrolled independently. Answers are drafts until an explicit submit.
func (a *App) chatQuestion(c *ui.Context, id string, v *chatView) {
	questionCard(c, v, true, func(answer chatQuestionAnswer) { a.runChatQuestion(id, v, answer) }, func() { v.terminal = true })
}

// questionCard consumes question state and explicit actions. Remote callers do
// not receive local session IDs, file openers or input adapters.
func questionCard(c *ui.Context, v *chatView, can bool, answer func(chatQuestionAnswer), openTerminal func()) {
	q := v.question
	if q == nil {
		return
	}
	d := v.questionDraft()
	busy := !can || v.sending || v.questionSent == q.FP
	complex := q.Multi || q.Notes || q.InputActive || q.Review || len(q.Fields) > 0 || slices.Contains(q.Custom, true)
	ui.Row(c.Key("chat-question-wrap")).FillWidth().Justify(ui.Center).Padding(8, 20, 0, 20).Shrink(0).Children(func() {
		ui.Column(c.Key("chat-question")).FillWidth().MaxWidth(820).Padding(12, 14).Gap(10).Radius(radiusSurface).Background(bgSide).Border(1, primary.step(7)).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				title := T("Your answer")
				if q.Editor == "picker" {
					title = T(strings.Split(q.Context, "\n")[0])
				}
				if q.Review {
					title = T("Review answers")
				}
				ui.Text(c, title).FontSize(textBody).FontWeight(600).Grow(1)
				if q.Total > 0 {
					ui.Text(c, Tf("%d of %d", q.Step, q.Total)).FontSize(textSmall).TextColor(muted)
				}
				if openTerminal != nil {
					iconButton(c, "question-terminal", "terminal", T("Open terminal")).Size(24, 24).OnClick(openTerminal)
				}
			})
			ui.Scroll(c.Key("question-options")).FillWidth().MaxHeight(280).Gap(8).Children(func() {
				if q.Editor != "picker" {
					ui.Text(c, q.Context).FontSize(textBody).TextColor(fg).Selectable().FillWidth()
				}
				for i, o := range q.Options {
					if complex {
						ui.Column(c.Key(o.Key)).FillWidth().Children(func() {
							if q.Multi {
								ui.Checkbox(c, &d.Checks[i], o.Label).FontSize(textBody).FillWidth().Disabled(busy)
							} else {
								ui.Radio(c, &d.Choice, i, o.Label).FontSize(textBody).FillWidth().Disabled(busy)
							}
						})
					} else {
						row := ui.ButtonBase(c.Key(o.Key)).Label(o.Label).FillWidth().MinHeight(34).Padding(9, 12).Radius(radiusControl).Border(1, border).Background(bgCenter).Disabled(busy)
						if q.Editor == "picker" && i == q.Selected {
							row.Border(1, primary.step(7)).Background(fillActive)
						}
						row.Children(func() {
							ui.Text(c, o.Label).FontSize(textBody).TextColor(fg).FillWidth()
						}).OnClick(func() { answer(chatQuestionAnswer{Choice: i}) })
					}
				}
				for i, f := range q.Fields {
					ui.Column(c.Key("question-field-" + f.Label)).FillWidth().Gap(4).Children(func() {
						ui.Text(c, f.Label).FontSize(textSmall).TextColor(muted)
						ui.TextInputBase(c, &d.Fields[i]).Label(f.Label).FillWidth().Height(heightControl).FontSize(textBody).Disabled(busy)
					})
				}
				custom := d.Choice >= 0 && d.Choice < len(q.Custom) && q.Custom[d.Choice]
				if q.Multi {
					for i, checked := range d.Checks {
						if checked && q.Custom[i] {
							custom = true
						}
					}
				}
				if q.Notes && !custom {
					ui.Checkbox(c.Key("question-notes"), &d.Notes, T("Add notes")).FontSize(textBody).Disabled(busy)
				}
				if q.InputActive || custom || d.Notes {
					ui.TextArea(c.Key("question-answer-text"), &d.Text).Label(T("Answer text")).Placeholder(T("Type your answer…")).FillWidth().Lines(2, 5).MinHeight(58).FontSize(textBody).Disabled(busy)
				}
			})
			ui.Row(c).Gap(8).FillWidth().Wrap().Children(func() {
				if q.Previous != "" {
					label := T("Previous question")
					if q.Editor == "picker" {
						label = T("Previous option")
					}
					button(c, "question-previous", label).FontSize(textSmall).Disabled(busy || q.Step == 1).OnClick(func() { answer(chatQuestionAnswer{Navigate: q.Previous}) })
				}
				if q.Next != "" {
					label := T("Next question")
					if q.Editor == "picker" {
						label = T("Next option")
					}
					button(c, "question-next", label).FontSize(textSmall).Disabled(busy || q.Total > 0 && q.Step == q.Total).OnClick(func() { answer(chatQuestionAnswer{Navigate: q.Next}) })
				}
				if q.Editor == "picker" && strings.Contains(q.Context, "←/→") {
					iconButton(c, "effort-less", "back", T("Lower thinking effort")).Disabled(busy).OnClick(func() { answer(chatQuestionAnswer{Navigate: "\x1b[D"}) })
					ui.Text(c, strings.SplitN(q.Context, "\n", 2)[1]).FontSize(textSmall).TextColor(muted).SingleLine().Shrink(1).MinWidth(0)
					iconButton(c, "effort-more", "chevron", T("Higher thinking effort")).Disabled(busy).OnClick(func() { answer(chatQuestionAnswer{Navigate: "\x1b[C"}) })
				}
				ui.Spacer(c).Grow(1)
				if q.Cancel {
					label := T("Cancel")
					if q.InputActive && len(q.Options) > 0 && q.Editor != "codebuddy" {
						label = T("Back to choices")
					}
					button(c, "question-cancel", label).FontSize(textSmall).Disabled(busy).OnClick(func() { answer(chatQuestionAnswer{Navigate: "\x1b"}) })
				}
				if complex {
					label := T("Submit answer")
					if q.Review || q.Final {
						label = T("Submit all answers")
					}
					missing := len(q.Options) > 0 && !q.Multi && d.Choice < 0
					button(c, "question-submit", label).FontSize(textBody).Disabled(busy || missing).OnClick(func() {
						answer(chatQuestionAnswer{Choice: d.Choice, Checks: slices.Clone(d.Checks), Text: d.Text, Notes: d.Notes, Fields: slices.Clone(d.Fields)})
					})
				}
			})
			if v.questionSent == q.FP {
				ui.Text(c, T("Answer sent — waiting for CLI")).FontSize(textSmall).TextColor(muted)
			}
			if v.sending {
				ui.Text(c, T("Sending answer…")).FontSize(textSmall).TextColor(muted)
			}
			if v.questionErr != "" {
				ui.Text(c, v.questionErr).FontSize(textSmall).TextColor(yellow).FillWidth()
			}
		})
	})
}
