package desktop

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/hc"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestLocalStopMenuWaitsAndKeepsNavigation(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	for _, core := range []bool{false, true} {
		name := "local"
		if core {
			name = "core"
		}
		t.Run(name, func(t *testing.T) {
			var a *App
			if core {
				if os.Getenv("CARREL_TEST_HC") != "1" {
					t.Skip("requires controlled core")
				}
				a, _ = coreApp(t, t.TempDir())
			} else {
				a = testApp(t)
				a.state.LocalTerminals = true
				go a.monitorProcesses()
			}
			a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
			if runtime.GOOS != "windows" {
				a.state.Shell = []string{"/bin/sh"}
			}
			p := workspace.Project{ID: workspace.ID(), Name: "local menu", Root: shellDir(t)}
			a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
			s, err := a.spawnShell(p)
			if err != nil {
				t.Fatal(err)
			}
			a.state.ActiveSession = s.ID
			tt := newTester(t, a.view, 1000, 700)
			l := a.live[s.ID]
			waitUI(t, tt, func() bool { return core && l.Address != "" || !core && l.localProcess.PID > 0 })
			a.stopLocalTerminal(s.ID, false)
			a.stopLocalTerminal(s.ID, false)
			// Navigation after the click belongs to the user, not the callback.
			a.state.ActiveSession = "another-selection"
			waitUI(t, tt, func() bool { return !a.lifecycle[s.ID] })
			tt.Advance(time.Second)
			for _, node := range tt.AccessAll() {
				if strings.HasPrefix(node.Name, Tf("Terminal tab %s", "")) {
					t.Fatalf("closed terminal retained its tab: %s", node.Name)
				}
			}
			if a.message != "" || a.state.ActiveSession != "another-selection" {
				t.Fatalf("stop/navigation: %s / %s", a.message, a.state.ActiveSession)
			}
			if slices.ContainsFunc(a.terminals, func(s2 workspace.Session) bool { return s2.ID == s.ID }) || a.state.Session(s.ID) == nil || directorySession(t, a, s.ID).State != "stopped" {
				t.Fatal("tab close did not retain stopped history")
			}
			a.restartSession(s.ID)
			tid := a.state.ActiveSession
			next := a.live[tid]
			if next == nil || tid == s.ID {
				t.Fatal("local restart did not select a new terminal")
			}
			waitUI(t, tt, func() bool { return core && next.Address != "" || !core && next.localProcess.PID > 0 })
			a.closeSession(s.ID)
			waitUI(t, tt, func() bool { return !a.lifecycle[tid] })
			if a.state.ActiveSession != s.ID || a.live[s.ID] == nil || !a.live[s.ID].History {
				t.Fatal("Stop process did not show history")
			}
			// Close the selected running tab through the actual button too.
			a.restartSession(s.ID)
			tid = a.state.ActiveSession
			next = a.live[tid]
			if next == nil {
				t.Fatal("restart did not create a terminal")
			}
			waitUI(t, tt, func() bool { return core && next.Address != "" || !core && next.localProcess.PID > 0 })
			click(t, tt, Tf("Close terminal %s", a.terminalTitle(tid, Tf("Terminal %d", 1))))
			waitUI(t, tt, func() bool { return !a.lifecycle[tid] && !slices.Contains(a.projectTabs(), tid) })
			tt.Advance(time.Second)
			if _, ok := tt.Find(Tf("Terminal tab %s", Tf("Terminal %d", 0))); ok {
				t.Fatal("closed selected terminal left a Terminal 0 tab")
			}
		})
	}
}

func runStop(t *testing.T, tt *ui.Tester, h phoneHost, op remote.Operation) (remote.OperationResult, error) {
	t.Helper()
	type result struct {
		value remote.OperationResult
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		value, err := h.stopSession(ctx, op, func() bool { return true })
		ch <- result{value, err}
	}()
	var got result
	done := false
	waitUIFor(t, tt, 12*time.Second, func() bool {
		if done {
			return true
		}
		select {
		case got = <-ch:
			done = true
		default:
		}
		return done
	})
	return got.value, got.err
}

