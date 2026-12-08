package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/hc"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func chatFixture(t testing.TB, n int) (*App, string, *echoConn) {
	t.Helper()
	a := testApp(t)
	p := workspace.Project{ID: "p", Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	path := filepath.Join(t.TempDir(), "conversation.jsonl")
	var data strings.Builder
	for i := range n {
		for _, m := range []map[string]any{
			{"type": "user", "uuid": fmt.Sprintf("u%d", i), "timestamp": "2026-11-17T05:10:00Z", "message": map[string]any{"content": fmt.Sprintf("Question %d: preserve the CLI and improve navigation", i+1)}},
			{"type": "assistant", "uuid": fmt.Sprintf("a%d", i), "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "The conversation stays in the same CLI session.\n\n- Read messages incrementally\n- Keep your scroll position\n\n```go\nlist.ScrollTo(message, ui.Start)\n```\n\n**Navigation is ready.**"}}}},
		} {
			b, _ := json.Marshal(m)
			data.Write(b)
			data.WriteByte('\n')
		}
	}
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	s := workspace.Session{ID: "session", ProjectID: p.ID, Agent: "Claude Code", Name: "Conversation navigation", SourcePath: path, Cwd: p.Root}
	a.state.Sessions = []workspace.Session{s}
	s.ID = "terminal"
	a.terminals = []workspace.Session{s}
	a.state.ActiveSession = s.ID
	conn := &echoConn{out: make(chan []byte, 16), done: make(chan struct{})}
	var pending strings.Builder
	conn.onWrite = func(data []byte) {
		pending.Write(data)
		if string(data) != "\r" {
			return
		}
		message := strings.TrimSuffix(strings.TrimPrefix(pending.String(), "\x1b[200~"), "\x1b[201~\r")
		pending.Reset()
		b, _ := json.Marshal(map[string]any{"type": "user", "uuid": fmt.Sprintf("sent-%d", time.Now().UnixNano()), "message": map[string]string{"content": message}})
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = f.Write(append(b, '\n'))
			_ = f.Close()
		}
	}
	term, err := terminal.New(terminal.Options{Conn: conn, NoBlink: true, Theme: terminalTheme()})
	if err != nil {
		t.Fatal(err)
	}
	a.live[s.ID] = &liveSession{Term: term, Running: true, SessionID: "session", Detected: agentproc.Agent{PID: 987654, Name: "Claude Code"}}
	a.chatInputCheck = func(agentproc.Agent) bool { return true }
	return a, s.ID, conn
}

func waitChat(t *testing.T, a *App, id string, tt *ui.Tester, n int) *chatView {
	t.Helper()
	waitUI(t, tt, func() bool { v := a.chats[id]; return v != nil && len(v.users) == n && len(v.bodies) > 0 })
	for range 4 {
		tt.Frame()
	}
	tt.Advance(time.Second)
	return a.chats[id]
}

