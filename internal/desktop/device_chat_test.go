package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

type deviceChatTestHost struct {
	*deviceTestHost
	path     string
	mu       sync.Mutex
	messages []string
	question *remote.Question
	answers  int
	gate     chan struct{}
}

func (h *deviceChatTestHost) Transcript(string) (string, string) { return "Claude Code", h.path }
func (h *deviceChatTestHost) Conversation(_ context.Context, id string) (remote.ConversationSource, error) {
	return remote.ConversationSource{Agent: "Claude Code", Path: h.path, Running: id == "s-0000"}, nil
}
func (h *deviceChatTestHost) History(context.Context, string) ([]byte, int, int, error) {
	return nil, 80, 24, nil
}
func (h *deviceChatTestHost) Message(ctx context.Context, id, text string, allowed func() bool) error {
	return h.MessageRun(ctx, id, "run", text, allowed)
}
func (h *deviceChatTestHost) MessageRun(ctx context.Context, id, run, text string, allowed func() bool) error {
	if !allowed() || run != "run" {
		return errors.New("wrong process")
	}
	h.mu.Lock()
	h.messages = append(h.messages, id+":"+text)
	gate := h.gate
	h.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return nil
}
func (h *deviceChatTestHost) Question(context.Context, string, string) (*remote.Question, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.question, nil
}
func (h *deviceChatTestHost) AnswerQuestion(ctx context.Context, id, run, state string, answer remote.QuestionAnswer, allowed func() bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !allowed() || run != "run" || h.question == nil || state != h.question.State {
		return errors.New("stale question")
	}
	h.answers++
	h.question = nil
	return nil
}

func chatDeviceServer(t *testing.T, name string) (*remote.Server, *deviceChatTestHost) {
	t.Helper()
	s, base := testDeviceServer(t, name, 2)
	path := filepath.Join(t.TempDir(), "conversation.jsonl")
	data, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]string{{"type": "text", "text": name + " remote response\n\n[remote-file](/not-local/secret.txt)\n\n![remote-image](/not-local/image.png)"}}}})
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range base.entries {
		if base.entries[i].Kind == "session" {
			base.entries[i].Agent = "Claude Code"
			base.entries[i].Chat = true
			if base.entries[i].ID == "s-0000" {
				base.entries[i].State = "running"
				base.entries[i].RunID = "run"
			}
		}
	}
	h := &deviceChatTestHost{deviceTestHost: base, path: path}
	s.SetHost(h)
	return s, h
}

func openDeviceChat(t *testing.T, a *App, tt *ui.Tester, name string) *deviceConversation {
	t.Helper()
	click(t, tt, name+" session 0000")
	waitUI(t, tt, func() bool {
		chat := a.deviceView().conversation()
		return chat != nil && !chat.loading && len(chat.entries) > 0
	})
	return a.deviceView().conversation()
}

