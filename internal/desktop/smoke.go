package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"agentdesk/internal/workspace"
)

// startSmoke exercises a real native window and PTY. It never starts an agent.
func (a *App) startSmoke(dir string) {
	started := time.Now()
	_ = os.MkdirAll(dir, 0700)
	p := a.state.Project(a.state.ActiveProject)
	if p == nil {
		a.notify("自检需要 --project")
		return
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Name: "Native terminal verification", Agent: "Shell", Created: time.Now(), Updated: time.Now()}
	// Let MyGo's native terminal choose its own shell so ConPTY keeps the
	// standard handles. The smoke command is sent after the first frame.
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
		t.Send([]byte("echo AGENTDESK_NATIVE_PTY_OK\r"))
		deadline := time.Now().Add(12 * time.Second)
		ok := false
		for time.Now().Before(deadline) {
			time.Sleep(150 * time.Millisecond)
			text := t.Text()
			if strings.Count(text, "AGENTDESK_NATIVE_PTY_OK") >= 2 {
				ok = true
				break
			}
		}
		readyMilliseconds := time.Since(started).Milliseconds()
		a.win.Invalidate()
		time.Sleep(6 * time.Second)
		png, err := a.win.CapturePage()
		if err == nil {
			_ = os.WriteFile(filepath.Join(dir, "native-window.png"), png, 0600)
		}
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		report := map[string]any{"ptyRoundTrip": ok, "nativeWindow": true, "visible": a.win.IsVisible(), "minimized": a.win.IsMinimized(), "webview": a.win.Page() != nil, "goHeapBytes": mem.HeapAlloc, "goroutines": runtime.NumGoroutine(), "terminalText": t.Text()}
		report["ptyReadyMilliseconds"] = readyMilliseconds
		if err != nil {
			report["captureError"] = err.Error()
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, "smoke.json"), b, 0600)
		a.win.Close()
	}()
}