func TestChatAnchorsSwitchAndFollow(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 80)
	term := a.live[id].Term
	tt := newTester(t, a.view, 1440, 900)
	v := waitChat(t, a, id, tt, 80)
	if !v.list.AtEnd() {
		t.Fatal("chat did not open at latest")
	}
	// The rail marks each question; hovering it opens their first lines.
	mark, ok := tt.Find(chatAnchorLabel(v, 79))
	if !ok {
		t.Fatal("the rail does not mark the last question")
	}
	if _, ok := tt.Find(T("Search your messages…")); ok {
		t.Fatal("the rail's list is open before the pointer comes")
	}
	tt.MoveTo(ui.Point{X: mark.X + mark.W/2, Y: mark.Y + mark.H/2})
	tt.Advance(300 * time.Millisecond)
	publishFrame(tt)
	tt.Advance(time.Second)
	// Pointing at another mark selects its line in the list, no click.
	tt.MoveTo(ui.Point{X: mark.X + mark.W/2, Y: mark.Y + mark.H/2 - 3*railStep})
	publishFrame(tt)
	tt.Advance(time.Second)
	rowAt := func(k int) color.RGBA {
		r, ok := tt.Find(chatAnchorLabel(v, k))
		if !ok || r.W < 100 {
			t.Fatalf("no line %d in the rail's list: %+v", k, r)
		}
		return tt.Image().RGBAAt(int(r.X+4), int(r.Y+r.H/2))
	}
	if ground := rowAt(73); rowAt(76) == ground || rowAt(79) != ground {
		t.Fatalf("the list did not follow the pointer: ground %v, pointed %v, read %v", ground, rowAt(76), rowAt(79))
	}
	saveShot(t, tt, "chat-rail.png")
	click(t, tt, T("User messages"))
	typeField(t, tt, T("Search messages"), "Question 12:")
	waitUI(t, tt, func() bool {
		return !v.find.search.busy && len(v.find.search.result.Hits) == 1 && v.find.focusHit != nil
	})
	click(t, tt, T("Close messages"))
	publishFrame(tt)
	first, last := v.list.Visible()
	if first > v.users[11] || last < v.users[11] {
		t.Fatal("anchor not visible", first, last)
	}
	if v.list.AtEnd() {
		t.Fatal("anchor kept following end")
	}
	if v.currentUser() != 11 {
		t.Fatal("navigation did not track selected question", v.currentUser())
	}
	before := first
	v.append([]agents.ChatRef{{ID: "new", Kind: "agent", Preview: "New reply"}})
	v.cache("new", "New reply", false)
	publishFrame(tt)
	first, _ = v.list.Visible()
	if first != before {
		t.Fatal("new reply moved reading position", before, first)
	}
	terminalButton, terminalOK := tt.Find(T("Terminal"))
	chatButton, chatOK := tt.Find(T("Chat"))
	if !terminalOK || !chatOK {
		t.Fatal("view switch missing")
	}
	checkSwitchBounds := func() {
		t.Helper()
		nextTerminal, terminalOK := tt.Find(T("Terminal"))
		nextChat, chatOK := tt.Find(T("Chat"))
		if !terminalOK || !chatOK || nextTerminal != terminalButton || nextChat != chatButton {
			t.Fatalf("view switch moved or resized: terminal=%+v -> %+v chat=%+v -> %+v", terminalButton, nextTerminal, chatButton, nextChat)
		}
	}
	click(t, tt, T("Terminal"))
	if a.live[id].Term != term || !v.terminal {
		t.Fatal("switch changed terminal")
	}
	term.Feed([]byte("\x1b[1m● Claude Code\x1b[0m  reading internal/desktop/chat_ui.go\r\n"))
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(time.Second)
	saveShot(t, tt, "terminal-switch.png")
	checkSwitchBounds()
	click(t, tt, T("Chat"))
	if a.live[id].Term != term || v.terminal {
		t.Fatal("switch changed CLI")
	}
	click(t, tt, T("Jump to latest"))
	tt.Advance(time.Second)
	checkSwitchBounds()
	if !v.list.AtEnd() {
		t.Fatal("latest did not resume following")
	}
	if v.currentUser() != 79 {
		t.Fatal("latest counter does not show last question")
	}
}

func TestChatPausesWhileUsageIsOpen(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 2)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 2)
	v.draft = "Keep my conversation draft"
	v.jumpUser(0)
	highlight := v.highlight
	// Avoid scanning real logs; this check concerns the panel lifecycle.
	a.usage.Open = true
	publishFrame(tt)
	if v.active || len(v.bodies) != 0 {
		t.Fatal("hidden chat kept polling or cached bodies")
	}
	tt.Key(appMod, ui.KeyF)
	if v.outline {
		t.Fatal("hidden chat captured the search shortcut")
	}
	a.hideUsage()
	waitUI(t, tt, func() bool { return v.active && len(v.bodies) > 0 })
	if v.draft != "Keep my conversation draft" || v.highlight != highlight {
		t.Fatal("switching usage lost chat state")
	}
}

