package desktop

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

func TestDeviceResourcesAcross100Switches(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	var ids []string
	var hosts []*deviceTerminalTestHost
	var servers []*remote.Server
	for i := range 8 {
		s, base := testDeviceServer(t, fmt.Sprintf("Device %d", i), 1001)
		base.entries[2].State, base.entries[2].RunID, base.entries[2].Terminal = "running", "run", "stream"
		h := &deviceTerminalTestHost{deviceTestHost: base}
		s.SetHost(h)
		ids = append(ids, pairDeviceUI(t, a, tt, s))
		hosts = append(hosts, h)
		servers = append(servers, s)
	}
	resources := func() (connections, watchers, leases int) {
		for i, h := range hosts {
			for _, n := range servers[i].Connected() {
				connections += n
			}
			h.mu.Lock()
			watchers += h.watchers
			leases += h.leases
			h.mu.Unlock()
		}
		return
	}
	idle := func() {
		a.selectDevice("")
		waitUI(t, tt, func() bool { c, w, l := resources(); return c+w+l == 0 })
		done := make(chan struct{})
		go func() { a.devices.workers.Wait(); close(done) }()
		waitUI(t, tt, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		for _, v := range a.devices.views {
			if v.terminal != nil || v.chatID != "" {
				t.Fatal("inactive view retained body or terminal")
			}
		}
	}
	sample := func(n int) (int, uint64) {
		// Two GC cycles flush finalized handles and pooled buffers before sampling.
		runtime.GC()
		runtime.Gosched()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		g := runtime.NumGoroutine()
		t.Logf("switches=%d goroutines=%d heapObjects=%d heapAlloc=%d", n, g, m.HeapObjects, m.HeapAlloc)
		return g, m.HeapObjects
	}
	idle()
	baseline, _ := sample(0)
	var middle uint64
	for i := range 100 {
		a.selectDevice(ids[i%len(ids)])
		v := a.deviceView()
		v.session = "s-0000"
		waitUI(t, tt, func() bool {
			return len(v.entries) == 1003 && v.terminal != nil && v.terminal.ready && v.terminal.conn.enabled.Load()
		})
		// Acquire a size lease through real protocol input ordering.
		v.terminal.conn.Resize(71, 19)
		v.terminal.display.Send([]byte("x"))
		waitUI(t, tt, func() bool { c, w, l := resources(); return c == 1 && w == 1 && l == 1 })
		for j, h := range hosts {
			if j == i%len(ids) {
				continue
			}
			h.mu.Lock()
			active := h.watchers + h.leases
			h.mu.Unlock()
			if active != 0 {
				t.Fatal("inactive device streaming")
			}
		}
		if i == 49 {
			idle()
			_, middle = sample(50)
		}
	}
	idle()
	// Allow unrelated timer finalizers to settle, with no remote worker active.
	for range 5 {
		publishFrame(tt)
		time.Sleep(10 * time.Millisecond)
	}
	last, objects := sample(100)
	if last > baseline+4 {
		t.Fatalf("goroutine growth: %d -> %d", baseline, last)
	}
	if objects > middle+4096 {
		t.Fatalf("heap objects grew after warmup: %d -> %d", middle, objects)
	}
}
