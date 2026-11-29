package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"carrel/internal/agents"
	"carrel/internal/usage"
)

// Explicit smoke opt-in: local reads only, with no agent launch or quota RPC.
func (a *App) smokeDailyUsage(dir string) {
	ready := make(chan struct{})
	a.post(func() {
		a.daily.provider = usage.NewAntigravity(agents.DefaultRoots().Antigravity, filepath.Join(a.store.Dir, "usage", "daily-index"))
		a.showDaily()
		close(ready)
	})
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		return
	}
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); {
		loaded := make(chan bool, 1)
		a.post(func() { loaded <- a.daily.Loaded && !a.daily.Busy })
		select {
		case ok := <-loaded:
			if ok {
				goto capture
			}
		case <-time.After(time.Second):
		}
		time.Sleep(100 * time.Millisecond)
	}
capture:
	// The earlier notification smoke intentionally minimizes the window.
	// Restore again after the background scan, then capture the visible surface.
	a.win.ShowInactive()
	a.win.Restore()
	time.Sleep(200 * time.Millisecond)
	if shot, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-daily-usage.png"), shot, 0600)
	}
	for _, page := range []struct {
		view int
		name string
	}{{1, "calls"}, {2, "speed"}, {3, "quota"}} {
		shown := make(chan struct{})
		a.post(func() { a.daily.View = page.view; a.daily.Tab = 2; close(shown) })
		select {
		case <-shown:
		case <-time.After(time.Second):
			return
		}
		time.Sleep(250 * time.Millisecond)
		if shot, err := a.win.CapturePage(); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "native-daily-"+page.name+".png"), shot, 0600)
		}
	}
	done := make(chan struct{})
	a.post(func() {
		u := &a.daily
		b, _ := json.MarshalIndent(map[string]any{"loaded": u.Loaded, "calls": u.report.Total.Requests, "estimatedCost": u.report.Total.Cost, "priceSnapshot": usage.ReferencePriceDate, "ledgerDays": len(u.dashboard.Ledger), "speedModels": len(u.dashboard.Speed), "diagnostics": len(u.data.Diagnostics), "scan": u.data.Stats, "quotaStatus": u.quota.Status, "quotaProcesses": len(u.quota.Snapshots)}, "", "  ")
		a.hideDaily()
		go func() { _ = os.WriteFile(filepath.Join(dir, "daily-usage-smoke.json"), b, 0600); close(done) }()
	})
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}