func TestChatSendAndStaleProcess(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	// A second message waits for the first to be entered.
	if !a.sendChat(id, v, "中文第一行\nsecond line") || !a.sendChat(id, v, "queued") || v.outbox[1].state != outWaiting {
		t.Fatal("send not serialized")
	}
	waitUI(t, tt, func() bool { return strings.Count(typedInput(conn), "\r") >= 3 })
	if got := typedInput(conn); got != "\x1b[200~中文第一行\rsecond line\x1b[201~\r\x1b[200~queued\x1b[201~\r" || v.draft != "" {
		t.Fatalf("send=%q draft=%q", got, v.draft)
	}
	waitUI(t, tt, func() bool { return len(v.outbox) == 0 })
	a.chatInputCheck = func(agentproc.Agent) bool { return false }
	a.sendChat(id, v, "keep this draft")
	waitUI(t, tt, func() bool { return !v.sending })
	if o := v.outbox[0]; o.state != outFailed || o.err == "" {
		t.Fatal("rejected send not shown as failed")
	}
	if strings.Contains(typedInput(conn), "keep this") {
		t.Fatal("typed into stale process")
	}
	a.live[id].Status = agentStatus{State: "blocked"}
	if a.sendChat(id, v, "unsafe") {
		t.Fatal("typed into approval")
	}
	// A bell or a finished turn does not lock the composer.
	a.live[id].Status = agentStatus{State: stateAttention, Seen: true}
	if !a.canChatSend(id, v) {
		t.Fatal("attention locked the composer")
	}
}

func TestChatVirtualRowsAndToolResult(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 0)
	v := a.chatFor(id)
	if v.cancel != nil {
		v.cancel()
	}
	v.loading = false
	for i := range 10000 {
		r := agents.ChatRef{ID: fmt.Sprint(i), Kind: "user", Preview: fmt.Sprintf("Message %d", i)}
		v.append([]agents.ChatRef{r})
	}
	v.append([]agents.ChatRef{{ID: "call", Kind: "tool", Tool: "Bash", CallID: "call-1", Preview: "go test ./..."}, {ID: "result", Kind: "result", CallID: "call-1", Preview: "ok"}})
	if len(v.refs) != 10001 || v.results["call-1"].ID != "result" {
		t.Fatal("tool association")
	}
	tt := newTester(t, a.view, 1200, 800)
	for range 3 {
		publishFrame(tt)
	}
	first, last := v.list.Visible()
	if last-first > 30 || len(v.pending) > 35 {
		t.Fatal("rendered entire history", first, last, len(v.pending))
	}
	v.cache("call", "go test ./...", false)
	v.cache("result", "All tests passed", false)
	click(t, tt, toolLabel(v.refs[10000]))
	tt.Advance(time.Second)
	// The output stays folded under its line until opened.
	if _, ok := tt.Find("All tests passed"); ok {
		t.Fatal("tool output open before asked")
	}
	click(t, tt, T("Output"))
	tt.Advance(time.Second)
	if _, ok := tt.Find("All tests passed"); !ok {
		t.Fatal("tool result did not expand")
	}
	v.jumpUser(500)
	publishFrame(tt)
	first, last = v.list.Visible()
	if first > 500 || last < 500 {
		t.Fatal("unmeasured anchor failed", first, last)
	}
}

