package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestTaskTrackingLifecycleAndReconnect(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	id := a.addTask("Track every turn", "", 0, "")
	task := a.state.Task(id)
	task.TerminalID, task.SessionID, task.Started = "term", "session", time.Now()
	l := &liveSession{Running: true, SessionID: "session"}
	a.live["term"] = l
	a.syncTaskTracking()
	if task.Status != "active" {
		t.Fatalf("unknown process claimed work: %s", task.Status)
	}
	for _, step := range []struct{ state, want string }{
		{"working", "working"}, {"blocked", "waiting"}, {"working", "working"}, {"done", "review"},
	} {
		a.setStatus("term", l, agentStatus{State: step.state})
		a.syncTaskTracking()
		if a.taskStatus(*task) != step.want || task.Done {
			t.Fatalf("%s: %+v", step.state, task)
		}
	}
	l.Status.Seen = true
	a.syncTaskTracking()
	if task.Status != "review" {
		t.Fatal("looking at terminal completed or hid review")
	}
	l.Running = false
	a.recordTaskTerminal("term", l)
	if task.Status != "review" {
		t.Fatal("clean exit discarded review")
	}
	delete(a.live, "term")
	if a.taskStatus(*task) != "review" {
		t.Fatal("closed terminal discarded review")
	}
	// The same session can reconnect under a new terminal ID.
	a.live["replacement"] = l
	l.Running, l.Status = true, agentStatus{State: "working"}
	a.syncTaskTracking()
	if task.Status != "working" {
		t.Fatal("session reattachment failed")
	}
	l.Lost = true
	a.syncTaskTracking()
	if a.taskStatus(*task) != "offline" || task.Status != "working" {
		t.Fatal("disconnect lost last observation")
	}
	l.Lost, l.Running, l.ExitCode = false, false, 7
	a.recordTaskTerminal("replacement", l)
	if task.Status != "failed" {
		t.Fatal("nonzero exit hidden")
	}
	a.setTaskDone(id, true)
	l.Running, l.Status = true, agentStatus{State: "working"}
	a.recordTaskTerminal("replacement", l)
	if a.taskStatus(*task) != "done" {
		t.Fatal("agent reopened a completed task")
	}
	a.setTaskDone(id, false)
	a.syncTaskTracking()
	if task.Status != "working" {
		t.Fatal("restore did not resume tracking")
	}
	a.save()
	clear(a.live)
	a.shutdown()
	_, stored, err := workspace.OpenStore(a.store.Dir)
	if err != nil || len(stored.Tasks[0].History) < 7 || stored.Tasks[0].Status != "working" {
		t.Fatalf("lost history: %v %+v", err, stored.Tasks)
	}
}

