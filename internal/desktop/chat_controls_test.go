package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestChatNativePTYModelPicker(t *testing.T) {
	ui.TakeTurn(t)
	testChatPTYKeyboard(t, false)
}

func TestChatHerdrCoreKeyboard(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("set CARREL_TEST_HC=1")
	}
	testChatPTYKeyboard(t, true)
}

func testChatPTYKeyboard(t *testing.T, useCore bool) {
	if runtime.GOOS != "windows" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires Windows ConPTY")
	}
	fixture, store := buildFixture(t), t.TempDir()
	var a *App
	var core *hc.Client
	if useCore {
		a, core = coreApp(t, t.TempDir())
	} else {
		a = testApp(t)
		go a.monitorProcesses()
	}
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	a.state.LocalTerminals = !useCore
	a.state.Projects = []workspace.Project{{ID: "picker", Name: "Picker test", Root: shellDir(t)}}
	a.state.ActiveProject = "picker"
	tt := newTester(t, a.view, 1200, 900)
	if useCore {
		labels := a.coreLabels()
		labels["carrel.spike"], labels[labelID] = "1", workspace.ID()
		labels[labelProject], labels[labelAgent], labels[labelName] = "picker", "Shell", "Chat keyboard verification"
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		tm, err := core.Run(ctx, hc.RunOptions{Argv: a.state.Shell, Cwd: a.state.Projects[0].Root, Labels: labels, Size: &hc.Size{Cols: 120, Rows: 32}, Display: coreDisplay()})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if !a.discard(core, tm.Address, true) {
				t.Errorf("failed to remove test terminal %s", tm.Address)
			}
		})
		a.coreReady(core, []hc.Terminal{tm})
	} else {
		a.createTerminal()
	}
	id := a.state.ActiveSession
	term := a.live[id].Term
	t.Cleanup(func() {
		if t.Failed() {
			l := a.live[id]
			t.Logf("picker terminal: %q; detected=%+v status=%+v", term.Text(), l.Detected, l.Status)
			if v := a.chats[id]; v != nil {
				t.Logf("picker chat: draft=%q sending=%v commandWaiting=%v question=%+v", v.draft, v.sending, v.commandWaiting, v.question)
			}
		}
	})
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") })
	tt.Type("& '" + fixture + "' --picker --store '" + store + "'")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_PICKER_READY") })
	waitUI(t, tt, detected(a, id, "Codex"))
	paths, _ := filepath.Glob(filepath.Join(store, "sessions", "*", "*", "*", "*.jsonl"))
	if len(paths) != 1 {
		t.Fatalf("fixture paths %v", paths)
	}
	a.state.Session(a.live[id].SessionID).SourcePath = paths[0]
	v := a.chatFor(id)
	// A provider failure can exist only on the terminal screen. Switching
	// to Chat must still show it through both ConPTY and herdr-core.
	tt.Type("/fail")
	time.Sleep(250 * time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), capacityError) })
	v.terminal = false
	publishFrame(tt)
	waitUI(t, tt, func() bool { return tt.HasText(capacityError) })
	// A working turn handles bare Escape without terminating the CLI.
	typeField(t, tt, T("Message"), "/work")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return !v.sending && strings.Contains(term.Text(), "CARREL_TASK_WORKING") })
	if tt.HasText(capacityError) {
		t.Fatal("previous failure survived the new turn")
	}
	tt.Key(0, ui.KeyEscape)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_PICKER_READY") })
	interrupted, err := os.ReadFile(filepath.Join(store, "interrupted.txt"))
	if err != nil || string(interrupted) != "\x1b" || !a.live[id].Running {
		t.Fatalf("PTY interruption: %q %v", interrupted, err)
	}
	waitUI(t, tt, func() bool { return !v.commandWaiting })
	typeField(t, tt, T("Message"), "/model")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Editor == "picker" })
	// Escape from the Chat composer must cancel through the real ConPTY.
	click(t, tt, T("Message"))
	tt.Key(0, ui.KeyEscape)
	// Screen parsing and the process monitor settle independently. Wait
	// for the composer to become enabled after the cancelled picker.
	waitUI(t, tt, func() bool { return a.canChatSend(id, v) && strings.Contains(term.Text(), "CARREL_PICKER_READY") })
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return v.draft == "/model" })
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Editor == "picker" })
	click(t, tt, "fixture/b")
	waitUI(t, tt, func() bool {
		return !v.sending && v.question != nil && strings.Contains(v.question.Context, "Reasoning")
	})
	click(t, tt, "High")
	waitUI(t, tt, func() bool {
		return !v.sending && v.question == nil && strings.Contains(term.Text(), "CARREL_PICKER_DONE")
	})
	data, err := os.ReadFile(filepath.Join(store, "picker-result.json"))
	var result struct{ Model, Effort int }
	if err != nil || json.Unmarshal(data, &result) != nil || result.Model != 1 || result.Effort != 2 {
		t.Fatalf("PTY selection: %s %v", data, err)
	}
	if v.terminal || a.live[id].Term != term {
		t.Fatal("picker replaced the chat or process")
	}
	term.Send([]byte("q"))
	waitUI(t, tt, detected(a, id, ""))
	if a.sendChat(id, v, "must not reach shell") {
		t.Fatal("sent after exit")
	}
}