func TestChatScreenshot(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_SCREENSHOT_CHAT")
	if out == "" {
		t.Skip()
	}
	a, id, _ := chatFixture(t, 5)
	a.state.Theme = os.Getenv("CARREL_SCREENSHOT_THEME")
	t.Cleanup(func() { usePalette(true) })
	width := 1440
	if w, err := strconv.Atoi(os.Getenv("CARREL_SCREENSHOT_WIDTH")); err == nil {
		width = w
	}
	tt := newTester(t, a.view, float32(width), 900)
	v := waitChat(t, a, id, tt, 5)
	v.draft = "Keep the current CLI session and add user-message anchors."
	v.status = agents.ChatStatus{Model: "claude-sonnet-4-6", Effort: "high", Used: 45600, Capacity: 200000, HasUsage: true}
	a.mainBranches = map[string]string{"p": "feat/chat-composer"}
	if os.Getenv("CARREL_SCREENSHOT_CHAT_QUESTION") == "1" {
		v.question = remote.ParseQuestion(chatChoice)
		v.questionAfter = time.Now().Add(time.Hour)
	}
	if os.Getenv("CARREL_SCREENSHOT_CHAT_QUESTION") == "multi" {
		v.question = remote.ParseQuestion(chatMulti)
		v.questionAfter = time.Now().Add(time.Hour)
	}
	if os.Getenv("CARREL_SCREENSHOT_CHAT_QUESTION") == "notes" {
		v.question = remote.ParseQuestion("Question 2/3\nHow should the workspace behave?\n› 1. Keep each CLI session\n     Preserve the process, terminal and configuration.\n  2. None of the above\ntab to add notes | enter to submit answer | ←/→ to navigate questions | esc to interrupt")
		v.questionAfter = time.Now().Add(time.Hour)
		d := v.questionDraft()
		d.Choice = 0
		d.Notes = true
		d.Text = "Keep drafts when moving between questions.\nUse message anchors to find earlier decisions."
	}
	if os.Getenv("CARREL_SCREENSHOT_CHAT_OUTBOX") == "1" {
		v.outbox = []*chatOutgoing{
			{key: 1, draft: "Run the tests after the refactor.", state: outRecorded, at: time.Now(), want: 99},
			{key: 2, draft: "Then summarize what changed.", state: outUnconfirmed, at: time.Now(), want: 99},
			{key: 3, draft: "And update the README.", state: outFailed, err: T("Pasted but not submitted. Retry to submit it, or review the terminal.")},
		}
	}
	if os.Getenv("CARREL_SCREENSHOT_CHAT_TERMINAL") == "1" {
		v.terminal = true
	}
	publishFrame(tt)
	tt.Advance(time.Second)
	if os.Getenv("CARREL_SCREENSHOT_CHAT_ANCHORS") == "1" {
		v.outline = true
		v.find.dirty = true
		publishFrame(tt)
		tt.Advance(time.Second)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestChatKeyboardAndLongMessage(t *testing.T) {
	ui.TakeTurn(t)
	a, id, conn := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	typeField(t, tt, T("Message"), "first line")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	if v.draft != "first line\n第二行" {
		t.Fatalf("multiline draft %q", v.draft)
	}
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return !v.sending && v.draft == "" })
	waitUI(t, tt, func() bool {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return strings.Contains(conn.typed.String(), "first line\r第二行")
	})
	// The sent message leaves the composer once the conversation shows it.
	waitUI(t, tt, func() bool { return len(v.outbox) == 0 })
	tt.Key(appMod, ui.KeyF)
	if !v.outline {
		t.Fatal("anchor shortcut failed")
	}
	click(t, tt, T("Close messages"))
	long := strings.Repeat("完整内容\n", 5000)
	r := agents.ChatRef{ID: "long", Kind: "agent", Preview: "完整内容"}
	v.append([]agents.ChatRef{r})
	v.cache(r.ID, long, false)
	v.list.ScrollToEnd()
	publishFrame(tt)
	tt.Advance(time.Second)
	click(t, tt, T("Read full message"))
	waitUI(t, tt, func() bool { return v.detailOpen && v.detail != nil })
	if v.detail.Buffer.String() != long {
		t.Fatal("detail lost full text")
	}
}

