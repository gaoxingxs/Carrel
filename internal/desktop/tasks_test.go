package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func taskEnglish(t testing.TB) { t.Helper(); i18n.Set(""); t.Cleanup(func() { i18n.Set("zh") }) }

func TestTasksCaptureEditCompleteAndReturn(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1200, 780)
	click(t, tt, "Tasks")
	if !a.tasks.Open {
		t.Fatal("board did not open")
	}
	typeField(t, tt, "New task", "Ship a native task board")
	tt.Key(0, ui.KeyEnter)
	if len(a.state.Tasks) != 1 || a.tasks.Draft != "" {
		t.Fatal("Enter did not capture task")
	}
	id := a.state.Tasks[0].ID
	if a.state.Tasks[0].ProjectID != "" || len(a.terminals) != 0 {
		t.Fatal("capture allocated execution resources")
	}
	click(t, tt, "Ship a native task board")
	typeField(t, tt, "Task notes", "Keep Chinese, newlines\nand 'quotes' intact.")
	click(t, tt, "Save task")
	if !strings.Contains(a.state.Task(id).Notes, "newlines") {
		t.Fatal("notes not saved")
	}
	// Completing asks first: the circle is easily clicked by mistake.
	click(t, tt, "Complete Ship a native task board")
	if a.state.Task(id).Done || !a.confirmOpen {
		t.Fatal("completing did not ask first")
	}
	click(t, tt, "Cancel")
	if a.state.Task(id).Done || !tt.HasText("Ship a native task board") {
		t.Fatal("cancel completed the task")
	}
	click(t, tt, "Complete Ship a native task board")
	click(t, tt, "Complete")
	if !a.state.Task(id).Done || tt.HasText("Ship a native task board") {
		t.Fatal("completed card still visible")
	}
	click(t, tt, "Show completed")
	if !tt.HasText("Ship a native task board") {
		t.Fatal("cannot find completed card")
	}
	click(t, tt, "Restore Ship a native task board")
	if a.state.Task(id).Done {
		t.Fatal("restore failed")
	}
	click(t, tt, "Priorities")
	from, ok := tt.Find("Ship a native task board")
	if !ok {
		t.Fatal("drag source missing")
	}
	to, ok := tt.Find("Quadrant 4")
	if !ok {
		t.Fatal("drop destination missing")
	}
	tt.Press(ui.Point{X: from.X + 30, Y: from.Y + 10}, 0)
	tt.MoveTo(ui.Point{X: from.X + 50, Y: from.Y + 20})
	tt.MoveTo(ui.Point{X: to.X + 30, Y: to.Y + 60})
	tt.Release(ui.Point{X: to.X + 30, Y: to.Y + 60})
	publishFrame(tt)
	if len(a.tasks.groups[3]) != 1 || len(a.tasks.groups[0]) != 0 {
		t.Fatal("quadrant move failed")
	}
	typeField(t, tt, "Search tasks", "no match")
	publishFrame(tt)
	if tt.HasText("Ship a native task board") {
		t.Fatal("search not applied")
	}
	click(t, tt, "Close tasks")
	if a.tasks.Open {
		t.Fatal("board not closed")
	}
	// Saving is a snapshot; edits after a save cannot mutate the writer's data.
	a.save()
	a.shutdown()
	_, stored, err := workspace.OpenStore(a.store.Dir)
	if err != nil || len(stored.Tasks) != 1 || stored.Tasks[0].Quadrant != 3 || stored.Tasks[0].Notes == "" {
		t.Fatalf("persisted tasks: %+v %v", stored.Tasks, err)
	}
}

