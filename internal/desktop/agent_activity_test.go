package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestAgentActivityUpdatesWithoutOpeningChat(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Name: "agentdesk", Root: t.TempDir()}
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	a.mainBranches = map[string]string{p.ID: "main"}
	id := fixtureTerminal(t, a, p)
	path := filepath.Join(t.TempDir(), "activity.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.state.Sessions = []workspace.Session{{ID: "s", ProjectID: p.ID, Agent: "Codex", Name: "验证消息显示", Cwd: p.Root, SourcePath: path}}
	l := a.live[id]
	l.SessionID, l.Detected = "s", agentproc.Agent{Name: "Codex", PID: 123}
	l.Status = agentStatus{State: "working", Since: time.Now().Add(-time.Minute)}
	a.showOverview()
	tt := newTester(t, a.view, 1100, 760)
	feed := func(payload any) {
		t.Helper()
		line, err := json.Marshal(map[string]any{"type": "response_item", "timestamp": time.Now().UTC(), "payload": payload})
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write(append(line, '\n'))
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	feed(map[string]string{"type": "function_call", "call_id": "run", "name": "exec_command", "arguments": `{"cmd":"go test ./internal/desktop"}`})
	waitUI(t, tt, func() bool { return tt.HasText("正在执行 go test ./internal/desktop") })
	if len(a.chats) != 0 {
		t.Fatal("activity opened a full Chat reader")
	}
	if dir := os.Getenv("CARREL_CARD_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "board-live-activity.png"))
	}
	feed(map[string]string{"type": "function_call_output", "call_id": "run", "output": "Exit code: 1\nFAIL"})
	waitUI(t, tt, func() bool { return tt.HasText("执行失败：go test ./internal/desktop") })
	l.Status = agentStatus{State: "blocked", Kind: "permission", Msg: "允许修改配置文件？"}
	publishFrame(tt)
	if !tt.HasText(l.Status.Msg) || tt.HasText("执行失败：go test ./internal/desktop") {
		t.Fatal("activity hid the approval request")
	}
	l.Status = agentStatus{}
	feed(map[string]any{"type": "message", "role": "assistant", "phase": "final_answer", "content": []map[string]string{{"type": "output_text", "text": "已找到失败原因，正在等待下一步确认。"}}})
	waitUI(t, tt, func() bool { return strings.HasPrefix(a.agentCards()[0].Title, "已回复：") })
	// No board or phone consumer: discard snapshots and stop the timer.
	a.overview = false
	a.syncAgentActivities()
	if len(a.boardActivity.views) != 0 || len(a.boardActivity.sources) != 0 {
		t.Fatal("hidden board retained transcript readers")
	}
	feed(map[string]string{"type": "function_call", "call_id": "edit", "name": "apply_patch", "arguments": `{"patch":"*** Update File: internal/main.go"}`})
	a.showOverview()
	publishFrame(tt)
	waitUI(t, tt, func() bool { return tt.HasText("正在修改 main.go") })
	// Switching the source must clear its previous activity before reading.
	path = filepath.Join(t.TempDir(), "replacement.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.state.Sessions[0].SourcePath = path
	publishFrame(tt)
	if tt.HasText("正在修改 main.go") {
		t.Fatal("old transcript activity crossed into a different session")
	}
	feed(map[string]string{"type": "function_call", "call_id": "read", "name": "read_file", "arguments": `{"path":"README.md"}`})
	waitUI(t, tt, func() bool { return tt.HasText("正在读取 README.md") })
	l.Running = false
	publishFrame(tt)
	if len(a.boardActivity.views) != 0 {
		t.Fatal("ended terminal retained activity")
	}
}

func TestAgentActivityDoesNotClaimOldToolsAreRunning(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	l := &liveSession{DetectedAt: time.Now()}
	a.boardActivity.views = map[string]*activityView{"t": {source: activitySource{Live: l}, value: agents.Activity{State: "running", Tool: "exec_command", Target: "go test", At: time.Now().Add(-time.Hour).UnixMilli()}}}
	line, failed := a.cardActivity("t", l)
	if failed || !strings.HasPrefix(line, "最近操作：") {
		t.Fatalf("historical call claimed to be running: %q", line)
	}
	l.DetectedAt = time.Now().Add(-2 * time.Hour)
	l.Status.State = "done"
	if line, _ := a.cardActivity("t", l); !strings.HasPrefix(line, "最近操作：") {
		t.Fatal("finished terminal kept a running tool")
	}
	a.boardActivity.views["t"].value.State = "processing"
	if line, _ := a.cardActivity("t", l); line != "" {
		t.Fatal("finished terminal still claimed to be processing")
	}
	a.boardActivity.views["t"].value.State = "running"
	l.gen++
	if line, _ := a.cardActivity("t", l); line != "" {
		t.Fatal("restarted terminal reused prior process activity")
	}
}

func TestAgentActivityReopenRefillsUnchangedCards(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "p", Root: t.TempDir()}}
	t.Cleanup(func() { clear(a.live) })
	paths := map[string]string{}
	appendReply := func(id, text string) {
		t.Helper()
		line, err := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "task_complete", "last_agent_message": text}})
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(paths[id], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		// A new turn replaces the previous final answer.
		_, err = f.Write(append([]byte("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n"), append(line, '\n')...))
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"x", "y"} {
		paths[id] = filepath.Join(t.TempDir(), id+".jsonl")
		appendReply(id, id)
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: id, ProjectID: "p", Agent: "Codex", SourcePath: paths[id]})
		a.live[id] = &liveSession{Running: true, SessionID: id, Detected: agentproc.Agent{Name: "Codex", PID: 123}}
	}
	pump := func(done func() bool) {
		t.Helper()
		for until := time.Now().Add(3 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("activity summaries did not arrive")
			}
			a.drain()
		}
	}
	replied := func(x, y string) bool {
		views := a.boardActivity.views
		return views["x"] != nil && views["y"] != nil && views["x"].value.Text == x && views["y"].value.Text == y
	}
	a.overview = true
	a.syncAgentActivities()
	pump(func() bool { return replied("x", "y") })
	appendReply("y", "updated")
	// Hold the worker at its next UI post. The empty source list from
	// closing the board is then replaced by reopening before it is read.
	for until := time.Now().Add(3 * time.Second); len(a.updates) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("worker did not report the new reply")
		}
	}
	a.overview = false
	a.syncAgentActivities()
	if len(a.boardActivity.views) != 0 {
		t.Fatal("hidden board retained activity")
	}
	a.overview = true
	a.syncAgentActivities()
	pump(func() bool { return replied("x", "updated") })
}
