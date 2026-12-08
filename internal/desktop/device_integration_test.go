package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func deviceCoreTarget(t *testing.T, name string) (*App, *remote.Server) {
	t.Helper()
	a, _ := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Name: name + " project", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	a.agentsFound = map[string]bool{} // this fixture offers only controlled Shell
	return a, deviceCoreServer(t, a, name, "127.0.0.1:0")
}

func deviceCoreServer(t *testing.T, a *App, name, address string) *remote.Server {
	t.Helper()
	s, err := remote.Open(filepath.Join(a.store.Dir, "phone"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.SetHost(phoneHost{a})
	s.SetInfo(remote.Info{Name: name, Lang: "zh"})
	if err = s.Start(address, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	a.phone.srv = s
	a.syncPhone()
	return s
}

func TestDeviceCoreLifecycleEndToEnd(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal and controlled core")
	}
	target, s := deviceCoreTarget(t, "Target")
	a := testApp(t)
	tt := newTester(t, func() { mountTestApp(target); a.view() }, 1100, 780)
	id := pairDeviceUI(t, a, tt, s)
	v := a.deviceView()
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	p := target.state.Projects[0]
	a.submitDeviceOperation(v, remote.Operation{Action: "create", Project: p.ID, Checkout: workspace.CheckoutKey(p.ID, ""), Agent: "Shell"})
	waitUIFor(t, tt, 15*time.Second, func() bool { return v.operation != nil && v.operation.state == "succeeded" })
	sid := v.operation.result.SessionID
	if sid == "" {
		t.Fatal("missing result session")
	}
	a.reviewDeviceOperation(v)
	v.session = sid
	waitUI(t, tt, func() bool { return v.terminal != nil && v.terminal.ready && v.terminal.conn.enabled.Load() })
	dt := v.terminal
	dt.display.Send([]byte("echo CROSS_DEVICE_E2E\r"))
	waitUI(t, tt, func() bool { return strings.Count(dt.display.Text(), "CROSS_DEVICE_E2E") >= 2 })
	run := dt.run
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	a.submitDeviceOperation(v, remote.Operation{Action: "stop", SessionID: sid, RunID: run})
	waitUIFor(t, tt, 15*time.Second, func() bool { return v.operation.state == "succeeded" })
	a.reviewDeviceOperation(v)
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) && v.terminal != nil && v.terminal.snapshot })
	a.submitDeviceOperation(v, remote.Operation{Action: "restart", SessionID: sid})
	waitUIFor(t, tt, 15*time.Second, func() bool { return v.operation.state == "succeeded" })
	if v.operation.result.RunID == run {
		t.Fatal("restart reused process identity")
	}
	a.reviewDeviceOperation(v)
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	endpoint := s.Addr()
	dir := target.store.Dir
	target.shutdown()
	waitUI(t, tt, func() bool { return v.state == remote.ConnectionOffline })
	target, _ = coreApp(t, dir)
	target.agentsFound = map[string]bool{}
	s = deviceCoreServer(t, target, "Target", endpoint)
	a.selectDevice(id)
	waitUI(t, tt, func() bool { return v.state == remote.ConnectionOnline && v.terminal != nil && v.terminal.ready })
	if err := s.Remove(s.Devices()[0].ID); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return v.state == remote.ConnectionRevoked && v.terminal == nil })
	if target.state.ActiveSession != "" {
		t.Fatal("remote actions changed target navigation")
	}
}

// Opt-in real App/core hosts for browser acceptance. Separate data directories
// and isolated Shell processes; no user's Agent executable is launched.
func TestDeviceCorePhoneBrowserFixture(t *testing.T) {
	ui.TakeTurn(t)
	dir := os.Getenv("CARREL_CORE_PHONE_FIXTURE")
	if dir == "" {
		t.Skip("interactive browser fixture")
	}
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Fatal("explicit core and terminal library required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a, sa := deviceCoreTarget(t, "Core Alpha")
	b, sb := deviceCoreTarget(t, "Core Beta")
	tt := newTester(t, func() {
		mountTestApp(b)
		if a.closing.Load() {
			b.view()
		} else {
			a.view()
		}
	}, 1100, 780)
	data, _ := json.Marshal([]string{sa.Link("http://" + sa.Addr()), sb.Link("http://" + sb.Addr())})
	if err := os.WriteFile(filepath.Join(dir, "links.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("real App/core browser fixtures ready")
	deadline := time.Now().Add(12 * time.Minute)
	address, dataDir := sa.Addr(), a.store.Dir
	closed, reopened, revoked := false, false, false
	nextReport := time.Time{}
	for time.Now().Before(deadline) {
		publishFrame(tt)
		if _, err := os.Stat(filepath.Join(dir, "stop-all")); err == nil {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "watch-a")); err == nil {
			for _, d := range sa.Devices() {
				if d.Role != remote.RoleWatch {
					_ = sa.SetRole(d.ID, remote.RoleWatch)
				}
			}
		}
		if !closed {
			if _, err := os.Stat(filepath.Join(dir, "close-a")); err == nil {
				a.shutdown()
				closed = true
			}
		}
		if closed && !reopened {
			if _, err := os.Stat(filepath.Join(dir, "reopen-a")); err == nil {
				a, _ = coreApp(t, dataDir)
				a.agentsFound = map[string]bool{}
				sa = deviceCoreServer(t, a, "Core Alpha", address)
				reopened = true
			}
		}
		if !revoked {
			if _, err := os.Stat(filepath.Join(dir, "revoke-a")); err == nil {
				for _, d := range sa.Devices() {
					_ = sa.Remove(d.ID)
				}
				revoked = true
			}
		}
		if time.Now().After(nextReport) {
			report, _ := json.Marshal(map[string]any{"alpha": a.phoneDirectory(), "beta": b.phoneDirectory(), "closed": closed, "reopened": reopened, "revoked": revoked})
			_ = os.WriteFile(filepath.Join(dir, "state.json"), report, 0600)
			nextReport = time.Now().Add(time.Second)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("browser fixture timed out")
}
