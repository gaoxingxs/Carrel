package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestTaskMergeGuard(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	root, source := t.TempDir(), t.TempDir()
	f := &taskMergeForm{Plan: gitrepo.MergePlan{Root: root, Source: source}}
	if why := a.taskMergeGuard(f); why != "" {
		t.Fatal(why)
	}
	d := a.newDocument(workspace.File{Path: filepath.Join(source, "unsaved.txt"), Text: "original"})
	a.docs[d.Path] = d
	d.modified, d.checked = true, d.state.Buffer.Version()
	if why := a.taskMergeGuard(f); why != T("Save edits in both workspaces before merging") {
		t.Fatalf("unsaved edits allowed: %s", why)
	}
	delete(a.docs, d.Path)
	a.terminals = []workspace.Session{{ID: "term", Agent: "Shell", Cwd: t.TempDir()}}
	l := &liveSession{Running: true, Detected: agentproc.Agent{Name: "Codex", Cwd: source}}
	a.live["term"] = l
	for _, state := range []string{"", "working", "blocked", stateAttention} {
		l.Status.State = state
		if why := a.taskMergeGuard(f); why == "" {
			t.Fatalf("active/unknown agent allowed for %q", state)
		}
	}
	l.Status.State = "done"
	if why := a.taskMergeGuard(f); why != "" {
		t.Fatalf("settled agent blocked: %s", why)
	}
	l.Lost = true
	if why := a.taskMergeGuard(f); why == "" {
		t.Fatal("lost connection allowed")
	}
	clear(a.live)
	a.coreStarting = 1
	if why := a.taskMergeGuard(f); why == "" {
		t.Fatal("merge raced a starting process")
	}
	a.coreStarting = 0
}

func TestTaskMergeTrackingResumesOnNewTurn(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	id := a.addTask("Continue after a merge attempt", "", 0, "")
	task := a.state.Task(id)
	now := time.Now()
	task.Started, task.TerminalID = now.Add(-time.Hour), "term"
	task.RecordStatus("merge_changed", "Review new changes", now)
	l := &liveSession{Running: true, Status: agentStatus{State: "done", Since: now.Add(-time.Minute)}}
	a.live["term"] = l
	a.syncTaskTracking()
	if task.Status != "merge_changed" {
		t.Fatal("old terminal observation erased merge result")
	}
	l.Status = agentStatus{State: "working", Since: now.Add(time.Second)}
	a.recordTaskTerminal("term", l)
	if task.Status != "working" {
		t.Fatal("new task turn did not resume tracking")
	}
	task.Merge = &workspace.TaskMerge{SourceHead: "pending"}
	task.RecordStatus("merge_conflict", "Resolve first", now)
	a.recordTaskTerminal("term", l)
	a.syncTaskTracking()
	if task.Status != "merge_conflict" || task.Merge == nil {
		t.Fatal("pending merge lost ownership or conflict state")
	}
}

func waitTaskMerge(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	until := time.Now().Add(30 * time.Second)
	for !done() && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !done() {
		t.Fatal("merge background operation timed out")
	}
}