func TestTaskProjectsGroupCards(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	a.tasks.View = 1
	a.state.Projects = []workspace.Project{{ID: "a", Name: "Alpha", Root: t.TempDir()}, {ID: "b", Name: "Beta", Root: t.TempDir()}}
	a.addTask("alpha one", "", 0, "a")
	a.addTask("beta one", "", 0, "b")
	a.addTask("loose one", "", 0, "")
	a.addTask("alpha two", "", 0, "a")
	a.addTask("gone project", "", 1, "missing")
	a.showTasks()
	tt := newTester(t, a.view, 1440, 900)
	tt.Advance(time.Second)
	var got []string
	for _, r := range a.tasks.rows[0] {
		if r.task < 0 {
			got = append(got, "#"+r.project)
		} else {
			got = append(got, a.tasks.groups[0][r.task].Title)
		}
	}
	if want := "#a,alpha two,alpha one,#b,beta one,#,loose one"; strings.Join(got, ",") != want {
		t.Fatalf("rows = %s, want %s", strings.Join(got, ","), want)
	}
	// A quadrant with no project's task has no headings.
	if len(a.tasks.rows[1]) != 1 || a.tasks.rows[1][0].task != 0 || a.state.Tasks[4].ProjectID != "" {
		t.Fatalf("unassigned quadrant rows = %+v", a.tasks.rows[1])
	}
	for _, name := range []string{"Alpha", "Beta", "No project"} {
		if !tt.HasText(name) {
			t.Fatalf("heading %s missing", name)
		}
	}
	saveTaskShot(t, tt, "tasks-projects.png")

	// A captured task goes to the project chosen beside the field.
	click(t, tt, "Task project")
	tt.Advance(time.Second)
	option, ok := comboOption(tt, "Beta")
	if !ok {
		t.Fatal("project option missing")
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
	if a.tasks.Project != "b" {
		t.Fatalf("project click selected %q", a.tasks.Project)
	}
	typeField(t, tt, "New task", "beta two")
	tt.Key(0, ui.KeyEnter)
	if last := a.state.Tasks[len(a.state.Tasks)-1]; last.Title != "beta two" || last.ProjectID != "b" {
		t.Fatalf("captured task = %+v", last)
	}

	// The editor moves an unstarted task to another project, or to none.
	id := a.state.Tasks[0].ID
	a.editTask(id, 0)
	a.taskEdit.ProjectID = ""
	a.saveTask()
	if a.state.Task(id).ProjectID != "" {
		t.Fatal("project not cleared")
	}
	a.state.Task(id).Worktree = filepath.Join(t.TempDir(), "tree")
	a.state.Task(id).ProjectID = "a"
	a.editTask(id, 0)
	a.taskEdit.ProjectID = "b"
	a.saveTask()
	if a.state.Task(id).ProjectID != "a" {
		t.Fatal("a started task left its worktree's project")
	}
}

func TestTasksNativeScreens(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	a.tasks.View = 1
	a.state.Projects = []workspace.Project{{ID: "demo", Name: "Carrel", Root: t.TempDir()}}
	for i, title := range []string{"Fix reconnect after the laptop wakes", "Design the first-run experience", "Review the release notes", "Explore a compact terminal layout", "Windows 路径与中文任务回归测试"} {
		a.addTask(title, "", i%4, "")
	}
	a.state.Tasks[0].ProjectID = "demo"
	a.state.Tasks[0].Started = time.Now()
	a.tasks.ready = false
	a.showTasks()
	tt := newTester(t, a.view, 1440, 900)
	for _, mode := range []string{"dark", "light"} {
		a.state.Theme = mode
		publishFrame(tt)
		tt.Advance(time.Second)
		for _, label := range quadrantNames() {
			if !tt.HasText(label) {
				t.Fatalf("%s missing %s", mode, label)
			}
		}
		saveTaskShot(t, tt, "tasks-"+mode+".png")
	}
	if r, ok := tt.Find("Fix reconnect after the laptop wakes"); ok {
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Advance(time.Second)
		if !tt.HasText("Open workspace") && func() bool { _, ok := tt.AccessByRole(ui.RoleButton, "Open workspace"); return !ok }() {
			t.Fatal("hovered card shows no actions")
		}
		saveTaskShot(t, tt, "tasks-hover.png")
		tt.MoveTo(ui.Point{X: 0, Y: 0})
	}
	a.state.Theme = "dark"
	a.state.SidebarWidth = 440
	tt.Resize(1000, 640)
	tt.Advance(time.Second)
	if r, ok := tt.Find("Close tasks"); !ok || r.X+r.W > 1000 {
		t.Fatalf("header overflow: %+v", r)
	}
	saveTaskShot(t, tt, "tasks-compact.png")
	a.openTaskStart(a.state.Tasks[1].ID)
	publishFrame(tt)
	tt.Advance(time.Second)
	saveTaskShot(t, tt, "task-start.png")
	a.state.Projects = append(a.state.Projects, workspace.Project{ID: "second", Name: "Another project", Root: t.TempDir()})
	publishFrame(tt)
	click(t, tt, "Task project")
	tt.Advance(time.Second)
	saveTaskShot(t, tt, "task-project-picker.png")
	option, ok := tt.AccessByRole(ui.RoleListItem, "Another project")
	if !ok {
		t.Fatal("project option missing")
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
	if a.taskStart.ProjectID != "second" {
		t.Fatal("project choice not applied")
	}
}

func saveTaskShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	path := filepath.Join("..", "..", "artifacts", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestTaskPrepareReusesCheckoutAndRejectsMissing(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, p, _ := worktreeFixture(t)
	id := a.addTask("修复 中文 path", "details", 0, "")
	task := *a.state.Task(id)
	f := taskStartForm{Branch: taskBranch(task), Base: "HEAD"}
	first, err := prepareTaskWorktree(context.Background(), a.store.Dir, p, task, f)
	if err != nil {
		t.Fatal(err)
	}
	// Recovery from interruption before saving the task association.
	second, err := prepareTaskWorktree(context.Background(), a.store.Dir, p, task, f)
	if err != nil || first.Path != second.Path {
		t.Fatalf("duplicate worktree: %+v %v", second, err)
	}
	task.Worktree, task.ProjectID = first.Path, p.ID
	if err := os.WriteFile(filepath.Join(first.Path, "valuable.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	third, err := prepareTaskWorktree(context.Background(), a.store.Dir, p, task, f)
	if err != nil || third.Path != first.Path {
		t.Fatalf("retry lost edits: %+v %v", third, err)
	}
	if _, err = os.Stat(filepath.Join(first.Path, "valuable.txt")); err != nil {
		t.Fatal(err)
	}
	task.Worktree = filepath.Join(t.TempDir(), "missing")
	if _, err = prepareTaskWorktree(context.Background(), a.store.Dir, p, task, f); err == nil {
		t.Fatal("missing tree silently replaced")
	}
	task.ID, task.Worktree = "../outside", ""
	if _, err = prepareTaskWorktree(context.Background(), a.store.Dir, p, task, f); err == nil {
		t.Fatal("invalid allocation ID accepted")
	}
}

func TestTaskStartErrorsLeaveTaskPending(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, p, tt := worktreeFixture(t)
	id := a.addTask("Bad base", "", 0, "")
	exe, _ := os.Executable()
	a.state.AgentCommands = map[string]string{"Codex": `"` + exe + `" -test.run=TestTaskAgentProcess`}
	a.openTaskStart(id)
	a.taskStart.Base = "refs/heads/does-not-exist"
	a.startTask()
	a.startTask() // repeated clicks while preparing cannot queue another launch
	waitUI(t, tt, func() bool { return !a.taskStart.Busy })
	if a.taskStart.Error == "" || a.state.Task(id).Worktree != "" || !a.state.Task(id).Started.IsZero() {
		t.Fatalf("failure lost pending state: %+v %+v", a.taskStart, a.state.Task(id))
	}
	trees, err := gitrepo.Worktrees(a.ctx, p.Root)
	if err != nil || len(trees) != 1 || len(a.terminals) != 0 {
		t.Fatalf("failure allocated resources: %v %v", trees, err)
	}
	a.state.AgentCommands["Codex"] = "nonexistent-carrel-task-agent"
	a.taskStart.Base = "HEAD"
	a.startTask()
	waitUI(t, tt, func() bool { return !a.taskStart.Busy })
	if a.taskStart.Error == "" || a.state.Task(id).Worktree != "" {
		t.Fatal("missing executable created checkout")
	}
}

// The test executable is a deterministic agent substitute. Never contacts a model.
func TestTaskAgentProcess(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_TASK_TEST_OUTPUT")
	if out == "" {
		return
	}
	cwd, _ := os.Getwd()
	args := os.Args
	i := slices.Index(args, "--")
	if i >= 0 {
		args = args[i+1:]
	}
	data, _ := json.Marshal(struct {
		Cwd  string
		Args []string
	}{cwd, args})
	if err := os.WriteFile(out, data, 0600); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func TestTaskStartNativeAgentOnce(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	taskEnglish(t)
	a, p, tt := worktreeFixture(t)
	exe, _ := os.Executable()
	a.state.AgentCommands = map[string]string{"Codex": `"` + exe + `" -test.run=TestTaskAgentProcess`}
	out := filepath.Join(t.TempDir(), "invocation.json")
	t.Setenv("CARREL_TASK_TEST_OUTPUT", out)
	id := a.addTask("--help is task text", "中文\n'quoted' $(nothing) `literal`\nsecond line", 1, "")
	a.showTasks()
	publishFrame(tt)
	// A card shows its actions under the pointer.
	r, ok := tt.Find("--help is task text")
	if !ok {
		t.Fatal("task card missing")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	publishFrame(tt)
	click(t, tt, "Start")
	click(t, tt, "Create worktree & start")
	a.startTask()
	waitUI(t, tt, func() bool { return !a.taskStart.Busy })
	if a.taskStart.Error != "" {
		t.Fatal(a.taskStart.Error)
	}
	var invocation struct {
		Cwd  string
		Args []string
	}
	// Creation precedes the helper's write; wait for its complete JSON.
	waitUI(t, tt, func() bool {
		b, err := os.ReadFile(out)
		return err == nil && json.Unmarshal(b, &invocation) == nil
	})
	task := *a.state.Task(id)
	if len(invocation.Args) != 1 || invocation.Args[0] != task.Title+"\n\n"+task.Notes || !workspace.SamePath(invocation.Cwd, task.Worktree) {
		t.Fatalf("wrong prompt or cwd: %+v", invocation)
	}
	if task.Started.IsZero() || a.tasks.Open || len(a.terminals) != 1 || a.state.ActiveSession != task.TerminalID {
		t.Fatalf("task not selected: %+v", task)
	}
	a.showTasks()
	a.taskPrimary(id)
	a.bindTaskSession(task.TerminalID, "history-task")
	if a.state.Task(id).SessionID != "history-task" {
		t.Fatal("conversation association not retained")
	}
	if len(a.terminals) != 1 || a.tasks.Open {
		t.Fatal("open task launched another process")
	}
	a.setTaskDone(id, true)
	if _, err := os.Stat(task.Worktree); err != nil {
		t.Fatal("completion removed checkout")
	}
	trees, err := gitrepo.Worktrees(a.ctx, p.Root)
	if err != nil || len(trees) != 2 {
		t.Fatalf("duplicate checkout %v %v", trees, err)
	}
}

func TestTaskPromptArgumentBoundaries(t *testing.T) {
	ui.TakeTurn(t)
	exe, _ := os.Executable()
	prompt := "--not-an-option\n中文 'quotes' $(touch marker)"
	for _, agent := range defaultAgents {
		cmd, err := commandWithPrompt(agent, `"`+exe+`"`, "", workspace.Project{}, prompt)
		if err != nil || cmd[len(cmd)-1] != prompt {
			t.Fatalf("%s split prompt: %q %v", agent, cmd, err)
		}
	}
	cmd, err := commandWithPrompt("Pi", `"`+exe+`"`, "", workspace.Project{}, "@not-a-file")
	if err != nil || cmd[len(cmd)-1] != "\n@not-a-file" {
		t.Fatalf("Pi attachment ambiguity: %q %v", cmd, err)
	}
}

func TestTasksDoNotMarkHiddenTerminalSeen(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.ActiveSession = "hidden"
	a.focused = true
	a.tasks.Open = true
	a.live["hidden"] = &liveSession{Running: true, Status: agentStatus{State: "blocked"}}
	t.Cleanup(func() { clear(a.live) })
	a.markSeen()
	if a.live["hidden"].Status.Seen || a.watching("hidden") {
		t.Fatal("task board acknowledged hidden terminal")
	}
}

func TestTaskLaunchFailureRetryKeepsWorktree(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	taskEnglish(t)
	a, _, tt := worktreeFixture(t)
	bad := filepath.Join(t.TempDir(), "bad.exe")
	if err := os.WriteFile(bad, []byte("not an executable"), 0700); err != nil {
		t.Fatal(err)
	}
	a.state.AgentCommands = map[string]string{"Codex": `"` + bad + `"`}
	id := a.addTask("Retry a failed launch", "Keep edits", 0, "")
	a.openTaskStart(id)
	a.startTask()
	waitUI(t, tt, func() bool { return !a.taskStart.Busy })
	waitUI(t, tt, func() bool { return a.taskStart.Error != "" })
	if a.state.Task(id).Worktree == "" || !a.state.Task(id).Started.IsZero() {
		t.Fatalf("launch failure lost checkout: %+v %+v", a.taskStart, a.state.Task(id))
	}
	path := a.state.Task(id).Worktree
	if err := os.WriteFile(filepath.Join(path, "keep.txt"), []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	a.state.AgentCommands["Codex"] = `"` + exe + `" -test.run=TestTaskAgentProcess`
	out := filepath.Join(t.TempDir(), "out.json")
	t.Setenv("CARREL_TASK_TEST_OUTPUT", out)
	a.startTask()
	waitUI(t, tt, func() bool { return !a.taskStart.Busy })
	if a.taskStart.Error != "" || a.state.Task(id).Worktree != path {
		t.Fatalf("retry: %+v", a.taskStart)
	}
	if _, err := os.Stat(filepath.Join(path, "keep.txt")); err != nil {
		t.Fatal("retry lost edit")
	}
}

func TestTaskWindowsShimPreservesPrompt(t *testing.T) {
	ui.TakeTurn(t)
	if runtime.GOOS != "windows" {
		t.Skip("Windows shims")
	}
	dir := t.TempDir()
	batch, ps := filepath.Join(dir, "agent.cmd"), filepath.Join(dir, "agent.ps1")
	if err := os.WriteFile(batch, []byte("@echo UNSAFE_BATCH_SHIM\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ps, []byte("[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding\nConvertTo-Json -Compress -InputObject @($args)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prompt := "中文 'quoted' \"double\"\n$(Write-Output WRONG) & echo WRONG\n--switch"
	cmd, err := commandWithPrompt("Codex", `"`+batch+`"`, "", workspace.Project{}, prompt)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(cmd[0], cmd[1:]...).CombinedOutput()
	var args []string
	if err != nil || json.Unmarshal(out, &args) != nil || len(args) != 2 || args[1] != prompt {
		t.Fatalf("shim changed prompt: %s %v", out, err)
	}
}

func BenchmarkTasks(b *testing.B) {
	for _, count := range []int{0, 1000, 10000} {
		for _, open := range []bool{false, true} {
			b.Run(fmt.Sprintf("%d/open=%t", count, open), func(b *testing.B) {
				taskEnglish(b)
				a := testApp(b)
				for i := range count {
					a.state.Tasks = append(a.state.Tasks, workspace.Task{ID: fmt.Sprint(i), Title: fmt.Sprintf("Task %d — native task board performance", i), Quadrant: i % 4})
				}
				a.tasks.Open = open
				tt := newTester(b, a.view, 1440, 900)
				tt.Advance(time.Second)
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					tt.Frame()
				}
			})
		}
	}
}
