package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Claude Code's /model, as it draws it: a picker that scrolls, in columns,
// which the chat does not read as a question.
const claudeModelPicker = "   Select model\r\n" +
	"   Switch between Claude models. Your pick becomes the default for new\r\n" +
	"   sessions. For other/previous model names, specify with --model.\r\n\r\n" +
	"     1. Default (recommended)  Opus 5.5 · Best for everyday, complex tasks\r\n" +
	"   ❯ 2. Opus ✔                 Opus 5.5 · Best for everyday, complex tasks\r\n" +
	"   ↓ 3. Fable                  Fable 5.2 · Most capable for your hardest\r\n" +
	"                               … +2 models\r\n" +
	"                               ● High effort ←/→ to adjust\r\n\r\n" +
	"   Enter to set as default · s to use this session only · Esc to cancel"

func TestCLIScreen(t *testing.T) {
	for _, s := range []string{
		claudeModelPicker,
		"  Select Model and Effort\n\n  4. cloudflare/clef-flash\n› 9. GPT-6 Astra (current)\n↓\n  enter select · esc back\n",
	} {
		if !cliScreen(s) {
			t.Fatalf("a picker not seen:\n%s", s)
		}
	}
	for _, s := range []string{
		"> \n  ? for shortcuts\n",
		"✻ Working… (3s · esc to interrupt)\n> \n",
		"• Working (2s • esc to interrupt)\n› Ask Codex\n",
		"",
	} {
		if cliScreen(s) {
			t.Fatalf("a prompt taken for a picker:\n%s", s)
		}
	}
}

// A command that opens the CLI's picker brings the terminal in front, and
// the chat back once the CLI leaves it.
func TestChatCommandOpensCLIPicker(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	conn.onWrite = func(data []byte) {
		switch string(data) {
		case "\r":
			go func() { conn.out <- []byte("\x1b[2J\x1b[H" + claudeModelPicker) }()
		case "\x1b":
			go func() { conn.out <- []byte("\x1b[2J\x1b[H> \r\n  ? for shortcuts") }()
		}
	}
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	if !a.sendChat(id, v, "/model") {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return v.terminal })
	if !v.pickerTerminal || !strings.Contains(a.live[id].Term.Text(), "Select model") {
		t.Fatal("the picker's terminal is not in front")
	}
	a.live[id].Term.Send([]byte("\x1b"))
	waitUI(t, tt, func() bool { return !v.terminal })
	if v.pickerTerminal {
		t.Fatal("the picker is still marked open")
	}
}
