package remote

import (
	"strings"
	"testing"
)

const codexQuestion = "Question 1/2 (2 unanswered)\nChoose an approach.\n› 1. Existing CLI\n     Preserve the same process and terminal.\n  2. None of the above\n     Optionally, add details in notes (tab).\ntab to add notes | enter to submit answer | ←/→ to navigate questions | esc to interrupt"
const piQuestion = "────────────────\n ← □ Approach □ Details ✓ Submit →\nChoose an approach.\n> 1. Native\n     Same terminal process.\n  2. Type something.\nTab/←→ navigate • ↑↓ select • Enter confirm • Esc cancel\n────────────────"

func TestQuestionCodexNotesAndSteps(t *testing.T) {
	q := ParseQuestion(codexQuestion)
	if q == nil || !q.Notes || q.Step != 1 || q.Total != 2 || q.Previous != "\x1b[5~" || !q.Custom[1] || !strings.Contains(q.Options[0].Label, "Preserve") {
		t.Fatalf("%+v", q)
	}
	s := strings.Replace(codexQuestion, "tab to add notes | enter to submit answer | ←/→ to navigate questions | esc to interrupt", "› Add notes\ntab or esc to clear notes | enter to submit answer", 1)
	notes := ParseQuestion(s)
	if notes == nil || !notes.InputActive || notes.FP != q.FP || notes.State == q.State {
		t.Fatalf("notes %+v", notes)
	}
	typed := ParseQuestion(strings.Replace(s, "› Add notes", "› 中文说明", 1))
	if typed == nil || typed.Input != "中文说明" || typed.FP != q.FP {
		t.Fatalf("typed %+v", typed)
	}
	numeric := ParseQuestion(strings.Replace(s, "› Add notes", "› 123. answer", 1))
	if numeric == nil || numeric.Input != "123. answer" || numeric.FP != q.FP {
		t.Fatalf("numeric notes %+v", numeric)
	}
	step := ParseQuestion(strings.Replace(codexQuestion, "Question 1/2 (2 unanswered)", "Question 2/2 (1 unanswered, 10s)", 1))
	if step == nil || step.FP == q.FP {
		t.Fatal("steps collided")
	}
	for _, body := range []string{"Type your answer (optional)", "中文回答"} {
		free := ParseQuestion("Question 1/1 (1 unanswered)\nShare details.\n› " + body + "\nenter to submit answer | esc to interrupt")
		if free == nil || !free.InputActive || len(free.Options) != 0 || free.Context != "Share details." {
			t.Fatalf("free %+v", free)
		}
	}
	final := ParseQuestion("Question 2/2\nShare details.\n› 123. answer\nenter to submit all | esc to interrupt")
	if final == nil || !final.Final || final.Input != "123. answer" || final.Editor != "codex" {
		t.Fatalf("final freeform %+v", final)
	}
}

func TestQuestionPiCustomAndReview(t *testing.T) {
	q := ParseQuestion(piQuestion)
	if q == nil || q.Multi || !q.Custom[1] || q.Next != "\x1b[C" {
		t.Fatalf("%+v", q)
	}
	s := strings.ReplaceAll(strings.ReplaceAll(piQuestion, "> 1.", "  1."), "  2. Type something.", "> 2. Type something. ✎")
	s = strings.Replace(s, "Tab/←→ navigate • ↑↓ select • Enter confirm • Esc cancel", "Your answer:\n────────\n中文内容\nsecond line\n────────\nEnter to submit • Esc to go back", 1)
	input := ParseQuestion(s)
	if input == nil || !input.InputActive || input.FP != q.FP || input.Input != "中文内容\nsecond line" || input.Next != "" {
		t.Fatalf("input %+v", input)
	}
	review := ParseQuestion("────────\n ← ■ Approach ■ Details ✓ Submit →\nReady to submit\nApproach: Native\nDetails: (wrote) 中文内容\nPress Enter to submit\nTab/←→ navigate • ↑↓ select • Enter confirm • Esc cancel\n────────")
	if review == nil || !review.Review || !strings.Contains(review.Context, "Details:") {
		t.Fatalf("review %+v", review)
	}
}

func TestQuestionCheckboxesAndFields(t *testing.T) {
	s := "Select capabilities.\n› [ ] Chat\n  [x] Anchors\n  [ ] Forms\nSpace to toggle • Enter to submit • Esc to cancel"
	q := ParseQuestion(s)
	if q == nil || !q.Multi || !q.Checked[1] || len(q.Options) != 3 {
		t.Fatalf("%+v", q)
	}
	checked := ParseQuestion(strings.Replace(s, "[ ] Chat", "[x] Chat", 1))
	if checked == nil || checked.FP != q.FP || checked.State == q.State {
		t.Fatal("checkbox identity")
	}
	f := ParseQuestion("Connection settings\n› Host: [localhost]\n  Label: []\nTab next field • Ctrl+U clear • Enter submit • Esc cancel")
	if f == nil || len(f.Fields) != 2 || f.Field != 0 || f.Clear != "\x15" {
		t.Fatalf("fields %+v", f)
	}
	for _, bad := range []string{strings.Replace(s, "Space to toggle • ", "", 1), strings.ReplaceAll(s, "› ", "  "), s + "\nWork completed", "Some prose\n› Name: [something]\nEnter submit"} {
		if ParseQuestion(bad) != nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestQuestionRichRadioAndMultiCustom(t *testing.T) {
	radio := ParseQuestion("Choose database. [single-select]\n❯ ○ Postgres\n  ◉ MySQL\n  ○ Other\n↑↓ navigate • Enter select • Esc cancel")
	if radio == nil || radio.Multi || radio.Selected != 0 || !radio.Custom[2] {
		t.Fatalf("radio %+v", radio)
	}
	s := "Which tests? [multi-select]\n❯ ☑ Unit tests\n  ☐ Other\n↑↓ navigate • Space toggle • Tab/←→ navigate • Enter next question • Esc cancel"
	q := ParseQuestion(s)
	input := strings.ReplaceAll(strings.ReplaceAll(s, "❯ ☑ Unit tests", "  ☑ Unit tests"), "  ☐ Other", "❯ ☐ Other")
	input = strings.Replace(input, "↑↓ navigate • Space toggle • Tab/←→ navigate • Enter next question • Esc cancel", "Your answer:\n中文回答\nEnter submit • blank = ask to rephrase • Esc go back", 1)
	editor := ParseQuestion(input)
	if q == nil || editor == nil || !editor.Multi || !editor.InputActive || editor.Input != "中文回答" || q.FP != editor.FP {
		t.Fatalf("question=%+v editor=%+v", q, editor)
	}
	saved := ParseQuestion(strings.Replace(s, "☐ Other", "☑ Other: 中文回答", 1))
	if saved == nil || saved.FP != q.FP || saved.CustomValue != "中文回答" {
		t.Fatalf("saved %+v", saved)
	}
}

func BenchmarkQuestionParse(b *testing.B) {
	s := strings.Repeat("old output\n", 10000) + codexQuestion
	b.ReportAllocs()
	for b.Loop() {
		if ParseQuestion(s) == nil {
			b.Fatal("no question")
		}
	}
}