func TestRemoteStopLocalProcessAndRetainedHistory(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	a.state.LocalTerminals = true
	if runtime.GOOS == "windows" {
		a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile", "-Command", "Write-Output 'LOCAL_STOP_MARKER'; while ($true) { Start-Sleep -Seconds 1 }"}
	}
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "stop fixture"}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.state.ActiveSession = "keep-selection"
	go a.monitorProcesses()
	s, err := a.spawnShell(p)
	if err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 900, 600)
	l := a.live[s.ID]
	waitUI(t, tt, func() bool { return l.localProcess.PID > 0 })
	if runtime.GOOS == "windows" {
		waitUI(t, tt, func() bool { return strings.Contains(l.Term.Text(), "LOCAL_STOP_MARKER") })
	}
	e := directorySession(t, a, s.ID)
	result, err := runStop(t, tt, phoneHost{a}, remote.Operation{Action: "stop", SessionID: e.ID, RunID: e.RunID})
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionID != s.ID || a.state.ActiveSession != "keep-selection" {
		t.Fatalf("result/selection: %+v %s", result, a.state.ActiveSession)
	}
	history := a.historyPending[s.ID]
	if len(history) == 0 {
		history, _ = a.store.History(s.ID)
	}
	if a.state.Session(s.ID) == nil || len(history) == 0 {
		t.Fatal("stopped shell or snapshot was lost")
	}
	if directorySession(t, a, s.ID).State != "stopped" {
		t.Fatal("not stopped")
	}
	// Restoring the same stable record creates a new run. A late old stop must
	// fail without touching that new terminal.
	a.restartSession(s.ID)
	next := directorySession(t, a, s.ID)
	if next.RunID == e.RunID || next.RunID == "" {
		t.Fatal("resume did not change run")
	}
	if _, err = runStop(t, tt, phoneHost{a}, remote.Operation{Action: "stop", SessionID: s.ID, RunID: e.RunID}); err == nil || err.Error() != "stale_session_run" {
		t.Fatalf("late stop: %v", err)
	}
	if directorySession(t, a, s.ID).RunID != next.RunID {
		t.Fatal("old stop changed resumed process")
	}
	// Inject a delayed exit observation, after the real close. The UI must
	// show unknown until observation completes; a timeout never replays Kill.
	_, running := a.operationTerminal(s.ID)
	waitUI(t, tt, func() bool { return running.localProcess.PID > 0 })
	observeGate := make(chan struct{})
	releaseObservation := sync.OnceFunc(func() { close(observeGate) })
	defer releaseObservation()
	observer := func(pid int, started time.Time) (func(context.Context) error, func(), error) {
		wait, release, err := observeProcessExit(pid, started)
		return func(ctx context.Context) error {
			select {
			case <-observeGate:
				return wait(ctx)
			case <-ctx.Done():
				return ctx.Err()
			}
		}, release, err
	}
	timedOut := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		_, err := (phoneHost{a}).stopSessionObserved(ctx, remote.Operation{Action: "stop", SessionID: s.ID, RunID: next.RunID}, func() bool { return true }, observer)
		timedOut <- err
	}()
	var timeoutErr error
	finished := false
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case timeoutErr = <-timedOut:
			finished = true
		default:
		}
		return finished
	})
	if !errors.Is(timeoutErr, remote.ErrOutcomeUnknown) || directorySession(t, a, s.ID).State != "unknown" {
		t.Fatalf("unconfirmed stop: %v / %+v", timeoutErr, directorySession(t, a, s.ID))
	}
	releaseObservation()
	waitUI(t, tt, func() bool { return directorySession(t, a, s.ID).State == "stopped" })
}

