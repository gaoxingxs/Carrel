package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestChatComposerPasteAndLocation(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	v.status = agents.ChatStatus{Model: "test-model", Effort: "high", Used: 40000, Capacity: 200000, HasUsage: true}
	a.state.Worktrees = []workspace.Worktree{{ProjectID: "p", Path: filepath.Join(v.cwd, "linked"), Branch: "feat/chat"}}
	v.cwd = a.state.Worktrees[0].Path
	a.git.Branch = "other-repository"
	a.root = filepath.Join(v.cwd, "extra-repo")
	typeField(t, tt, T("Message"), "Inspect this image")
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, []byte("\x89PNG")))))
	tt.Key(appMod, ui.KeyV)
	waitUI(t, tt, func() bool { return v.pasting == 0 && len(v.attachments) == 1 })
	path := v.attachments[0]
	if data, err := os.ReadFile(path); err != nil || string(data) != "\x89PNG" {
		t.Fatal("image missing", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	if v.draft != "Inspect this image" {
		t.Fatal("paste changed text", v.draft)
	}
	if label, _ := v.contextLabel(); label != "20%" {
		t.Fatal("context percentage", label)
	}
	for _, label := range []string{"test-model · " + Tf("Thinking: %s", "high"), T("Context usage"), "feat/chat", filepath.Base(path)} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing composer content %q", label)
		}
	}
	click(t, tt, T("Terminal"))
	click(t, tt, T("Chat"))
	if len(v.attachments) != 1 {
		t.Fatal("switch lost attachment")
	}
	click(t, tt, Tf("Remove attachment %s", filepath.Base(path)))
	if len(v.attachments) != 0 || v.draft != "Inspect this image" {
		t.Fatal("remove changed draft")
	}
	typeField(t, tt, T("Message"), "")
	tt.SetClipboard(" ordinary paste")
	tt.Key(appMod, ui.KeyV)
	if !strings.Contains(v.draft, "ordinary paste") {
		t.Fatal("text paste stopped working", v.draft)
	}
	conn.mu.Lock()
	n := conn.typed.Len()
	conn.mu.Unlock()
	if n != 0 {
		t.Fatal("pasting submitted input")
	}
}

func TestChatSendWaitsForReceiptAndCancelsAfterPaste(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	// No transcript acknowledgement: the draft must stay visible throughout.
	conn.onWrite = nil
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "keep until accepted"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return strings.HasSuffix(conn.typed.String(), "\x1b[201~")
	})
	if v.draft == "" || !v.sending {
		t.Fatal("draft cleared before receipt")
	}
	// An external input interrupts before delayed Enter. It must not submit
	// into a changed question, a new process, or a disconnected terminal.
	a.live[id].lastInput = time.Now().Add(time.Millisecond)
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if strings.HasSuffix(got, "\r") || v.draft == "" || v.inputErr == "" {
		t.Fatalf("input=%q draft=%q err=%q", got, v.draft, v.inputErr)
	}
	// The pasted text is no longer known to be the CLI's input.
	if a.sendChat(id, v, v.draft) {
		t.Fatal("uncertain send allowed duplicate")
	}
}

func TestChatSendUnconfirmedLocksChat(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	conn.onWrite = nil
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "entered without a receipt"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	deadline := time.Now().Add(15 * time.Second)
	for v.sending && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(50 * time.Millisecond)
	}
	if v.sending || !v.inputPending || v.inputErr == "" || v.draft == "" || v.paste != nil {
		t.Fatalf("sending=%v pending=%v err=%q draft=%q", v.sending, v.inputPending, v.inputErr, v.draft)
	}
	if a.sendChat(id, v, v.draft) {
		t.Fatal("unconfirmed send allowed duplicate")
	}
}

func typedInput(conn *echoConn) string {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return conn.typed.String()
}