func TestDeviceChatDraftsReceiptsAndIsolation(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1100, 780)
	s1, h1 := chatDeviceServer(t, "Alpha")
	s2, _ := chatDeviceServer(t, "Beta")
	id1 := pairDeviceUI(t, a, tt, s1)
	chat := openDeviceChat(t, a, tt, "Alpha")
	if !tt.HasText("Alpha remote response") {
		t.Fatal("remote body missing")
	}
	if chat.md.LoadImage == nil {
		t.Fatal("image source can fall through to local files")
	}
	image, err := chat.md.LoadImage("C:/private.png")
	if image != nil || err == nil {
		t.Fatal("remote image opened a local path")
	}
	chat.md.OnLink("C:/private.go")
	if len(a.docs) != 0 || a.preview != nil || len(a.fileTabs) != 0 {
		t.Fatal("remote path entered local editor")
	}
	typeField(t, tt, T("Message remote session"), "Draft Alpha")
	id2 := pairDeviceUI(t, a, tt, s2)
	b := openDeviceChat(t, a, tt, "Beta")
	if b.draft != "" || len(chat.entries) != 0 {
		t.Fatal("draft crossed hosts or inactive body retained")
	}
	b.draft = "Draft Beta"
	selectDeviceUI(t, tt, "Alpha")
	waitUI(t, tt, func() bool { return a.deviceView().state == remote.ConnectionOnline && len(chat.entries) > 0 })
	if a.devices.views[id1].conversation().draft != "Draft Alpha" || a.devices.views[id2].conversation().draft != "Draft Beta" {
		t.Fatal("drafts not isolated")
	}
	// Accepted delivery completes after its connection disappears. Reopening
	// queries the receipt; it never submits the message a second time.
	h1.mu.Lock()
	gate := make(chan struct{})
	h1.gate = gate
	h1.mu.Unlock()
	if !a.sendDeviceMessage(a.deviceView(), chat) || a.sendDeviceMessage(a.deviceView(), chat) {
		t.Fatal("send or duplicate guard failed")
	}
	waitUI(t, tt, func() bool { h1.mu.Lock(); defer h1.mu.Unlock(); return len(h1.messages) == 1 })
	selectDeviceUI(t, tt, "Beta")
	close(gate)
	selectDeviceUI(t, tt, "Alpha")
	waitUI(t, tt, func() bool { return chat.receipt != nil && chat.receipt.state == "sent" })
	h1.mu.Lock()
	sent := append([]string(nil), h1.messages...)
	h1.mu.Unlock()
	if len(sent) != 1 || sent[0] != "s-0000:Draft Alpha" || chat.draft != "" {
		t.Fatalf("receipt replay/draft: %v %q", sent, chat.draft)
	}
	click(t, tt, "Alpha session 0001")
	waitUI(t, tt, func() bool { c := a.deviceView().conversation(); return c != nil && c.snapshot && len(c.entries) > 0 })
	if !tt.HasText(T("Conversation history")) {
		t.Fatal("history not distinguished")
	}
	if _, ok := tt.Find(T("Message remote session")); ok {
		t.Fatal("stopped history has input")
	}
}

func TestDeviceChatQuestionAndReadOnly(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1100, 800)
	s, h := chatDeviceServer(t, "Office")
	h.question = remote.ParseQuestion(chatChoice)
	pairDeviceUI(t, a, tt, s)
	chat := openDeviceChat(t, a, tt, "Office")
	waitUI(t, tt, func() bool { return chat.question.question != nil })
	chat.draft = "Keep this draft"
	old := chat.question.question
	h.mu.Lock()
	h.question = remote.ParseQuestion(strings.ReplaceAll(chatChoice, "implementation", "approach"))
	h.mu.Unlock()
	a.answerDeviceQuestion(a.deviceView(), chat, remote.QuestionAnswer{Choice: 1})
	waitUI(t, tt, func() bool { return !chat.question.sending && chat.question.questionErr != "" })
	h.mu.Lock()
	answers := h.answers
	h.mu.Unlock()
	if answers != 0 {
		t.Fatal("stale answer accepted")
	}
	waitUI(t, tt, func() bool { return chat.question.question != nil && chat.question.question.State != old.State })
	click(t, tt, "Build a new transport")
	waitUI(t, tt, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.answers == 1 })
	if chat.draft != "Keep this draft" {
		t.Fatal("answer replaced message draft")
	}
	if err := s.SetRole(s.Devices()[0].ID, remote.RoleWatch); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return a.deviceView().role == remote.RoleWatch })
	if a.sendDeviceMessage(a.deviceView(), chat) {
		t.Fatal("read-only sent")
	}
}

