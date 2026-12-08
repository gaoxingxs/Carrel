package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

type devicePerfHost struct{ *deviceTerminalTestHost }

func (h *devicePerfHost) InputRun(ctx context.Context, id, run, data string, paste bool, allowed func() bool) error {
	if err := h.deviceTerminalTestHost.InputRun(ctx, id, run, data, paste, allowed); err != nil {
		return err
	}
	h.output(data + "\r\n")
	return nil
}

func TestDeviceNativePerformance(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_DEVICE_PERF") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("opt-in performance sample")
	}
	a := testApp(t)
	s, base := testDeviceServer(t, "Performance", 1001)
	base.entries[2].State, base.entries[2].RunID, base.entries[2].Terminal = "running", "run", "stream"
	h := &devicePerfHost{&deviceTerminalTestHost{deviceTestHost: base}}
	s.SetHost(h)
	tt := newTester(t, a.view, 1100, 780)
	id := pairDeviceUI(t, a, tt, s)
	v := a.deviceView()
	v.session = "s-0000"
	waitUI(t, tt, func() bool { return v.terminal != nil && v.terminal.ready && v.terminal.conn.enabled.Load() })
	process := windows.CurrentProcess()
	cpu := func() time.Duration {
		var created, exited, kernel, user windows.Filetime
		if err := windows.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
			t.Fatal(err)
		}
		return time.Duration((uint64(kernel.HighDateTime)<<32|uint64(kernel.LowDateTime))+(uint64(user.HighDateTime)<<32|uint64(user.LowDateTime))) * 100
	}
	start, cpuStart := time.Now(), cpu()
	var latency []time.Duration
	for i := range 25 {
		marker := fmt.Sprintf("LATENCY_%02d", i)
		at := time.Now()
		v.terminal.display.Send([]byte(marker))
		waitUI(t, tt, func() bool { return strings.Contains(v.terminal.display.Text(), marker) })
		if i >= 5 {
			latency = append(latency, time.Since(at))
		}
	}
	slices.Sort(latency)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	type counters struct {
		size, faults                                                                                        uint32
		peak, working, quotaPeakPaged, quotaPaged, quotaPeakNonPaged, quotaNonPaged, pagefile, peakPagefile uintptr
	}
	var m counters
	m.size = uint32(unsafe.Sizeof(m))
	if r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo").Call(uintptr(process), uintptr(unsafe.Pointer(&m)), uintptr(m.size)); r == 0 {
		t.Fatal(err)
	}
	t.Logf("native input/display loopback fixture: median=%s p95=%s cpu=%s wall=%s heap=%d workingSet=%d goroutines=%d; one process holds target and visitor; no tunnel or external CLI", latency[len(latency)/2], latency[len(latency)*95/100], cpu()-cpuStart, time.Since(start), mem.HeapAlloc, m.working, runtime.NumGoroutine())
	identity, err := a.devices.store.Identity(id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := remote.NewClient(ctx, remote.ClientOptions{Target: v.target, Identity: identity})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { client.Close(); <-client.Done() }()
	var generation uint64
	for generation == 0 {
		e, err := client.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if e.State == remote.ConnectionOnline {
			generation = e.Generation
		}
	}
	var rtt []time.Duration
	for i := range 20 {
		token := fmt.Sprintf("rtt-%d", i)
		at := time.Now()
		if err := client.Send(ctx, generation, remote.Request{T: "directory", Token: token, Limit: 1}); err != nil {
			t.Fatal(err)
		}
		for {
			e, err := client.Next(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var msg struct{ T, Token string }
			if json.Unmarshal(e.Message, &msg) == nil && msg.T == "directory" && msg.Token == token {
				break
			}
		}
		rtt = append(rtt, time.Since(at))
	}
	slices.Sort(rtt)
	t.Logf("Noise/WebSocket loopback directory request/reply (includes host processing, not network-only RTT): median=%s p95=%s", rtt[len(rtt)/2], rtt[len(rtt)*95/100])
}
