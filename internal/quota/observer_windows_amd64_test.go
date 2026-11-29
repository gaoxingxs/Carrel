package quota

import (
	"context"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestProcessGateAndCancellation(t *testing.T) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	m := &processMemory{ctx: t.Context(), handle: h, limit: 256 << 20}
	if _, ok := validateProcess(m); ok {
		t.Fatal("non CLI binary accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.ctx = ctx
	if _, err := m.Read(0x10000, 8); err == nil {
		t.Fatal("cancelled read accepted")
	}
}
func TestLivePassiveQuota(t *testing.T) {
	if os.Getenv("CARREL_TEST_LOCAL_QUOTA") != "1" {
		t.Skip("opt-in passive local process read")
	}
	o := NewObserver()
	start := time.Now()
	r := o.Observe(t.Context())
	t.Logf("cold=%s status=%s snapshots=%d", time.Since(start), r.Status, len(r.Snapshots))
	if r.Status != Available {
		t.Fatalf("live cache unavailable: %s", r.Status)
	}
	start = time.Now()
	r = o.Observe(t.Context())
	t.Logf("warm=%s status=%s snapshots=%d", time.Since(start), r.Status, len(r.Snapshots))
	for _, s := range r.Snapshots {
		t.Logf("pid=%d cached=%s buckets=%d", s.PID, s.CachedAt.Format(time.RFC3339), len(s.Buckets))
	}
}
