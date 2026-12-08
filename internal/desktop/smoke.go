package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"time"

	"carrel/internal/agents"
	"carrel/internal/appupdate"
	"carrel/internal/i18n"
	"carrel/internal/usage"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
)

// startSmoke exercises a real native window and PTY. It never starts an agent.
func (a *App) startSmoke(dir string) {
	started := time.Now()
	_ = os.MkdirAll(dir, 0700)
	p := a.currentProject()
	if p == nil {
		a.notify(T("The self-test needs --project"))
		return
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Cwd: p.Root, Name: "Native terminal verification", Agent: "Shell", Created: time.Now(), Updated: time.Now()}
	// Let MyGo's native terminal choose its own shell so ConPTY keeps the
	// standard handles. The smoke command is sent after the first frame.
	a.state.LocalTerminals = true
	if err := a.launch(s, *p); err != nil {
		_ = os.WriteFile(filepath.Join(dir, "error.txt"), []byte(err.Error()), 0600)
		a.win.Close()
		return
	}
	a.state.Sessions = append(a.state.Sessions, s)
	a.state.ActiveSession = s.ID
	a.win.Show()
	t := a.live[s.ID].Term
	go func() {
		time.Sleep(1200 * time.Millisecond)
		// A Windows launcher can hide the first ShowWindow via STARTUPINFO.
		// Exercise an actually visible native surface after its first frame.
		a.win.ShowInactive()
		a.win.Restore()
		t.Send([]byte("echo CARREL_NATIVE_PTY_OK\r"))
		deadline := time.Now().Add(12 * time.Second)
		ok := false
		for time.Now().Before(deadline) {
			time.Sleep(150 * time.Millisecond)
			text := t.Text()
			if strings.Count(text, "CARREL_NATIVE_PTY_OK") >= 2 {
				ok = true
				break
			}
		}
		readyMilliseconds := time.Since(started).Milliseconds()
		// The real alert path: notification, taskbar and badge, then cleared.
		// Background updates must be delivered without a paint while minimized.
		a.win.Minimize()
		minimized := a.win.IsMinimized()
		badge := make(chan int, 1)
		a.post(func() {
			a.focused = false
			a.setStatus(s.ID, a.live[s.ID], agentStatus{State: "blocked", Kind: "question", Msg: T("Carrel self-test")})
			if !a.win.IsMinimized() {
				badge <- -2
				return
			}
			badge <- a.badge
		})
		attention := -1
		select {
		case attention = <-badge:
		case <-time.After(5 * time.Second):
		}
		time.Sleep(time.Second)
		a.post(func() { a.setStatus(s.ID, a.live[s.ID], agentStatus{}) })
		a.win.Restore()
		a.win.Invalidate()
		time.Sleep(5 * time.Second)
		png, err := a.win.CapturePage()
		if err == nil {
			_ = os.WriteFile(filepath.Join(dir, "native-window.png"), png, 0600)
		}
		appearanceOK := a.smokeAppearance(dir, s.ID, t)
		taskTrackingOK := false
		if os.Getenv("CARREL_SMOKE_TASKS") == "1" {
			ready := make(chan struct{})
			var tracked string
			a.post(func() {
				for i, title := range []string{"Fix terminal reconnect", "Plan the next release", "Review documentation", "Explore a compact layout"} {
					id := a.addTask(title, "Native UI verification", i, p.ID)
					if i == 0 {
						tracked = id
						task := a.state.Task(id)
						task.TerminalID, task.Started = s.ID, time.Now()
					}
				}
				a.showTasks()
				a.setStatus(s.ID, a.live[s.ID], agentStatus{State: "working"})
				a.setStatus(s.ID, a.live[s.ID], agentStatus{State: "blocked", Kind: "permission"})
				close(ready)
			})
			select {
			case <-ready:
			case <-time.After(5 * time.Second):
			}
			time.Sleep(time.Second)
			if board, e := a.win.CapturePage(); e == nil {
				_ = os.WriteFile(filepath.Join(dir, "native-tasks.png"), board, 0600)
			}
			checked := make(chan bool, 1)
			a.post(func() {
				task := a.state.Task(tracked)
				waiting := task != nil && task.Status == "waiting"
				a.setStatus(s.ID, a.live[s.ID], agentStatus{State: "done"})
				checked <- waiting && task.Status == "review" && !task.Done && len(task.History) == 3
			})
			select {
			case taskTrackingOK = <-checked:
			case <-time.After(5 * time.Second):
			}
		}
		chatOK, activityOK, nativeAgentsOK := false, false, false
		if os.Getenv("CARREL_SMOKE_CHAT") == "1" {
			chatOK = a.smokeChat(dir, s.ID)
			if chatOK {
				activityOK = a.smokeAgentActivity(dir, s.ID)
			}
			if os.Getenv("CARREL_SMOKE_NATIVE_AGENTS") == "1" {
				nativeAgentsOK = a.smokeNativeAgents(dir, s.ID)
			}
		}
		var mem runtime.MemStats
		if os.Getenv("CARREL_SMOKE_USAGE") == "1" {
			// Uses the installed agents' local logs only, never runs an agent.
			ready := make(chan struct{})
			a.post(func() {
				// Discovery remains isolated to smoke fixtures. Only this explicit
				// opt-in analytics check reads the installed providers' real logs.
				a.usage.index = usage.New(agents.DefaultRoots(), filepath.Join(a.store.Dir, "usage", "index"))
				a.showUsage()
				close(ready)
			})
			select {
			case <-ready:
			case <-time.After(5 * time.Second):
			}
			for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); {
				loaded := make(chan bool, 1)
				a.post(func() { loaded <- a.usage.Loaded && !a.usage.Busy })
				select {
				case ok := <-loaded:
					if ok {
						goto usageReady
					}
				case <-time.After(time.Second):
				}
				time.Sleep(100 * time.Millisecond)
			}
		usageReady:
			time.Sleep(200 * time.Millisecond)
			if shot, e := a.win.CapturePage(); e == nil {
				_ = os.WriteFile(filepath.Join(dir, "native-usage.png"), shot, 0600)
			}
			done := make(chan struct{})
			a.post(func() {
				b, _ := json.MarshalIndent(map[string]any{"loaded": a.usage.Loaded, "sources": len(a.usage.data.Sources), "files": a.usage.data.Stats.Files, "requests": a.usage.report.Total.Requests, "diagnostics": len(a.usage.data.Diagnostics), "scan": a.usage.data.Stats}, "", "  ")
				go func() { _ = os.WriteFile(filepath.Join(dir, "usage-smoke.json"), b, 0600); close(done) }()
			})
			select {
			case <-done:
			case <-time.After(time.Second):
			}
		}
		if os.Getenv("CARREL_SMOKE_DAILY_USAGE") == "1" {
			a.smokeDailyUsage(dir)
		}
		if os.Getenv("CARREL_SMOKE_ABOUT") == "1" {
			a.smokeAbout(dir)
		}
		runtime.ReadMemStats(&mem)
		report := map[string]any{"ptyRoundTrip": ok, "nativeWindow": true, "visible": a.win.IsVisible(), "minimized": a.win.IsMinimized(), "webview": a.win.Page() != nil, "goHeapBytes": mem.HeapAlloc, "goroutines": runtime.NumGoroutine(), "terminalText": t.Text()}
		report["updatesWhileMinimized"] = minimized && attention == 1
		report["themeSwitchRetainsTerminal"] = appearanceOK
		// Go's share of the working set, apart from the native window, GPU and fonts.
		report["checkout"] = s.Cwd
		report["goSysBytes"], report["goHeapIdleUnreleasedBytes"], report["goStackBytes"], report["numGC"] = mem.Sys, mem.HeapIdle-mem.HeapReleased, mem.StackSys, mem.NumGC
		report["ptyReadyMilliseconds"] = readyMilliseconds
		report["attentionBadge"] = attention
		report["language"], report["nativeLocale"] = i18n.Lang(), mygo.App.Locale()
		if os.Getenv("CARREL_SMOKE_TASKS") == "1" {
			report["taskTracking"] = taskTrackingOK
		}
		if os.Getenv("CARREL_SMOKE_CHAT") == "1" {
			report["chatAnchorsAndTerminal"] = chatOK
			report["agentActivity"] = activityOK
		}
		if os.Getenv("CARREL_SMOKE_NATIVE_AGENTS") == "1" {
			report["chatNativeSubagents"] = nativeAgentsOK
		}
		if err != nil {
			report["captureError"] = err.Error()
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, "smoke.json"), b, 0600)
		// What the Go heap holds, for `go tool pprof -sample_index=inuse_space`.
		if f, err := os.Create(filepath.Join(dir, "heap.pprof")); err == nil {
			_ = pprof.WriteHeapProfile(f)
			_ = f.Close()
		}
		a.win.Close()
	}()
}

