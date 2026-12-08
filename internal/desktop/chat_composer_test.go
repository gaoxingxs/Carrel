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
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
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
	for _, label := range []string{"test-model", T("High"), T("Context usage"), "feat/chat", filepath.Base(path)} {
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

// outgoing is the one message on its way, failing the test otherwise.
func outgoing(t *testing.T, v *chatView) *chatOutgoing {
	t.Helper()
	if len(v.outbox) != 1 {
		t.Fatalf("outbox has %d messages", len(v.outbox))
	}
	return v.outbox[0]
}

func TestChatSendFreesComposerAndStopsOnTerminalInput(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	conn.onWrite = nil
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	v.draft = "free the composer"
	if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	// The composer is free at once; the message shows as on its way.
	o := outgoing(t, v)
	if v.draft != "" || o.state != outSending || o.draft != "free the composer" {
		t.Fatalf("draft=%q state=%v", v.draft, o.state)
	}
	publishFrame(tt)
	if _, ok := tt.Find(T("Sending…")); !ok {
		t.Fatal("no sending state shown")
	}
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\x1b[201~") })
	// An external input interrupts before delayed Enter. It must not submit
	// into a changed question, a new process, or a disconnected terminal.
	a.live[id].lastInput = time.Now().Add(time.Millisecond)
	waitUI(t, tt, func() bool { return !v.sending })
	if strings.HasSuffix(typedInput(conn), "\r") || o.state != outFailed || o.err == "" || v.paste != nil {
		t.Fatalf("input=%q state=%v err=%q", typedInput(conn), o.state, o.err)
	}
	// A later message waits behind the failed one rather than pasting into
	// the CLI's input on top of it.
	typed := typedInput(conn)
	if !a.sendChat(id, v, "next message") {
		t.Fatal("composer locked after a failure")
	}
	for range 5 {
		publishFrame(tt)
	}
	if len(v.outbox) != 2 || v.outbox[1].state != outWaiting || typedInput(conn) != typed {
		t.Fatalf("queued message went ahead: %q", typedInput(conn))
	}
	// Edit returns the failed message to the composer.
	a.editChat(v, o)
	if v.draft != "free the composer" || len(v.outbox) != 1 {
		t.Fatalf("edit draft=%q outbox=%d", v.draft, len(v.outbox))
	}
}

func TestChatSendUnconfirmedDoesNotLock(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	conn.onWrite = nil
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	if !a.sendChat(id, v, "entered without a receipt") {
		t.Fatal("send refused")
	}
	o := outgoing(t, v)
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	waitUI(t, tt, func() bool { return !v.sending })
	if !a.canChatSend(id, v) {
		t.Fatal("chat locked while the receipt is awaited")
	}
	deadline := time.Now().Add(15 * time.Second)
	for o.state == outEntered && time.Now().Before(deadline) {
		publishFrame(tt)
		time.Sleep(50 * time.Millisecond)
	}
	if o.state != outUnconfirmed || v.paste != nil || !a.canChatSend(id, v) {
		t.Fatalf("state=%v", o.state)
	}
	publishFrame(tt)
	if _, ok := tt.Find(T("Not confirmed by the CLI")); !ok {
		t.Fatal("unconfirmed state not shown")
	}
}

func typedInput(conn *echoConn) string {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return conn.typed.String()
}

// waitRecorded waits until the message is recorded or in the conversation.
func waitRecorded(t *testing.T, tt *ui.Tester, v *chatView) {
	t.Helper()
	waitUI(t, tt, func() bool {
		return len(v.outbox) == 0 || v.outbox[0].state == outRecorded
	})
}

func TestChatSendNumberedListWhileHidden(t *testing.T) {
	ui.TakeTurn(t)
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
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	// Once pasted, the list sits in the CLI's input box and looks like a menu.
	if !a.sendChat(id, v, "Please do:\n1. Fix X\n2. Add tests") {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	// Line breaks go as CR inside the paste, as a terminal's paste sends.
	if got := typedInput(conn); got != "\x1b[200~Please do:\r1. Fix X\r2. Add tests\x1b[201~\r" {
		t.Fatalf("input=%q", got)
	}
	// Hiding the pane stops indexing; the receipt is read by the sender.
	a.usage.Open = true
	waitRecorded(t, tt, v)
	if v.inputErr != "" {
		t.Fatalf("err=%q", v.inputErr)
	}
}

func TestChatSendFirstMessageCreatesTranscript(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	if err := os.Remove(v.path); err != nil {
		t.Fatal(err)
	}
	if !a.sendChat(id, v, "first message") {
		t.Fatal("send refused")
	}
	waitRecorded(t, tt, v)
	if v.inputErr != "" {
		t.Fatalf("err=%q", v.inputErr)
	}
}

func TestChatSendWhileScreenRedraws(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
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
	if !a.sendChat(id, v, "follow-up while working") {
		t.Fatal("send refused")
	}
	waitRecorded(t, tt, v)
}

func TestChatSendQueuesInOrder(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	for _, m := range []string{"first", "second"} {
		if !a.sendChat(id, v, m) {
			t.Fatal("send refused")
		}
	}
	if len(v.outbox) != 2 || v.outbox[1].state != outWaiting {
		t.Fatal("second message did not wait its turn")
	}
	waitUI(t, tt, func() bool { return strings.Count(typedInput(conn), "\r") == 2 })
	if got := typedInput(conn); got != "\x1b[200~first\x1b[201~\r\x1b[200~second\x1b[201~\r" {
		t.Fatalf("input=%q", got)
	}
	// Each leaves once the conversation shows it.
	waitUI(t, tt, func() bool { return len(v.outbox) == 0 && len(v.users) == 3 })
}

func TestChatSendTerminalTakeoverAndRebuiltView(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	if !a.sendChat(id, v, "taken over") {
		t.Fatal("send refused")
	}
	o := outgoing(t, v)
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\x1b[201~") })
	click(t, tt, T("Terminal"))
	waitUI(t, tt, func() bool { return !v.sending })
	if o.state != outFailed || v.paste == nil || strings.HasSuffix(typedInput(conn), "\r") {
		t.Fatalf("terminal takeover: state=%v err=%q", o.state, o.err)
	}
	click(t, tt, T("Chat"))
	if !a.canChatSend(id, v) {
		t.Fatal("chat stayed locked after terminal takeover")
	}
	// Retry submits the text already in the CLI's input box.
	click(t, tt, T("Retry"))
	waitUI(t, tt, func() bool { return strings.HasSuffix(typedInput(conn), "\r") })
	if got := typedInput(conn); got != "\x1b[200~taken over\x1b[201~\r" || v.inputErr != "" {
		t.Fatalf("retry=%q err=%q", got, v.inputErr)
	}
	waitUI(t, tt, func() bool { return len(v.outbox) == 0 })

	// The transcript path changes while a send is on its way.
	if !a.sendChat(id, v, "carried over") {
		t.Fatal("send refused")
	}
	next := filepath.Join(t.TempDir(), "next.jsonl")
	if err := os.WriteFile(next, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.state.Sessions[0].SourcePath = next
	nv := a.chatFor(id)
	if nv == v || !nv.sending || len(nv.outbox) != 1 {
		t.Fatal("rebuilt view lost the send in progress")
	}
	waitRecorded(t, tt, nv)
	if nv.inputErr != "" {
		t.Fatalf("err=%q", nv.inputErr)
	}
}

func TestChatAttachmentOnlySend(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	path := filepath.Join(t.TempDir(), "image with spaces.png")
	if err := os.WriteFile(path, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	v.attachFiles([]string{path})
	publishFrame(tt)
	click(t, tt, T("Send message"))
	waitUI(t, tt, func() bool { return !v.sending })
	conn.mu.Lock()
	input := conn.typed.String()
	conn.mu.Unlock()
	if !strings.Contains(input, "Attached file: "+quoteArg(path)) || len(v.attachments) != 0 || v.inputErr != "" {
		t.Fatalf("input=%q attachments=%v error=%s", input, v.attachments, v.inputErr)
	}
}