func TestChatAppendHiddenAndReplacement(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1100, 760)
	v := waitChat(t, a, id, tt, 1)
	click(t, tt, T("Terminal"))
	publishFrame(tt)
	if v.active || len(v.bodies) != 0 {
		t.Fatal("hidden chat retains bodies")
	}
	f, err := os.OpenFile(v.path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("{\"type\":\"user\",\"uuid\":\"next\",\"message\":{\"content\":\"Next question\"}}\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	click(t, tt, T("Chat"))
	waitUI(t, tt, func() bool { return len(v.users) == 2 && len(v.bodies) > 0 })
	if err := os.WriteFile(v.path, []byte("{\"type\":\"user\",\"uuid\":\"replacement\",\"message\":{\"content\":\"Replacement question\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return len(v.users) == 1 && v.refs[0].ID == "replacement:0" && len(v.bodies) > 0 })
	if len(v.pending) != 0 {
		t.Fatal("stale reads blocked replacement", v.pending)
	}
	v.draft = "keep draft"
	a.state.Session("session").SourcePath = filepath.Join(t.TempDir(), "not-yet-created.jsonl")
	publishFrame(tt)
	newView := a.chats[id]
	if newView == v || newView.draft != "keep draft" {
		t.Fatal("source replacement lost draft")
	}
}

func TestChatNativePTYRoundTrip(t *testing.T) {
	ui.TakeTurn(t)
	testChatNativePTYRoundTrip(t, false, false, false)
}

func TestPhoneNativePTYRoundTrip(t *testing.T) {
	ui.TakeTurn(t)
	testChatNativePTYRoundTrip(t, false, false, true)
}

func TestChatNativePTYQuestionnaire(t *testing.T) {
	ui.TakeTurn(t)
	testChatNativePTYRoundTrip(t, true, false, false)
}

func TestChatHerdrCoreQuestionnaire(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("set CARREL_TEST_HC=1")
	}
	previous := hc.Session
	hc.Session = coreSession
	t.Cleanup(func() { hc.Session = previous })
	testChatNativePTYRoundTrip(t, true, true, false)
}

func testChatNativePTYRoundTrip(t *testing.T, questionnaire, useCore, fromPhone bool) {
	if runtime.GOOS != "windows" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires Windows ConPTY")
	}
	fixture := buildFixture(t)
	store := t.TempDir()
	var a *App
	var core *hc.Client
	if useCore {
		a, core = coreApp(t, t.TempDir())
		t.Logf("herdr-core %s, session %s", core.Hello.Version, hc.Session)
	} else {
		a = testApp(t)
		// Match the core fixture and keep user profile startup outside the
		// questionnaire/send timing checks.
		a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
		go a.monitorProcesses()
	}
	p := workspace.Project{ID: "native-chat", Name: "Native Chat", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.state.LocalTerminals = !useCore
	tt := newTester(t, a.view, 1200, 800)
	if useCore {
		labels := a.coreLabels()
		labels["carrel.spike"] = "1"
		labels[labelID] = workspace.ID()
		labels[labelProject] = p.ID
		labels[labelAgent] = "Shell"
		labels[labelName] = "Chat questionnaire verification"
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		tm, err := core.Run(ctx, hc.RunOptions{Argv: []string{"powershell.exe", "-NoLogo", "-NoProfile"}, Cwd: p.Root, Labels: labels, Size: &hc.Size{Cols: 120, Rows: 32}, Display: coreDisplay()})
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
	if useCore && (a.live[id].Conn == nil || a.live[id].Address == "" || a.live[id].ShellPID == 0) {
		t.Fatal("did not attach through herdr-core")
	}
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") })
	extra := ""
	if questionnaire {
		extra = " --questionnaire"
	}
	tt.Type("& '" + fixture + "' --chat --store '" + store + "'" + extra)
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_CHAT_READY") })
	waitUI(t, tt, detected(a, id, "Codex"))
	paths, err := filepath.Glob(filepath.Join(store, "sessions", "*", "*", "*", "*.jsonl"))
	if err != nil || len(paths) != 1 {
		t.Fatal("fixture transcript", paths, err)
	}
	s := a.state.Session(a.live[id].SessionID)
	s.SourcePath = paths[0]
	v := a.chatFor(id)
	v.terminal = false
	publishFrame(tt)
	alerts := recordAlerts(a)
	if useCore {
		a.live[id].Lost = true
		if a.sendChat(id, v, "must not send while disconnected") {
			t.Fatal("sent into disconnected core")
		}
		a.live[id].Lost = false
	}
	v.draft = "中文提问\nsecond line"
	if fromPhone {
		message := v.draft
		result := make(chan error, 1)
		go func() {
			result <- (phoneHost{a}).Message(context.Background(), id, message, func() bool { return true })
		}()
		waitUI(t, tt, func() bool { return len(result) != 0 })
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	} else if !a.sendChat(id, v, v.draft) {
		t.Fatal("send refused")
	}
	waitUI(t, tt, func() bool { return len(v.users) == 1 && len(v.refs) == 2 && !v.sending })
	b, err := os.ReadFile(filepath.Join(store, "chat-received.txt"))
	if err != nil || string(b) != "中文提问\x1b\rsecond line\r" {
		t.Fatalf("ConPTY input %q: %v", b, err)
	}
	if fromPhone {
		return
	}
	if !questionnaire {
		// This fixture emits neither OSC status nor a bell. Background
		// detection must work without a visible conversation reader.
		a.overview, a.focused = true, false
		waitUI(t, tt, func() bool { return len(*alerts) > 0 })
		if a.live[id].Status.Kind != "question" || len(*alerts) != 1 {
			t.Fatalf("silent question alerts: %v", *alerts)
		}
		a.overview, a.focused = false, true
		publishFrame(tt)
	}
	waitUI(t, tt, func() bool { return v.question != nil })
	click(t, tt, "Build a new transport")
	if questionnaire {
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Multi })
		click(t, tt, "Chat")
		click(t, tt, "Forms")
		click(t, tt, "Other")
		typeField(t, tt, T("Answer text"), "快速定位")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 2 })
		click(t, tt, "Type something.")
		typeField(t, tt, T("Answer text"), "中文方案\nsecond line")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 3 })
		click(t, tt, T("Previous question"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 2 })
		if v.questionDraft().Text != "中文方案\nsecond line" {
			t.Fatal("lost custom draft")
		}
		typeField(t, tt, T("Answer text"), "")
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type("修改方案\nsecond line")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 3 })
		click(t, tt, "Local workspace")
		click(t, tt, T("Add notes"))
		typeField(t, tt, T("Answer text"), "保留同一 CLI 进程")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && len(v.question.Fields) == 2 })
		typeField(t, tt, "Host", "")
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type("127.0.0.1")
		typeField(t, tt, "Label", "本地验证")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 5 })
		typeField(t, tt, T("Answer text"), "")
		tt.Key(ui.Ctrl, ui.KeyA)
		tt.Type("最终说明")
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Review })
		click(t, tt, T("Previous question"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Step == 5 })
		if v.questionDraft().Text != "最终说明" {
			t.Fatal("return lost draft")
		}
		click(t, tt, T("Submit answer"))
		waitUI(t, tt, func() bool { return !v.sending && v.question != nil && v.question.Review })
		if _, err := os.Stat(filepath.Join(store, "questionnaire.json")); !os.IsNotExist(err) {
			t.Fatal("submitted before review")
		}
		click(t, tt, T("Submit all answers"))
		waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_CHAT_ANSWERED") && !v.sending })
		data, err := os.ReadFile(filepath.Join(store, "questionnaire.json"))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Checks                           []bool
			Custom, Notes, MultiCustom, Free string
			Fields                           []string
		}
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(result.Checks) != "[true true true true]" || result.Custom != "修改方案\nsecond line" || result.Notes != "保留同一 CLI 进程" || fmt.Sprint(result.Fields) != "[127.0.0.1 本地验证]" || result.MultiCustom != "快速定位" || result.Free != "最终说明" {
			t.Fatalf("answers %+v", result)
		}
	}
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_CHAT_ANSWERED") && v.question == nil })
	b, err = os.ReadFile(filepath.Join(store, "chat-answer.txt"))
	if err != nil || string(b) != "\x1b[B\r" {
		t.Fatalf("ConPTY answer %q: %v", b, err)
	}
	click(t, tt, T("Terminal"))
	if a.live[id].Term != term || !strings.Contains(term.Text(), "CARREL_CHAT_REPLY") {
		t.Fatal("terminal changed")
	}
	term.Send([]byte("q"))
	waitUI(t, tt, detected(a, id, ""))
	if !a.live[id].Running {
		t.Fatal("agent exit ended shell")
	}
	if a.sendChat(id, v, "must not reach shell") {
		t.Fatal("sent after agent exit")
	}
}

