package remote

import (
	"strings"
	"testing"
)

const choiceScreen = "Which implementation should I use?\n\n❯ 1. Keep the existing CLI\n  2. Build a new transport\n\nEnter to select · Esc to cancel"

func TestQuestionRequiresLiveSingleChoice(t *testing.T) {
	q := ParseQuestion(choiceScreen)
	if q == nil || q.Selected != 0 || len(q.Options) != 2 || q.Context != "Which implementation should I use?" || string(q.Keys("2")) != "\x1b[B\r" {
		t.Fatalf("question %+v", q)
	}
	moved := strings.ReplaceAll(strings.ReplaceAll(choiceScreen, "❯ 1.", "  1."), "  2.", "❯ 2.")
	other := ParseQuestion(moved)
	if other == nil || other.FP != q.FP || string(other.Keys("1")) != "\x1b[A\r" {
		t.Fatal("cursor affected question identity", other)
	}
	for name, s := range map[string]string{
		"ordinary numbered prose": "Which implementation?\n1. First\n2. Second",
		"no confirmation hint":    strings.ReplaceAll(choiceScreen, "Enter to select · Esc to cancel", ""),
		"no live cursor":          strings.ReplaceAll(choiceScreen, "❯", ""),
		"multiple selection":      choiceScreen + "\nSpace to toggle · Enter to submit",
		"completed prompt":        choiceScreen + "\nRunning tests now",
		"ordinary description":    choiceScreen + "\nA description of the results",
		"unknown context":         "❯ 1. Yes\n  2. No\nEnter to confirm",
	} {
		if got := ParseQuestion(s); got != nil {
			t.Errorf("%s accepted %+v", name, got)
		}
	}
}

func TestQuestionFingerprintIncludesApprovalContextAndFullLabels(t *testing.T) {
	s := "╭─────────────────╮\n│ Run command?    │\n│ npm test        │\n│ ❯ 1. Yes        │\n│   2. No         │\n│ Enter to confirm│\n╰─────────────────╯"
	q := ParseQuestion(s)
	changed := ParseQuestion(strings.ReplaceAll(s, "npm test", "git push"))
	if q == nil || changed == nil || q.FP == changed.FP || !strings.Contains(q.Context, "npm test") {
		t.Fatal("approval context not protected", q, changed)
	}
	long := strings.Repeat("permission", 30)
	q = ParseQuestion(strings.ReplaceAll(choiceScreen, "Build a new transport", long+" A"))
	changed = ParseQuestion(strings.ReplaceAll(choiceScreen, "Build a new transport", long+" B"))
	if q == nil || changed == nil || q.FP == changed.FP || q.Options[1].Label != long+" A" {
		t.Fatal("long options truncated")
	}
}