func TestTaskActivityContinuesWithPanelClosed(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	path := filepath.Join(t.TempDir(), "task.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.state.Sessions = []workspace.Session{{ID: "s", ProjectID: p.ID, Agent: "Codex", Cwd: p.Root, SourcePath: path}}
	l := a.live[id]
	l.SessionID, l.Detected = "s", agentproc.Agent{Name: "Codex", PID: 321}
	taskID := a.addTask("Follow this task", "", 0, "p")
	task := a.state.Task(taskID)
	task.TerminalID, task.SessionID, task.Started = id, "s", time.Now()
	a.showTasks()
	tt := newTester(t, a.view, 1200, 780)
	feed := func(payload any, at time.Time) {
		t.Helper()
		line, err := json.Marshal(map[string]any{"type": "response_item", "timestamp": at.UTC(), "payload": payload})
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
	final := map[string]any{"type": "message", "role": "assistant", "phase": "final", "content": []map[string]string{{"type": "output_text", "text": "Changes are ready to check."}}}
	feed(final, time.Now().Add(-time.Hour))
	waitUI(t, tt, func() bool { v := a.boardActivity.views[id]; return v != nil && v.value.State == "finished" })
	if task.Status == "review" {
		t.Fatal("old transcript marked new task ready")
	}
	feed(map[string]string{"type": "function_call", "call_id": "run", "name": "exec_command", "arguments": `{"cmd":"go test ./internal/desktop"}`}, time.Now())
	waitUI(t, tt, func() bool { return tt.HasText("Running go test ./internal/desktop") && task.Status == "working" })
	if len(a.chats) != 0 {
		t.Fatal("task tracking allocated full chat")
	}
	// Closing the panel keeps only unfinished tasks' bounded readers.
	a.tasks.Open = false
	feed(final, time.Now())
	waitUI(t, tt, func() bool { return task.Status == "review" })
	if task.Done || task.StatusMessage != "Changes are ready to check." {
		t.Fatalf("unexpected completion: %+v", task)
	}
	a.setStatus(id, l, agentStatus{State: "blocked", Kind: "permission"})
	a.syncTaskTracking()
	if task.Status != "waiting" {
		t.Fatal("transcript overrode permission request")
	}
	a.setTaskDone(taskID, true)
	publishFrame(tt)
	if len(a.boardActivity.sources) != 0 {
		t.Fatal("completed task kept background reader")
	}
}

func TestTaskProgressUIAndHistory(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "p", Name: "Carrel", Root: t.TempDir()}}
	for i, item := range []struct{ title, status, message string }{
		{"Allow the configuration change", "waiting", "Waiting for your approval"},
		{"Check reconnect after waking", "review", "Reconnection is fixed; tests passed."},
		{"Improve native task tracking", "working", "Updating task state handling"},
		{"Plan the next release", "todo", ""},
		{"保留中文任务与状态记录", "failed", "The agent could not start"},
	} {
		id := a.addTask(item.title, "Keep the task context and its workspace.", i%4, "p")
		task := a.state.Task(id)
		task.Agent = "Codex"
		task.RecordStatus(item.status, item.message, time.Now().Add(-time.Duration(i+1)*time.Minute))
		if item.status == "working" || item.status == "waiting" || item.status == "review" {
			task.Started, task.TerminalID = time.Now().Add(-time.Hour), fixtureTerminal(t, a, a.state.Projects[0])
			task.Worktree = a.state.Projects[0].Root
			state := map[string]string{"working": "working", "waiting": "blocked", "review": "done"}[item.status]
			a.live[task.TerminalID].Status = agentStatus{State: state, Msg: item.message}
		}
	}
	a.showTasks()
	tt := newTester(t, a.view, 1440, 900)
	for _, theme := range []string{"dark", "light"} {
		a.state.Theme = theme
		publishFrame(tt)
		tt.Advance(time.Second)
		for _, text := range []string{"Needs you", "Ready to review", "In progress", "To do", "Waiting for your approval"} {
			if !tt.HasText(text) {
				t.Fatalf("missing %s", text)
			}
		}
		saveTaskShot(t, tt, "tasks-progress-"+theme+".png")
	}
	click(t, tt, "Check reconnect after waking")
	tt.Advance(time.Second)
	if !a.taskEdit.Open || !tt.HasText("Task details") {
		t.Fatal("detail lost status history")
	}
	saveTaskShot(t, tt, "tasks-progress-detail.png")
	click(t, tt, "Save task")
	click(t, tt, "Filter task status")
	tt.Advance(time.Second)
	opt, ok := tt.AccessByRole(ui.RoleListItem, "Ready to review")
	if !ok {
		t.Fatal("review filter missing")
	}
	tt.ClickAt(ui.Point{X: opt.Bounds.X + opt.Bounds.W/2, Y: opt.Bounds.Y + opt.Bounds.H/2})
	publishFrame(tt)
	if !tt.HasText("Check reconnect after waking") || tt.HasText("Plan the next release") {
		t.Fatal("status filter not applied")
	}
	a.tasks.Filter = 0
	a.state.SidebarWidth = 440
	tt.Resize(1000, 640)
	tt.Advance(time.Second)
	for _, label := range []string{"Close tasks", "Filter task status"} {
		if r, ok := tt.Find(label); !ok || r.X+r.W > 1000 {
			t.Fatalf("compact overflow %s: %+v", label, r)
		}
	}
	saveTaskShot(t, tt, "tasks-progress-compact.png")
	a.editTask(a.state.Tasks[1].ID, 1)
	publishFrame(tt)
	tt.Advance(time.Second)
	for _, label := range []string{"Save task", "Task history"} {
		if r, ok := tt.Find(label); !ok || r.Y+r.H > 640 || r.Y < 0 {
			t.Fatalf("detail overflow %s: %+v", label, r)
		}
	}
	saveTaskShot(t, tt, "tasks-progress-detail-compact.png")
}