// Exercise palette publication in the real window while the same PTY stays
// attached. Each capture is taken after the native theme transition settles.
func (a *App) smokeAppearance(dir, id string, term *terminal.Terminal) bool {
	previous := make(chan string, 1)
	a.post(func() { previous <- a.state.Theme })
	var original string
	select {
	case original = <-previous:
	case <-time.After(5 * time.Second):
		return false
	}
	defer a.post(func() { a.state.Theme = original })
	for _, theme := range []string{"dark", "light"} {
		a.post(func() { a.state.Theme = theme })
		time.Sleep(800 * time.Millisecond)
		checked := make(chan bool, 1)
		a.post(func() {
			live := a.live[id]
			checked <- dark == (theme == "dark") && live != nil && live.Term == term && live.Running
		})
		select {
		case ok := <-checked:
			if !ok {
				return false
			}
		case <-time.After(5 * time.Second):
			return false
		}
		shot, err := a.win.CapturePage()
		if err != nil || len(shot) == 0 {
			return false
		}
		if err := os.WriteFile(filepath.Join(dir, "native-theme-"+theme+".png"), shot, 0600); err != nil {
			return false
		}
	}
	return true
}

// smokeAbout checks the packaged version and real GitHub request in a native
// window. It is opt-in because the normal self-test works without the network.
func (a *App) smokeAbout(dir string) {
	a.post(func() {
		a.win.Restore()
		a.openSettingsAt(settingsAbout)
		a.checkForUpdates()
	})
	report := map[string]any{"error": "update check timed out"}
	for deadline := time.Now().Add(appupdate.Timeout + 3*time.Second); time.Now().Before(deadline); {
		result := make(chan map[string]any, 1)
		a.post(func() {
			if !a.about.checked {
				result <- nil
				return
			}
			r := map[string]any{"version": mygo.App.Version(), "latest": a.about.release.Version, "newer": a.about.release.Newer, "comparable": a.about.release.Comparable}
			if a.about.err != nil {
				r["error"] = a.about.err.Error()
			}
			result <- r
		})
		select {
		case r := <-result:
			if r != nil {
				report = r
				goto done
			}
		case <-time.After(time.Second):
		}
		time.Sleep(100 * time.Millisecond)
	}
done:
	time.Sleep(300 * time.Millisecond)
	if shot, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-about.png"), shot, 0600)
	} else {
		report["captureError"] = err.Error()
	}
	b, _ := json.MarshalIndent(report, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "about-smoke.json"), b, 0600)
}