func TestChatPickerLayouts(t *testing.T) {
	ui.TakeTurn(t)
	for _, screen := range []string{
		claudeModelPicker,
		"Select Model and Effort\n  7. provider/a\n› 8. provider/b (current)\n  9. provider/c\n↓\nenter select · esc back",
		"Select Reasoning Effort\n  1. Low\n› 2. Medium (default)\n  3. High\nEnter to confirm · Esc to go back",
		"Select reasoning effort for model-a\n  1. Low\n› 2. High\nEnter to confirm · Esc to go back",
		"Only showing models from configured providers. Use /login to add providers.\n\n> \n\n→ ✓ model-a [provider]\n    model-b [other]\n  (1/30)\nEnter to select · ctrl+s to set as default · Esc to cancel\n────────────────────",
		"Thinking Level\nshift+tab cycles thinking levels in-session\n> \n\n    off    No reasoning\n→ ✓ high   Deep reasoning (~16k tokens)\n    max    Maximum reasoning\nEnter to select · ctrl+s to set as default · Esc to cancel",
	} {
		q := parseChatPicker(screen)
		if q == nil || q.Editor != "picker" || q.Selected < 0 || len(q.Options) < 2 || unshownScreen(screen) {
			t.Fatalf("unrecognized picker:\n%s\n%+v", screen, q)
		}
	}
	for _, screen := range []string{
		"Select model\n1. first\n2. second\nEnter to select · Esc to cancel",
		claudeModelPicker + "\n› Ask something\n? for shortcuts",
		"Do you want to proceed?\n› 1. Yes\n  2. No\nEnter to confirm · Esc to cancel",
	} {
		if parseChatPicker(screen) != nil {
			t.Fatalf("not a live model picker: %s", screen)
		}
	}
}

func TestChatPickerScrolledSelectionUsesSessionBinding(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	footer := "Enter to set as default · s to use this session only · Esc to cancel"
	first := "Select model\r\n  7. model-a\r\n❯ 8. model-b\r\n  9. model-c\r\n" + footer
	next := "Select model\r\n  8. model-b\r\n❯ 9. model-c\r\n  10. model-d\r\n" + footer
	conn.onWrite = func(data []byte) {
		switch string(data) {
		case "\x1b[B":
			conn.out <- []byte("\x1b[2J\x1b[H" + next)
		case "s":
			conn.out <- []byte("\x1b[2J\x1b[H> \r\n? for shortcuts")
		}
	}
	tt := newTester(t, a.view, 1100, 900)
	v := waitChat(t, a, id, tt, 1)
	conn.out <- []byte("\x1b[2J\x1b[H" + first)
	waitUI(t, tt, func() bool { return v.question != nil && v.question.Editor == "picker" })
	click(t, tt, "model-c")
	waitUI(t, tt, func() bool { return !v.sending && v.question == nil })
	if got := typedInput(conn); got != "\x1b[Bs" {
		t.Fatalf("scrolled selection %q", got)
	}
}