func taskMergeFixture(t *testing.T) (*App, string, *ui.Tester) {
	t.Helper()
	taskEnglish(t)
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(t.TempDir(), "task tree")
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "task/merge", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	path, _ = filepath.EvalSymlinks(path)
	_, common, err := gitrepo.GitDirs(a.ctx, p.Root)
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame() // Drain discovery of the original checkout before registering this one.
	a.state.Worktrees = append(a.state.Worktrees, workspace.Worktree{ProjectID: p.ID, Source: p.Root, Common: common, Path: path, Branch: "task/merge", Managed: true})
	if err := os.WriteFile(filepath.Join(path, "task.txt"), []byte("keep worktree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "task.txt"}, {"commit", "-qm", "task changes"}} {
		if _, err := gitrepo.Run(a.ctx, path, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := a.addTask("Merge the reviewed task", "", 0, p.ID)
	task := a.state.Task(id)
	task.Worktree, task.Agent, task.Started = path, "Codex", time.Now()
	task.RecordStatus("review", "Ready for inspection", time.Now())
	a.showTasks()
	publishFrame(tt)
	return a, id, tt
}

func TestTaskMergePreviewAndComplete(t *testing.T) {
	ui.TakeTurn(t)
	a, id, tt := taskMergeFixture(t)
	click(t, tt, "Review & merge")
	if a.taskMerge == nil {
		t.Fatalf("merge dialog missing: %s; task=%+v trees=%+v", a.message, a.state.Task(id), a.state.Worktrees)
	}
	waitUI(t, tt, func() bool { return !a.taskMerge.Loading })
	f := a.taskMerge
	if f.Error != "" || f.Plan.From != "task/merge" || f.Plan.Into != "main" {
		t.Fatalf("merge preview %s %+v", f.Error, f.Plan)
	}
	if !tt.HasText("task.txt") {
		t.Fatal("preview omitted changed files")
	}
	tt.Advance(time.Second)
	saveTaskShot(t, tt, "task-merge-preview.png")
	click(t, tt, "Merge & complete")
	if !a.taskMergeBusy() || !a.worktreeLaunchBlocked() || !a.gitWriting() {
		t.Fatal("merge did not block competing mutations")
	}
	a.setTaskDone(id, true)
	if a.state.Task(id).Done {
		t.Fatal("completed during merge")
	}
	waitTaskMerge(t, tt, func() bool { return !f.Busy })
	task := a.state.Task(id)
	if f.Error != "" || !task.Done || task.Status != "merged" || task.Merge != nil {
		t.Fatalf("merge outcome %s %+v", f.Error, task)
	}
	if _, err := os.Stat(task.Worktree); err != nil {
		t.Fatal("merge removed worktree")
	}
	if out, err := gitrepo.Run(a.ctx, f.Plan.Root, "show", "HEAD:task.txt"); err != nil || !strings.Contains(out, "keep worktree") {
		t.Fatalf("merge missing %s %v", out, err)
	}
	a.save()
	a.shutdown()
	_, stored, err := workspace.OpenStore(a.store.Dir)
	if err != nil || stored.Tasks[0].Status != "merged" || !stored.Tasks[0].Done {
		t.Fatal("merged task not persisted")
	}
}

func TestTaskMergeConflictsSurviveStatusAndCanAbort(t *testing.T) {
	ui.TakeTurn(t)
	a, id, tt := taskMergeFixture(t)
	task := a.state.Task(id)
	root := a.state.Project(task.ProjectID).Root
	for _, item := range []struct{ path, text string }{{root, "main changed\n"}, {task.Worktree, "task changed\n"}} {
		if err := os.WriteFile(filepath.Join(item.path, "a.txt"), []byte(item.text), 0600); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "a.txt"}, {"commit", "-qm", "change same line"}} {
			if _, err := gitrepo.Run(a.ctx, item.path, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.openTaskMerge(id)
	waitUI(t, tt, func() bool { return !a.taskMerge.Loading })
	a.mergeTask()
	waitTaskMerge(t, tt, func() bool { return !a.taskMerge.Busy })
	if task.Status != "merge_conflict" || task.Done || !a.ownsTaskMerge(a.taskMerge) {
		t.Fatalf("lost conflict %+v %s", task, a.taskMerge.Error)
	}
	// Closing/reopening is also the restart path: ownership lives with the task.
	a.taskMerge.Open = false
	a.openTaskMerge(id)
	waitUI(t, tt, func() bool { return !a.taskMerge.Loading })
	if !a.ownsTaskMerge(a.taskMerge) {
		t.Fatal("reopened conflict lost ownership")
	}
	a.recordTaskTerminal("unrelated", &liveSession{Running: true, Status: agentStatus{State: "done"}})
	if task.Status != "merge_conflict" {
		t.Fatal("terminal status erased merge error")
	}
	tt.Resize(1000, 640)
	tt.Advance(time.Second)
	if r, ok := tt.Find("Abort merge"); !ok || r.Y+r.H > 640 {
		t.Fatalf("merge dialog overflow %+v", r)
	}
	saveTaskShot(t, tt, "task-merge-conflict.png")
	click(t, tt, "Abort merge")
	if !a.confirmOpen {
		t.Fatal("abort did not ask before discarding resolutions")
	}
	click(t, tt, "Abort merge")
	waitUI(t, tt, func() bool { return !a.taskMerge.Busy && !a.taskMerge.Loading })
	if task.Status != "review" || task.Merge != nil || task.Done {
		t.Fatalf("abort outcome %+v", task)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "a.txt")); strings.TrimSpace(string(data)) != "main changed" {
		t.Fatalf("abort did not restore main %q", data)
	}
}