// Verify the board against the same synthetic log as smokeChat. The only
// running process remains the self-test shell; no agent task is submitted.
func (a *App) smokeAgentActivity(dir, id string) bool {
	check := func(fn func() bool) bool {
		result := make(chan bool, 1)
		a.post(func() { result <- fn() })
		select {
		case ok := <-result:
			return ok
		case <-time.After(3 * time.Second):
			return false
		}
	}
	wait := func(want string) bool {
		for range 50 {
			if check(func() bool { text, _ := a.cardActivity(id, a.live[id]); return text == want }) {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	if !check(func() bool {
		a.live[id].Status = agentStatus{State: "working", Since: time.Now()}
		a.showOverview()
		return true
	}) {
		return false
	}
	defer check(func() bool { a.overview = false; a.live[id].Status = agentStatus{}; return true })
	if !wait(Tf("Editing %s", "main.go")) {
		return false
	}
	// Let the terminal-to-board transition finish before capturing the frame.
	time.Sleep(350 * time.Millisecond)
	if b, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-agent-activity.png"), b, 0600)
	}
	appendRecord := func(record any) bool {
		data, err := json.Marshal(record)
		if err != nil {
			return false
		}
		f, err := os.OpenFile(filepath.Join(dir, "chat-fixture.jsonl"), os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return false
		}
		_, err = f.Write(append(data, '\n'))
		_ = f.Close()
		return err == nil
	}
	if !appendRecord(map[string]any{"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "smoke-patch", "is_error": true, "content": "self-test failure"}}}}) || !wait(Tf("Failed: %s", "main.go")) {
		return false
	}
	return appendRecord(map[string]any{"type": "assistant", "message": map[string]any{"stop_reason": "end_turn", "content": "Activity self-test complete"}}) && wait(Tf("Replied: %s", "Activity self-test complete"))
}

// smokeChat uses a synthetic transcript on the existing shell. The composer
// stays disabled: this exercises the native surface without starting an agent.
func (a *App) smokeChat(dir, id string) bool {
	path := filepath.Join(dir, "chat-fixture.jsonl")
	var data strings.Builder
	for i := range 40 {
		for _, m := range []map[string]any{
			{"type": "user", "uuid": fmt.Sprintf("user-%d", i), "message": map[string]any{"content": fmt.Sprintf("Question %d: keep the CLI session and improve navigation", i+1)}},
			{"type": "assistant", "uuid": fmt.Sprintf("reply-%d", i), "message": map[string]any{"content": "Your CLI continues in the same terminal.\n\n- Messages load incrementally\n- User messages have searchable anchors\n- Scrolling back keeps your reading position\n\n```go\nlist.ScrollTo(message, ui.Start)\n```"}},
		} {
			b, _ := json.Marshal(m)
			data.Write(b)
			data.WriteByte('\n')
		}
	}
	tool, _ := json.Marshal(map[string]any{"type": "assistant", "uuid": "smoke-patch", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "smoke-patch", "name": "apply_patch", "input": map[string]any{"patch": "*** Begin Patch\n*** Update File: main.go\n@@ func main()\n-println(\"old\")\n+println(\"new\")\n*** End Patch"}}}}})
	data.Write(tool)
	data.WriteByte('\n')
	if os.WriteFile(path, []byte(data.String()), 0600) != nil {
		return false
	}
	check := func(fn func() bool) bool {
		result := make(chan bool, 1)
		a.post(func() { result <- fn() })
		select {
		case ok := <-result:
			return ok
		case <-time.After(3 * time.Second):
			return false
		}
	}
	if !check(func() bool {
		s := a.state.Session(id)
		if s == nil {
			return false
		}
		s.Agent, s.SourcePath = "Claude Code", path
		a.tasks.Open = false
		a.live[id].SessionID = id
		a.chatFor(id).terminal = false
		return true
	}) {
		return false
	}
	loaded := false
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		if check(func() bool { v := a.chats[id]; return v != nil && len(v.users) == 40 && len(v.bodies) > 0 }) {
			loaded = true
			break
		}
	}
	if !loaded {
		return false
	}
	check(func() bool { a.chats[id].jumpUser(11); return true })
	time.Sleep(time.Second)
	if b, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-chat.png"), b, 0600)
	}
	anchored := check(func() bool {
		v := a.chats[id]
		first, last := v.list.Visible()
		v.showAnchors()
		v.query = "incrementally"
		return first <= v.users[11] && last >= v.users[11]
	})
	searched := false
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		if check(func() bool {
			v := a.chats[id]
			return !v.find.search.busy && len(v.find.search.result.Hits) == 40 && v.find.focusHit != nil
		}) {
			searched = true
			break
		}
	}
	check(func() bool { a.stepSearch(a.chats[id], 1); return true })
	time.Sleep(350 * time.Millisecond)
	if b, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-chat-anchors.png"), b, 0600)
	}
	check(func() bool {
		v := a.chats[id]
		v.closeSearch()
		v.open["smoke-patch:0"] = true
		v.list.ScrollToEnd()
		return true
	})
	diffOK := false
	for range 30 {
		time.Sleep(100 * time.Millisecond)
		if check(func() bool { return len(a.chats[id].bodies["smoke-patch:0"].diffs) == 1 }) {
			diffOK = true
			break
		}
	}
	time.Sleep(350 * time.Millisecond)
	if b, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-chat-diff.png"), b, 0600)
	}
	var term *terminal.Terminal
	check(func() bool {
		term = a.live[id].Term
		v := a.chats[id]
		v.outline, v.terminal = false, true
		return true
	})
	time.Sleep(350 * time.Millisecond)
	return check(func() bool {
		return diffOK && anchored && searched && a.live[id].Term == term && a.live[id].Running && !a.chats[id].active
	})
}