func TestChatSendNumberedListWhileHidden(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	// The CLI records the message a moment after Enter.
	record := conn.onWrite
	conn.onWrite = func(data []byte) {
		if string(data) == "\r" {
			go func() { time.Sleep(400 * time.Millisecond); record(data) }()
			return
		}
		record(data)
	}
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	// Once pasted, the list sits in the CLI's input box and looks like a menu.
	v.draft = "Please do:\n1. Fix X\n2. Add tests"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	// Hiding the pane stops indexing; the receipt is read by the sender.
	a.usage.Open = true
	waitUI(t, tt, func() bool { return !v.sending })
	if !strings.HasSuffix(typedInput(conn), "\r") || v.draft != "" || v.inputErr != "" || v.inputPending {
		t.Fatalf("input=%q draft=%q err=%q pending=%v", typedInput(conn), v.draft, v.inputErr, v.inputPending)
	}
}

func TestChatSendFirstMessageCreatesTranscript(t *testing.T) {
	a, id, _ := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	if err := os.Remove(v.path); err != nil {
		t.Fatal(err)
	}
	v.draft = "first message"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return !v.sending })
	if v.draft != "" || v.inputErr != "" {
		t.Fatalf("draft=%q err=%q", v.draft, v.inputErr)
	}
}

func TestChatSendWhileScreenRedraws(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	// A working CLI's spinner never leaves the screen quiet for 250 ms.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(40 * time.Millisecond):
			}
			select {
			case conn.out <- []byte("\x1b[s\x1b[1;60H" + string(`|/-\`[i%4]) + "\x1b[u"):
			case <-stop:
				return
			}
		}
	}()
	v.draft = "follow-up while working"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return !v.sending })
	if v.draft != "" || v.inputPending {
		t.Fatalf("draft=%q err=%q", v.draft, v.inputErr)
	}
}

func TestChatSendTerminalTakeoverAndRebuiltView(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "taken over"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\x1b[201~") })
	click(t, tt, T("Terminal"))
	waitUI(t, tt, func() bool { return !v.sending })
	if v.inputPending || v.paste == nil || v.draft != "taken over" || strings.HasSuffix(typedInput(conn), "\r") {
		t.Fatalf("terminal takeover: pending=%v err=%q draft=%q", v.inputPending, v.inputErr, v.draft)
	}
	click(t, tt, T("Chat"))
	if !a.canChatSend(id, v) {
		t.Fatal("chat stayed locked after terminal takeover")
	}
	// Retry submits the text already in the CLI's input box.
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("retry refused")
	}
	waitUI(t, tt, func() bool { return !v.sending })
	if got := typedInput(conn); got != "\x1b[200~taken over\x1b[201~\r" || v.draft != "" || v.inputErr != "" {
		t.Fatalf("retry=%q draft=%q err=%q", got, v.draft, v.inputErr)
	}

	// The transcript path changes while a send waits for its receipt.
	v.draft = "carried over"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	next := filepath.Join(t.TempDir(), "next.jsonl")
	if err := os.WriteFile(next, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.state.Sessions[0].SourcePath = next
	nv := a.chatFor(id)
	if nv == v || !nv.sending || nv.draft != "carried over" {
		t.Fatal("rebuilt view lost the send in progress")
	}
	waitUI(t, tt, func() bool { return !nv.sending })
	if nv.draft != "" || nv.inputErr != "" || nv.inputPending {
		t.Fatalf("draft=%q err=%q pending=%v", nv.draft, nv.inputErr, nv.inputPending)
	}
}

func TestChatAttachmentOnlySend(t *testing.T) {
	a, id, conn := chatFixture(t, 1)
	tt := ui.NewTester(a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	path := filepath.Join(t.TempDir(), "image with spaces.png")
	if err := os.WriteFile(path, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	v.attachFiles([]string{path})
	tt.Frame()
	click(t, tt, T("Send message"))
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	input := conn.typed.String()
	conn.mu.Unlock()
	if !strings.Contains(input, "Attached file: "+quoteArg(path)) || len(v.attachments) != 0 || v.inputErr != "" {
		t.Fatalf("input=%q attachments=%v error=%s", input, v.attachments, v.inputErr)
	}
}
