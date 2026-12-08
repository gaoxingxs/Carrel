package desktop

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

type deviceOperationTestHost struct {
	*deviceTestHost
	mu   sync.Mutex
	ops  []remote.Operation
	gate chan struct{}
}

func (h *deviceOperationTestHost) StopPreview(_ context.Context, id, run string) ([]remote.RunTarget, error) {
	return []remote.RunTarget{{SessionID: id, RunID: run, Name: "Parent"}, {SessionID: "child", RunID: "child-run", Name: "Dependent child"}, {SessionID: "independent", RunID: "independent-run", Name: "Independent child", OutliveParent: true}}, nil
}
func (h *deviceOperationTestHost) Operate(ctx context.Context, op remote.Operation, allowed func() bool) (remote.OperationResult, error) {
	if !allowed() {
		return remote.OperationResult{}, remote.ErrAccessDenied
	}
	h.mu.Lock()
	h.ops = append(h.ops, op)
	gate := h.gate
	h.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return remote.OperationResult{}, ctx.Err()
		}
	}
	return remote.OperationResult{SessionID: "result", RunID: "result-run"}, nil
}
func (h *deviceOperationTestHost) count() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.ops) }

func operationDeviceServer(t *testing.T, name string) (*remote.Server, *deviceOperationTestHost) {
	s, base := testDeviceServer(t, name, 2)
	base.entries[1].Launch = []string{"Shell", "Codex"}
	base.entries[2].State, base.entries[2].RunID = "running", "run"
	base.entries[3].Resume = "restart"
	h := &deviceOperationTestHost{deviceTestHost: base}
	s.SetHost(h)
	return s, h
}

func TestDeviceOperationsNativeControlsAndPending(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1100, 780)
	s1, h1 := operationDeviceServer(t, "Alpha")
	s2, h2 := operationDeviceServer(t, "Beta")
	id1 := pairDeviceUI(t, a, tt, s1)
	v := a.deviceView()
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	click(t, tt, "feature/remote")
	h1.mu.Lock()
	h1.gate = make(chan struct{})
	gate := h1.gate
	h1.mu.Unlock()
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	click(t, tt, T("New session"))
	// A second click cannot allocate another sequence, even while disk save waits.
	a.submitDeviceOperation(v, remote.Operation{Action: "create", Project: "project", Checkout: "checkout", Agent: "Shell"})
	waitUI(t, tt, func() bool { return h1.count() == 1 && v.operation.state == "executing" })
	if p, err := a.devices.store.PendingOperation(id1); err != nil || p == nil || p.Sequence != 1 {
		t.Fatalf("not persisted before send: %+v %v", p, err)
	}
	h1.mu.Lock()
	requests := slices.Clone(h1.ops)
	h1.mu.Unlock()
	if requests[0].Project != "project" || requests[0].Checkout != "checkout" || requests[0].Agent != "Shell" {
		t.Fatalf("wrong target: %+v", requests)
	}
	pairDeviceUI(t, a, tt, s2)
	release()
	for range 4 {
		publishFrame(tt)
	}
	if h2.count() != 0 || a.deviceView().operation != nil {
		t.Fatal("late result crossed devices")
	}
	a.selectDevice(id1)
	waitUI(t, tt, func() bool { return v.operation != nil && v.operation.state == "succeeded" })
	if h1.count() != 1 {
		t.Fatal("reconnect replayed create")
	}
	click(t, tt, T("Reviewed result"))
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	click(t, tt, "Alpha session 0000")
	click(t, tt, T("Stop process"))
	waitUI(t, tt, func() bool { return a.confirmOpen })
	if !strings.Contains(a.confirmText, "Independent child · "+T("Keeps running")) || !strings.Contains(a.confirmText, "Dependent child") {
		t.Fatal("stop preview omitted scope or exceptions")
	}
	click(t, tt, T("Confirm"))
	waitUI(t, tt, func() bool { return v.operation != nil && v.operation.state == "succeeded" })
	if h1.ops[1].RunID != "run" || h1.ops[1].SessionID != "s-0000" {
		t.Fatalf("stop not bound: %+v", h1.ops[1])
	}
	click(t, tt, T("Reviewed result"))
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	click(t, tt, "Alpha session 0001")
	click(t, tt, T("Restart"))
	waitUI(t, tt, func() bool { return v.operation != nil && v.operation.state == "succeeded" })
	if h1.ops[2].Action != "restart" || h1.ops[2].SessionID != "s-0001" {
		t.Fatal("wrong restart")
	}
	click(t, tt, T("Reviewed result"))
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	s1.SetRole(s1.Devices()[0].ID, "watch")
	waitUI(t, tt, func() bool { return v.role == "watch" })
	a.submitDeviceOperation(v, remote.Operation{Action: "restart", SessionID: "s-0001"})
	if v.operation != nil || h1.count() != 3 {
		t.Fatal("watcher submitted an operation")
	}
	a.closeFrontTerminal()
	if v.session != "" || h1.count() != 3 {
		t.Fatal("closing a remote view stopped the target")
	}
}

func TestDeviceOperationReopenAndEpochMismatch(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	s, h := operationDeviceServer(t, "Alpha")
	id := pairDeviceUI(t, a, tt, s)
	v := a.deviceView()
	waitUI(t, tt, func() bool { return a.deviceCanOperate(v) })
	a.submitDeviceOperation(v, remote.Operation{Action: "restart", SessionID: "s-0001"})
	waitUI(t, tt, func() bool { return v.operation != nil && v.operation.state == "succeeded" })
	a.selectDevice("")
	delete(a.devices.views, id) // reopen with only disk records, no view cache
	a.selectDevice(id)
	waitUI(t, tt, func() bool { return a.deviceView().operation != nil && a.deviceView().operation.state == "succeeded" })
	if h.count() != 1 {
		t.Fatal("reopening replayed operation")
	}
	v = a.deviceView()
	v.operation.request.Epoch = "previous-epoch"
	v.operation.state = "unknown"
	v.operation.queryAfter = time.Time{}
	a.syncDeviceOperations(v)
	if v.operation.state != "unknown" || v.operation.err != "server_epoch_changed" {
		t.Fatal("epoch mismatch treated as success")
	}
	data, _ := json.Marshal(remote.OperationReceipt{T: "operation", HostID: id, Epoch: v.epoch, Sequence: 1, Digest: "different", State: "succeeded"})
	v.operation.request.Epoch = v.epoch
	a.deviceOperationMessage(v, data)
	if v.operation.state != "failed" || v.operation.err != "sequence_conflict" {
		t.Fatal("conflicting receipt accepted")
	}
}