func TestChatSlashEnterExecutesAndTabCompletes(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	typeField(t, tt, T("Message"), "/mod")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	tt.Key(0, ui.KeyTab)
	publishFrame(tt)
	if v.draft != "/model " || typedInput(conn) != "" {
		t.Fatalf("Tab sent command: %q %q", v.draft, typedInput(conn))
	}
	v.draft = ""
	publishFrame(tt)
	typeField(t, tt, T("Message"), "/model")
	waitUI(t, tt, func() bool { return len(v.complete.items) > 0 })
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	if got := typedInput(conn); got != "\x1b[200~/model\x1b[201~\r" {
		t.Fatalf("Enter: %q", got)
	}
	if v.draft != "" {
		t.Fatalf("draft stayed: %q", v.draft)
	}
}

func TestChatModelAndEffortStayInChat(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	stage, selected := 0, 0
	var accepted []int
	redraw := func() {
		screen := "> \r\n? for shortcuts"
		if stage == 1 || stage == 2 {
			title, labels := "Select Model and Effort", []string{"model-a", "model-b"}
			if stage == 2 {
				title, labels = "Select Reasoning Effort", []string{"Low", "High"}
			}
			screen = title + "\r\n"
			for i, label := range labels {
				pointer := " "
				if i == selected {
					pointer = "›"
				}
				screen += fmt.Sprintf("%s %d. %s\r\n", pointer, i+1, label)
			}
			screen += "Enter to select · Esc to cancel"
		}
		conn.out <- []byte("\x1b[2J\x1b[H" + screen)
	}
	conn.onWrite = func(data []byte) {
		switch string(data) {
		case "\x1b[B":
			selected++
			redraw()
		case "\r":
			if stage > 0 {
				accepted = append(accepted, selected)
			}
			stage++
			selected = 0
			redraw()
		}
	}
	tt := newTester(t, a.view, 1100, 900)
	v := waitChat(t, a, id, tt, 1)
	v.draft, v.attachments = "keep my draft", []string{"keep.png"}
	click(t, tt, T("Choose model"))
	waitUI(t, tt, func() bool { return v.question != nil && v.question.Editor == "picker" })
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_MODEL")
	if v.terminal || v.draft != "keep my draft" || len(v.attachments) != 1 {
		t.Fatal("toolbar lost chat or draft")
	}
	click(t, tt, "model-b")
	waitUI(t, tt, func() bool {
		return v.question != nil && strings.Contains(v.question.Context, "Reasoning") && !v.sending
	})
	click(t, tt, "High")
	waitUI(t, tt, func() bool { return v.question == nil && !v.sending })
	if v.terminal || fmt.Sprint(accepted) != "[1 1]" {
		t.Fatalf("selections %v terminal=%v", accepted, v.terminal)
	}
	if strings.Contains(typedInput(conn), "keep.png") {
		t.Fatal("setting submitted attachment")
	}
}

func TestChatBranchChooserUsesConversationRepository(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	root := a.state.Projects[0].Root
	root, _ = filepath.EvalSymlinks(root)
	a.state.Projects[0].Root, a.state.Sessions[0].Cwd, a.terminals[0].Cwd = root, root, root
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-qm", "base"}, {"branch", "feature/chat"}} {
		if _, err := gitrepo.Run(a.ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	a.mainBranches = map[string]string{"p": "main"}
	a.root = t.TempDir() // the inspector may show an unrelated repository
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	click(t, tt, T("Choose branch"))
	waitUI(t, tt, func() bool { return !v.branches.loading })
	shotTo(t, tt, "CARREL_SCREENSHOT_CHAT_BRANCH")
	click(t, tt, Tf("Switch to branch %s", "feature/chat"))
	waitUI(t, tt, func() bool { return !v.branches.busy })
	if v.branches.err != "" || v.branches.open {
		t.Fatalf("switch failed: %+v", v.branches)
	}
	out, err := gitrepo.Run(a.ctx, root, "branch", "--show-current")
	if err != nil || strings.TrimSpace(out) != "feature/chat" || a.mainBranches["p"] != "feature/chat" {
		t.Fatalf("wrong repository or stale label: %q %v branches=%v form=%+v projects=%+v", out, err, a.mainBranches, v.branches, a.state.Projects)
	}
}