func TestDeviceChatRejectsLateSubscriptionAndBoundsContent(t *testing.T) {
	ui.TakeTurn(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chat := &deviceConversation{id: "same", wireID: "same", token: "new", ctx: ctx, generation: 2}
	v := &deviceView{generation: 2, chatID: "same", chats: map[string]*deviceConversation{"same": chat}, capabilities: []string{remote.CapabilityChatStream}}
	a := testApp(t)
	msg := func(token string, entries []agents.Entry) []byte {
		b, _ := json.Marshal(map[string]any{"t": "chat", "id": "same", "token": token, "entries": entries})
		return b
	}
	a.deviceChatMessage(v, msg("old", []agents.Entry{{Text: "wrong"}}))
	if len(chat.entries) != 0 {
		t.Fatal("same ID old subscription accepted")
	}
	entries := make([]agents.Entry, 500)
	for i := range entries {
		entries[i] = agents.Entry{Text: strings.Repeat("a", 16000), Kind: "agent"}
	}
	a.deviceChatMessage(v, msg("new", entries))
	if chat.bytes > 2<<20 || len(chat.entries) > 300 || len(chat.entries) == 0 {
		t.Fatal("chat cache unbounded or lost all content")
	}
	for _, q := range []*remote.Question{{Options: []remote.Option{{Key: "x"}}}, {Options: []remote.Option{{Key: "x"}}, Checked: []bool{false}, Custom: []bool{false}, Selected: 4}} {
		if validDeviceQuestion(q) {
			t.Fatal("malformed question accepted")
		}
	}
}

func TestDeviceChatQuestionNavigationAndReopening(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	q := remote.ParseQuestion(chatChoice)
	chat := &deviceConversation{id: "same", run: "run", token: "view", questionToken: "answer", ctx: ctx, generation: 1}
	chat.question.question, chat.question.sending = q, true
	chat.question.questionNavigationState = q.State
	v := &deviceView{generation: 1, chatID: "same", chats: map[string]*deviceConversation{"same": chat}}
	deliver := func(message any) {
		b, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		a.deviceChatMessage(v, b)
	}
	deliver(map[string]any{"t": "question-result", "id": "same", "runId": "run", "token": "answer"})
	if chat.question.sending || chat.question.questionSent != q.FP {
		t.Fatal("answer result was not applied")
	}
	// Moving a picker can keep its semantic fingerprint while changing its
	// observed cursor. The next option must immediately become answerable.
	next := *q
	next.State = "next-cursor"
	deliver(map[string]any{"t": "question", "id": "same", "runId": "run", "token": "view", "question": next})
	if chat.question.questionSent != "" {
		t.Fatal("navigation left the next option disabled")
	}
	v.stopConversation(false)
	v.chatID, chat.generation = "same", 1
	chat.question.question = &next
	deliver(map[string]any{"t": "question-result", "id": "same", "runId": "run", "token": "answer", "error": "old answer"})
	if chat.question.questionErr != "" {
		t.Fatal("late answer result changed a reopened view")
	}
}

func TestPhoneQuestionRunAndQueuedRevocation(t *testing.T) {
	ui.TakeTurn(t)
	for _, change := range []string{"valid", "stale", "run", "revoked"} {
		t.Run(change, func(t *testing.T) {
			a, tid, conn := chatFixture(t, 1)
			a.live[tid].RunID = "run"
			tt := newTester(t, a.view, 1100, 800)
			v := waitChat(t, a, tid, tt, 1)
			v.terminal = true
			term := a.live[tid].Term
			term.Feed([]byte("\x1b[2J\x1b[H" + chatChoice))
			q := remote.ParseQuestion(term.Text())
			state, run := q.State, "run"
			if change == "stale" {
				state = "old"
			}
			if change == "run" {
				run = "previous"
			}
			allowed := change != "revoked"
			result := make(chan error, 1)
			go func() {
				result <- (phoneHost{a}).AnswerQuestion(context.Background(), "session", run, state, remote.QuestionAnswer{Choice: 1}, func() bool { return allowed })
			}()
			var err error
			finished := false
			waitUI(t, tt, func() bool {
				select {
				case err = <-result:
					finished = true
				default:
				}
				return finished
			})
			conn.mu.Lock()
			typed := conn.typed.String()
			conn.mu.Unlock()
			if change == "valid" {
				if err != nil || typed != "\x1b[B\r" {
					t.Fatalf("answer=%q err=%v", typed, err)
				}
			} else if err == nil || typed != "" {
				t.Fatalf("%s reached process %q %v", change, typed, err)
			}
		})
	}
}

func TestDeviceChatRendererScreenshot(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_DEVICE_SHOTS") == "" {
		t.Skip("optional rendered artifact")
	}
	a := testApp(t)
	a.state.SidebarWidth = 240
	tt := newTester(t, a.view, 1100, 800)
	s, h := chatDeviceServer(t, "Office")
	h.question = remote.ParseQuestion(chatMulti)
	pairDeviceUI(t, a, tt, s)
	chat := openDeviceChat(t, a, tt, "Office")
	waitUI(t, tt, func() bool { return chat.question.question != nil })
	for _, theme := range []string{"light", "dark"} {
		a.state.Theme = theme
		publishFrame(tt)
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(os.Getenv("CARREL_DEVICE_SHOTS"), fmt.Sprintf("remote-chat-%s.png", theme)))
	}
}