func TestRemoteStopCoreIncludesNewChildren(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires controlled core and terminal library")
	}
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "core stop fixture"}
	a.state.Projects = []workspace.Project{p}
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	if runtime.GOOS != "windows" {
		a.state.Shell = []string{"/bin/sh"}
	}
	s, err := a.spawnShell(p)
	if err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 900, 600)
	waitUI(t, tt, func() bool { return a.live[s.ID].Address != "" })
	parent := a.live[s.ID].Address
	e := directorySession(t, a, s.ID)
	var preview []remote.RunTarget
	var previewErr error
	done := make(chan struct{})
	go func() {
		preview, previewErr = (phoneHost{a}).StopPreview(context.Background(), s.ID, e.RunID)
		close(done)
	}()
	waitUI(t, tt, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	if previewErr != nil || len(preview) != 1 {
		t.Fatalf("preview: %+v %v", preview, previewErr)
	}
	// These children did not exist when the preview was confirmed.
	var children []hc.Terminal
	for _, outlive := range []bool{false, true} {
		var child hc.Terminal
		err := c.Call(context.Background(), "terminal.run", map[string]any{"parent": parent, "outlive_parent": outlive, "argv": a.state.Shell, "cwd": p.Root, "labels": a.coreLabels()}, &child)
		if err != nil {
			t.Fatal(err)
		}
		children = append(children, child)
		t.Cleanup(func() { a.discard(c, child.Address, true) })
		childID := workspace.ID()
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: childID, ProjectID: p.ID, ParentID: s.ID, Name: "child", Agent: "Shell", Cwd: p.Root})
		live := &liveSession{Running: true, SessionID: childID, Created: time.Now()}
		if err := a.attachCore(childID, live, child); err != nil {
			t.Fatal(err)
		}
	}
	// A fresh preview labels the exception explicitly. Execution below still
	// uses the old one-child preview to prove the new child is covered.
	previewReady := make(chan struct{})
	var expanded []remote.RunTarget
	go func() {
		expanded, previewErr = (phoneHost{a}).StopPreview(context.Background(), s.ID, e.RunID)
		close(previewReady)
	}()
	waitUI(t, tt, func() bool {
		select {
		case <-previewReady:
			return true
		default:
			return false
		}
	})
	exceptions := 0
	for _, item := range expanded {
		if item.OutliveParent {
			exceptions++
		}
	}
	if previewErr != nil || len(expanded) != 3 || exceptions != 1 {
		t.Fatalf("expanded scope: %+v %v", expanded, previewErr)
	}
	if _, err := runStop(t, tt, phoneHost{a}, remote.Operation{Action: "stop", SessionID: s.ID, RunID: e.RunID, Scope: preview}); err != nil {
		t.Fatal(err)
	}
	child, err := c.Get(context.Background(), children[0].Address)
	var missing *hc.Error
	removedAfterExit := errors.As(err, &missing) && missing.Data.Kind == "not_found"
	if !removedAfterExit && (err != nil || child.State != "finished") {
		t.Fatalf("new child not stopped: %+v %v", child, err)
	}
	survivor, err := c.Get(context.Background(), children[1].Address)
	if err != nil || survivor.State != "live" {
		t.Fatalf("outlive-parent exception: %+v %v", survivor, err)
	}
}

func runOperation(t *testing.T, tt *ui.Tester, h phoneHost, op remote.Operation) (remote.OperationResult, error) {
	t.Helper()
	type answer struct {
		result remote.OperationResult
		err    error
	}
	done := make(chan answer, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := h.Operate(ctx, op, func() bool { return true })
		done <- answer{r, err}
	}()
	var got answer
	finished := false
	waitUIFor(t, tt, 12*time.Second, func() bool {
		if finished {
			return true
		}
		select {
		case got = <-done:
			finished = true
		default:
		}
		return finished
	})
	return got.result, got.err
}

