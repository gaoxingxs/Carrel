package remote

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestPushResourceAcceptance(t *testing.T) {
	if os.Getenv("CARREL_PUSH_PERF") != "1" {
		t.Skip("set CARREL_PUSH_PERF=1 for the 60-second idle/resource acceptance")
	}
	s, p, h := pairedPhone(t)
	defer p.ws.CloseNow()
	var requests, active, peak atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for v := peak.Load(); n > v; v = peak.Load() {
			if peak.CompareAndSwap(v, n) {
				break
			}
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	for i := range 20 {
		queueDevice(t, s, fmt.Sprintf("perf-%d", i))
	}
	sample := func() time.Duration {
		values := make([]time.Duration, 30)
		for i := range values {
			before := time.Now()
			p.say(t, map[string]string{"t": "input", "id": "local", "data": "x"})
			p.say(t, map[string]string{"t": "ping"})
			until(t, p, "pong")
			values[i] = time.Since(before)
		}
		slices.Sort(values)
		return values[28]
	}
	baseline := sample()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 1000 {
			s.Alert(Alert{SessionID: fmt.Sprint(i), RunID: "run", EventID: fmt.Sprint(i), Title: "Attention"})
		}
	}()
	busy := sample()
	<-done
	s.mu.Lock()
	queue := len(s.pushQueue.queue)
	counts := map[string]int{}
	for _, j := range s.pushQueue.queue {
		counts[j.device]++
	}
	s.mu.Unlock()
	if queue > 128 || peak.Load() > 4 {
		t.Fatalf("limits queue=%d peak=%d", queue, peak.Load())
	}
	for _, n := range counts {
		if n > 8 {
			t.Fatal("device limit")
		}
	}
	if busy-baseline > 20*time.Millisecond {
		t.Errorf("input p95 growth %v exceeds 20ms", busy-baseline)
	}
	h.mu.Lock()
	typed := len(h.typed)
	h.mu.Unlock()
	if typed != 60 {
		t.Fatal("input blocked", typed)
	}
	t.Logf("20 subscribers, 1000 events: queue=%d peak requests=%d input p95 baseline=%s busy=%s increase=%s", queue, peak.Load(), baseline, busy, busy-baseline)
	s.Stop()
	p.ws.CloseNow()
	waitFor(t, func() bool { return active.Load() == 0 })
	measure := func() (int, uint64) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return runtime.NumGoroutine(), m.HeapAlloc
	}
	g0, m0 := measure()
	for i := range 100 {
		if err := s.Start("127.0.0.1:0", nil); err != nil {
			t.Fatal(err)
		}
		s.Stop()
		if i == 49 {
			g, m := measure()
			t.Logf("50 cycles: goroutines=%d heap=%d", g, m)
		}
	}
	g1, m1 := measure()
	t.Logf("0/100 cycles: goroutines=%d/%d heap=%d/%d", g0, g1, m0, m1)
	if g1 > g0+3 {
		t.Fatal("workers grew", g0, g1)
	}
	if err := s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	time.Sleep(60 * time.Second)
	s.mu.Lock()
	views := len(s.peers)
	pending := len(s.pushQueue.queue) + len(s.pushQueue.active)
	s.mu.Unlock()
	if requests.Load() != before || views != 0 || pending != 0 {
		t.Fatal("idle push generated work")
	}
	t.Log("60 seconds idle: zero additional push requests, peers, content subscriptions and queued tasks")
}