func TestChatSplitKeepsDraftsAndViewsIndependent(t *testing.T) {
	ui.TakeTurn(t)
	a, id, firstConn := chatFixture(t, 4)
	s := *a.state.Session("session")
	s.ID = "second-session"
	a.state.Sessions = append(a.state.Sessions, s)
	s.ID = "second-terminal"
	a.terminals = append(a.terminals, s)
	secondConn := &echoConn{out: make(chan []byte, 16), done: make(chan struct{})}
	term, err := terminal.New(terminal.Options{Conn: secondConn, NoBlink: true, Theme: terminalTheme()})
	if err != nil {
		t.Fatal(err)
	}
	a.live[s.ID] = &liveSession{Term: term, Running: true, SessionID: "second-session", Detected: agentproc.Agent{PID: 987655, Name: "Claude Code"}}
	a.splitID = s.ID
	tt := newTester(t, a.view, 1440, 900)
	first := waitChat(t, a, id, tt, 4)
	second := waitChat(t, a, s.ID, tt, 4)
	first.draft, second.draft = "first draft", "second draft"
	first.jumpUser(0)
	second.terminal = true
	publishFrame(tt)
	if first.terminal || !first.active || second.active || first.draft != "first draft" || second.draft != "second draft" {
		t.Fatal("split views share state")
	}
	second.terminal = false
	publishFrame(tt)
	if !second.active || first.currentUser() != 0 {
		t.Fatal("split switch moved other conversation")
	}
	first.history.remember(&chatOutgoing{draft: "first history"})
	second.history.remember(&chatOutgoing{draft: "second history"})
	var fields []ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTextField && info.Name == T("Message") {
			fields = append(fields, info)
		}
	}
	if len(fields) != 2 {
		t.Fatalf("expected two composers, got %d", len(fields))
	}
	right := fields[0].Bounds
	if fields[1].Bounds.X > right.X {
		right = fields[1].Bounds
	}
	tt.ClickAt(ui.Point{X: right.X + right.W/2, Y: right.Y + right.H/2})
	tt.Key(0, ui.KeyUp)
	waitUI(t, tt, func() bool { return second.draft == "second history" })
	if first.draft != "first draft" {
		t.Fatal("history crossed split panes")
	}
	tt.Key(0, ui.KeyEscape)
	waitUI(t, tt, func() bool { return typedInput(secondConn) == "\x1b" })
	if typedInput(firstConn) != "" {
		t.Fatal("Escape reached the other split pane")
	}
}

func BenchmarkChatFrame10000(b *testing.B) {
	a, id, _ := chatFixture(b, 0)
	v := a.chatFor(id)
	if v.cancel != nil {
		v.cancel()
	}
	v.loading = false
	for i := range 10000 {
		r := agents.ChatRef{ID: fmt.Sprint(i), Kind: "user", Preview: fmt.Sprintf("Message %d", i)}
		v.append([]agents.ChatRef{r})
	}
	for i := 9990; i < 10000; i++ {
		v.cache(fmt.Sprint(i), "A short message with **Markdown**.", false)
	}
	tt := newTester(b, a.view, 1440, 900)
	tt.Frame()
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}
