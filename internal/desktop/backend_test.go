package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// shellDir is a working directory for a real shell. A user's shell profile
// may leave detached programs in it after the shell ends, so its removal is
// best effort rather than a test failure.
func shellDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "carrel-shell-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 20 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}

func TestMatchShellClaimsInOrder(t *testing.T) {
	ui.TakeTurn(t)
	now := time.Now()
	starts := map[int]time.Time{10: now.Add(-500 * time.Millisecond), 11: now.Add(time.Second), 12: now.Add(2 * time.Second), 13: now.Add(time.Second)}
	procs := []agentproc.Process{
		{PID: 10, Parent: 1, Name: "pwsh.exe"},    // started before the terminal
		{PID: 11, Parent: 1, Name: "pwsh.exe"},    // the first terminal's
		{PID: 12, Parent: 1, Name: "PWSH.EXE"},    // the second terminal's
		{PID: 13, Parent: 1, Name: "git.exe"},     // not a shell
		{PID: 14, Parent: 99, Name: "pwsh.exe"},   // not our child
		{PID: 15, Parent: 1, Name: "conhost.exe"}, // the pseudo console
	}
	start := func(pid int) time.Time { return starts[pid] }
	claimed := map[int]bool{}
	first, _ := matchShell(1, procs, []string{"pwsh.exe"}, claimed, now, start)
	claimed[first] = true
	second, _ := matchShell(1, procs, []string{"pwsh.exe"}, claimed, now, start)
	if first != 11 || second != 12 {
		t.Fatalf("matched %d, %d", first, second)
	}
}

func TestShellCommandKeepsOriginalConfiguration(t *testing.T) {
	ui.TakeTurn(t)
	configured := []string{"custom-shell", "--flag"}
	command := shellCommand(configured)
	configured[0] = "changed-shell"
	if command[0] != "custom-shell" || command[1] != "--flag" {
		t.Fatal("session shares the mutable shell configuration")
	}
	if runtime.GOOS != "windows" {
		t.Setenv("SHELL", "/custom/login-shell")
		command = shellCommand(nil)
		t.Setenv("SHELL", "/another/shell")
		if len(command) != 2 || command[0] != "/custom/login-shell" || command[1] != "-l" {
			t.Fatalf("default login shell was not captured: %q", command)
		}
	}
}

// buildFixture builds the local codex stand-in: a process named codex that
// waits for Enter. It never contacts a model.
func buildFixture(t *testing.T) string {
	t.Helper()
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", out, "carrel/tools/agentfixture")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, b)
	}
	return out
}

func runFixture(tt *ui.Tester, fixture, store string) {
	if runtime.GOOS == "windows" {
		tt.Type("& '" + fixture + "' --store '" + store + "'")
	} else {
		tt.Type("'" + fixture + "' --store '" + store + "'")
	}
	tt.Key(0, ui.KeyEnter)
}

func detected(a *App, id, name string) func() bool {
	return func() bool { l := a.live[id]; return l != nil && l.Detected.Name == name }
}

func TestLocalTerminalDetectsAgent(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	fixture := buildFixture(t)
	a := testApp(t)
	go a.monitorProcesses()
	p := workspace.Project{ID: workspace.ID(), Name: "本地", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	if runtime.GOOS == "windows" {
		a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	}
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	id := a.state.ActiveSession
	term := a.live[id].Term
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("local terminal: %q", term.Text())
			procs, err := agentproc.Snapshot()
			t.Logf("process snapshot: %v; self=%d", err, os.Getpid())
			for _, p := range procs {
				if p.Parent == os.Getpid() || strings.Contains(p.Name, "codex") || strings.Contains(p.Name, "bash") || strings.Contains(p.Name, "zsh") {
					t.Logf("process: %+v", p)
				}
			}
		}
	})
	// The first PowerShell/.NET startup on a fresh Windows runner can
	// exceed the normal UI deadline while other packages build and test.
	waitUIFor(t, tt, 30*time.Second, func() bool { return strings.Contains(term.Text(), "PS ") || strings.Contains(term.Text(), "$") })
	runFixture(tt, fixture, t.TempDir())
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_FIXTURE_READY") })
	waitUI(t, tt, detected(a, id, "Codex"))
	if len(a.state.Sessions) != 1 || a.live[id].SessionID != a.state.Sessions[0].ID {
		t.Fatalf("agent in a local shell not recorded: %+v", a.state.Sessions)
	}
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, detected(a, id, ""))
}

func coreApp(t *testing.T, dir string) (*App, *hc.Client) {
	t.Helper()
	store, state, err := workspace.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(store, state)
	t.Cleanup(a.shutdown)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := hc.Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	// The core keeps terminals after their window: a test's go with it.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		terms, _ := c.List(ctx, a.coreLabels(), true)
		for _, term := range terms {
			_ = c.Kill(ctx, term.Address)
			_ = c.Remove(ctx, term.Address)
		}
	})
	terms, err := c.List(ctx, a.coreLabels(), true)
	if err != nil {
		t.Fatal(err)
	}
	go a.monitorProcesses()
	a.coreReady(c, terms)
	return a, c
}

