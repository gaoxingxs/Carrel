package remote

import "testing"

func TestParsePrompt(t *testing.T) {
	claude := `PS D:\dev\carrel> claude
╭──────────────────────────────────────────────────────────────╮
│ Bash command                                                 │
│                                                              │
│   git push origin feat/export-guard                          │
│   Push the branch                                            │
│                                                              │
│ Do you want to proceed?                                      │
│ ❯ 1. Yes                                                     │
│   2. Yes, and don't ask again for git push commands in       │
│   D:\dev\carrel                                              │
│   3. No, and tell Claude what to do differently (esc)        │
╰──────────────────────────────────────────────────────────────╯
`
	p := ParsePrompt(claude)
	if p == nil || p.Question != "Do you want to proceed?" || len(p.Options) != 3 || p.Options[0] != (Option{"1", "Yes"}) || p.Options[2].Label != "No, and tell Claude what to do differently (esc)" || p.FP == "" {
		t.Fatalf("claude %+v", p)
	}

	codex := `Would you like to run the following command?

  $ npm test -- auth/redirect

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for this command (a)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel`
	q := ParsePrompt(codex)
	if q == nil || q.Question != "$ npm test -- auth/redirect" || len(q.Options) != 3 || q.Options[1].Key != "2" {
		t.Fatalf("codex %+v", q)
	}

	// The same menu gives the same name; another, another.
	if again := ParsePrompt(claude); again.FP != p.FP || again.FP == q.FP {
		t.Fatal("fingerprints")
	}

	for name, text := range map[string]string{
		"a plain shell":      "PS C:\\> dir\n\n    Directory: C:\\\n\nMode  LastWriteTime  Name\n----  -------------  ----\nd----  2026/11/16  Windows\nPS C:\\>",
		"one option":         "Continue?\n❯ 1. Yes\n",
		"out of order":       "Pick\n1. a\n3. c\n",
		"history above work": "Do you want to proceed?\n❯ 1. Yes\n  2. No\nRunning…\nok  carrel/internal/a\nok  carrel/internal/b\nok  carrel/internal/c\nok  carrel/internal/d\n",
		"empty":              "",
	} {
		if p := ParsePrompt(text); p != nil {
			t.Errorf("%s: %+v", name, p)
		}
	}

	// Pointed numbered approval without trailing Enter hint converts to Question
	// so desktop Chat can render and answer it directly.
	if qFromPrompt := p.ToQuestion(); qFromPrompt == nil || qFromPrompt.Selected != 0 || len(qFromPrompt.Options) != 3 || string(qFromPrompt.Keys("2")) != "\x1b[B\r" {
		t.Fatalf("ToQuestion: %+v", qFromPrompt)
	}

	// ParseAnyPrompt & AnswerBytes fall back to structured ParseQuestion menus
	// (e.g. radio/arrow menus without numeric prefixes).
	radio := "Allow running command?\n❯ ◉ Yes\n  ◯ No\nEnter to select · Esc to cancel"
	rp := ParseAnyPrompt(radio)
	if rp == nil || rp.Question != "Allow running command?" || len(rp.Options) != 2 {
		t.Fatalf("ParseAnyPrompt radio: %+v", rp)
	}
	if keys, _ := AnswerBytes(radio, "2", rp.FP); string(keys) != "\x1b[B\r" {
		t.Fatalf("AnswerBytes radio: %q", keys)
	}
	if keys, _ := AnswerBytes(claude, "2", p.FP); string(keys) != "2" {
		t.Fatalf("AnswerBytes numbered: %q", keys)
	}
}