func TestRemoteCreateCheckoutAndConcurrentRestart(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	a.state.LocalTerminals = true
	if runtime.GOOS == "windows" {
		a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	}
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "create fixture"}
	w := workspace.Worktree{ProjectID: p.ID, Path: shellDir(t), Branch: "fixture"}
	a.state.Projects = []workspace.Project{p}
	a.state.Worktrees = []workspace.Worktree{w}
	a.state.ActiveProject, a.state.ActiveSession = p.ID, "keep-selection"
	go a.monitorProcesses()
	tt := newTester(t, a.view, 900, 600)
	h := phoneHost{a}
	create := remote.Operation{Action: "create", Project: p.ID, Checkout: workspace.CheckoutKey(p.ID, w.Path), Agent: "Shell"}
	created, err := runOperation(t, tt, h, create)
	if err != nil {
		t.Fatal(err)
	}
	e := directorySession(t, a, created.SessionID)
	if e.Path != w.Path || e.RunID == "" || a.state.ActiveSession != "keep-selection" {
		t.Fatalf("create: %+v / %s", e, a.state.ActiveSession)
	}
	if _, err := runStop(t, tt, h, remote.Operation{Action: "stop", SessionID: e.ID, RunID: e.RunID}); err != nil {
		t.Fatal(err)
	}
	originalCommand := append([]string(nil), a.state.Session(e.ID).Command...)
	a.state.Shell = []string{"a-new-shell-config-must-not-replace-the-original-command"}
	var results [2]remote.OperationResult
	var errs [2]error
	done := make(chan int, 2)
	for i := range 2 {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			results[i], errs[i] = h.Operate(ctx, remote.Operation{Action: "restart", SessionID: e.ID}, func() bool { return true })
			done <- i
		}()
	}
	count := 0
	waitUIFor(t, tt, 12*time.Second, func() bool {
		select {
		case <-done:
			count++
		default:
		}
		return count == 2
	})
	success, conflicts := 0, 0
	for i, err := range errs {
		if err == nil {
			success++
			if results[i].SessionID != e.ID || results[i].RunID == e.RunID {
				t.Fatal(results[i])
			}
		} else if err.Error() == "session_busy" {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflicts != 1 || a.state.ActiveSession != "keep-selection" {
		t.Fatalf("success=%d conflicts=%d selection=%s", success, conflicts, a.state.ActiveSession)
	}
	_, resumed := a.operationTerminal(e.ID)
	if resumed == nil || len(originalCommand) == 0 {
		t.Fatal("restart lost original shell command")
	}
}

func TestRemoteLifecycleRejectsMissingTargetsAndCLI(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir(), Name: "missing fixture"}
	a.state.Projects = []workspace.Project{p}
	a.state.AgentCommands = map[string]string{"Codex": "carrel-fixture-command-that-does-not-exist"}
	a.state.Sessions = []workspace.Session{
		{ID: "missing-dir", ProjectID: p.ID, Agent: "Shell", Cwd: p.Root + "/missing", Origin: "terminal"},
		{ID: "resume", ProjectID: p.ID, Agent: "Codex", ExternalID: "existing-conversation", Cwd: p.Root},
	}
	tt := newTester(t, a.view, 900, 600)
	for _, op := range []remote.Operation{
		{Action: "create", Project: "missing", Checkout: "missing", Agent: "Shell"},
		{Action: "create", Project: p.ID, Checkout: "gone", Agent: "Shell"},
		{Action: "create", Project: p.ID, Checkout: workspace.CheckoutKey(p.ID, ""), Agent: "Codex"},
		{Action: "restart", SessionID: "missing-dir"},
		{Action: "resume", SessionID: "resume"},
		{Action: "restart", SessionID: "resume"},
		{Action: "resume", SessionID: "missing-dir"},
	} {
		if _, err := runOperation(t, tt, phoneHost{a}, op); err == nil {
			t.Fatalf("accepted missing target: %+v", op)
		}
		if len(a.live) != 0 || len(a.terminals) != 0 {
			t.Fatal("failed action created a terminal")
		}
	}
}