func TestCoreTerminalsOutliveTheWindow(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_HC=1 and MYGO_GHOSTTY_VT")
	}
	fixture := buildFixture(t)
	root := shellDir(t)
	dir := t.TempDir()
	a, c := coreApp(t, dir)
	filter := a.coreLabels()
	ctx := context.Background()
	t.Cleanup(func() {
		items, _ := c.List(ctx, filter, true)
		for _, item := range items {
			a.discard(c, item.Address, true)
		}
	})

	p := workspace.Project{ID: workspace.ID(), Name: "核心", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	id := a.state.ActiveSession
	term := a.live[id].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") || strings.Contains(term.Text(), "$") })
	tt.Type("echo CORE_TERMINAL_MARKER")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "CORE_TERMINAL_MARKER") >= 2 })
	runFixture(tt, fixture, t.TempDir())
	waitUI(t, tt, detected(a, id, "Codex"))
	sid := a.live[id].SessionID
	address := a.live[id].Address
	if sid == "" || address == "" {
		t.Fatal("core terminal not detected or not bound")
	}
	waitUI(t, tt, func() bool { tm, err := c.Get(ctx, address); return err == nil && tm.Labels[labelSession] == sid })

	// Closing the window detaches: the program keeps running in the core.
	a.shutdown()
	if tm, err := c.Get(ctx, address); err != nil || tm.State != "live" {
		t.Fatalf("closing the window ended the terminal: %+v %v", tm, err)
	}

	b, _ := coreApp(t, dir)
	tt2 := newTester(t, b.view, 1200, 700)
	if len(b.terminals) != 1 || b.terminals[0].ID != id || b.terminals[0].ProjectID != p.ID {
		t.Fatalf("tab not restored: %+v", b.terminals)
	}
	if b.state.ActiveSession != id {
		t.Fatalf("restored terminal not shown: %q", b.state.ActiveSession)
	}
	restored := b.live[id]
	waitUI(t, tt2, func() bool { return strings.Contains(restored.Term.Text(), "CORE_TERMINAL_MARKER") })
	if restored.SessionID != sid {
		t.Fatalf("conversation binding lost: %q", restored.SessionID)
	}
	waitUI(t, tt2, detected(b, id, "Codex"))
	if restored.SessionID != sid || len(b.state.Sessions) != 1 {
		t.Fatalf("reattach duplicated the conversation: %+v", b.state.Sessions)
	}

	// Closing the tab ends the terminal and removes its record.
	b.closeTerminal(id)
	waitUI(t, tt2, func() bool { items, err := c.List(ctx, filter, true); return err == nil && len(items) == 0 })
}

func TestAgentDeskTerminalsComeBack(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_HC=1 and MYGO_GHOSTTY_VT")
	}
	base := t.TempDir()
	legacy, dir := filepath.Join(base, "AgentDesk"), filepath.Join(base, "Carrel")
	p := workspace.Project{ID: workspace.ID(), Name: "旧项目", Root: shellDir(t)}
	state := workspace.DefaultState()
	state.Projects = []workspace.Project{p}
	old := &workspace.Store{Dir: legacy}
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := old.Save(state); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := hc.Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// A terminal as AgentDesk labeled it.
	id := workspace.ID()
	shell := []string{"cmd.exe"}
	if runtime.GOOS != "windows" {
		shell = []string{"sh"}
	}
	term, err := c.Run(ctx, hc.RunOptions{Argv: shell, Cwd: p.Root, Labels: map[string]string{labelLegacy: storeKey(legacy), labelLegacy + ".id": id, labelLegacy + ".project": p.ID, labelLegacy + ".agent": "Shell", labelLegacy + ".name": "旧终端"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Kill(ctx, term.Address)
		_ = c.Remove(ctx, term.Address)
	})

	if moved, err := workspace.Adopt(dir, legacy); err != nil || !moved {
		t.Fatal(moved, err)
	}
	if err := adoptCore(ctx, c, legacyKeys(dir, legacy), storeKey(dir)); err != nil {
		t.Fatal(err)
	}
	a, _ := coreApp(t, dir)
	if len(a.terminals) != 1 || a.terminals[0].ID != id || a.terminals[0].ProjectID != p.ID || a.terminals[0].Name != "旧终端" {
		t.Fatalf("AgentDesk's terminal not brought back: %+v", a.terminals)
	}
	got, err := c.Get(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	for k := range got.Labels {
		if strings.HasPrefix(k, labelLegacy) {
			t.Fatalf("AgentDesk's label left: %v", got.Labels)
		}
	}
}

func TestLocalTerminalCtrlCInterrupts(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" || runtime.GOOS != "windows" {
		t.Skip("requires native terminal library on Windows")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "本地", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	term := a.live[a.state.ActiveSession].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") })
	tt.Type("ping -t 127.0.0.1")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "127.0.0.1") >= 4 })
	tt.Key(ui.Ctrl, ui.KeyC)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "Control-C") })
}