func TestRemoteResumeCLIRejectsConversation(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	fixture := buildFixture(t) // exits 2 without --store; never contacts a model
	for _, backend := range []string{"local", "core"} {
		t.Run(backend, func(t *testing.T) {
			var a *App
			if backend == "core" {
				if os.Getenv("CARREL_TEST_HC") != "1" {
					t.Skip("requires controlled core")
				}
				a, _ = coreApp(t, t.TempDir())
			} else {
				a = testApp(t)
				a.state.LocalTerminals = true
			}
			p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "resume failure"}
			a.state.Projects = []workspace.Project{p}
			a.state.AgentCommands = map[string]string{"Codex": fixture}
			a.state.Sessions = []workspace.Session{{ID: "resume", ProjectID: p.ID, Agent: "Codex", ExternalID: "nonexistent", Cwd: p.Root}}
			a.state.ActiveSession = "keep-selection"
			tt := newTester(t, a.view, 900, 600)
			if _, err := runOperation(t, tt, phoneHost{a}, remote.Operation{Action: "resume", SessionID: "resume"}); err == nil {
				if a.core != nil {
					_, live := a.operationTerminal("resume")
					if live != nil {
						actual, getErr := a.core.Get(context.Background(), live.Address)
						t.Logf("early startup state=%s pid=%v code=%v text=%q error=%v", actual.State, actual.PID, actual.ExitCode, live.Term.Text(), getErr)
					}
				}
				t.Fatal("CLI rejection reported as resumed")
			}
			if a.state.ActiveSession != "keep-selection" || len(a.terminals) != 1 {
				t.Fatal("resume failure navigated or silently started another conversation")
			}
		})
	}
}

func TestRemoteCreateRespectsRunningLimit(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir(), Name: "capacity"}
	a.state.Projects = []workspace.Project{p}
	for range 16 {
		fixtureTerminal(t, a, p)
	}
	tt := newTester(t, a.view, 900, 600)
	_, err := runOperation(t, tt, phoneHost{a}, remote.Operation{Action: "create", Project: p.ID, Checkout: workspace.CheckoutKey(p.ID, ""), Agent: "Shell"})
	if err == nil || len(a.live) != 16 {
		t.Fatalf("limit: %v; live=%d", err, len(a.live))
	}
}

func TestRemoteCreateReportsAsynchronousBackendFailure(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires controlled core and terminal library")
	}
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "offline core"}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveSession = "keep-selection"
	_ = c.Close()
	tt := newTester(t, a.view, 900, 600)
	r, err := runOperation(t, tt, phoneHost{a}, remote.Operation{Action: "create", Project: p.ID, Checkout: workspace.CheckoutKey(p.ID, ""), Agent: "Shell"})
	if err == nil {
		t.Fatalf("allocation mistaken for startup: %+v", r)
	}
	if a.state.ActiveSession != "keep-selection" {
		t.Fatal("failed start navigated")
	}
}

func TestRemoteStopDisconnectedBackendIsUnknown(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires controlled core and terminal library")
	}
	a, c := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Root: shellDir(t), Name: "disconnected stop"}
	a.state.Projects = []workspace.Project{p}
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	if runtime.GOOS != "windows" {
		a.state.Shell = []string{"/bin/sh"}
	}
	s, err := a.spawnShell(p)
	if err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 900, 600)
	waitUI(t, tt, func() bool { return a.live[s.ID].Address != "" })
	e := directorySession(t, a, s.ID)
	address := a.live[s.ID].Address
	// Independent observer survives the simulated loss and cleans only this
	// test's captured address; it never touches other terminals on the core.
	observer, err := hc.Connect(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	defer a.discard(observer, address, true)
	_ = c.Close()
	_, err = runStop(t, tt, phoneHost{a}, remote.Operation{Action: "stop", SessionID: e.ID, RunID: e.RunID})
	if err == nil {
		t.Fatal("disconnected backend reported stopped")
	}
	tm, getErr := observer.Get(context.Background(), address)
	if getErr != nil || tm.State != "live" {
		t.Fatalf("disconnect killed the process: %+v %v", tm, getErr)
	}
}
