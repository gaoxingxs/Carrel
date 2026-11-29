package remote

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type operationTestHost struct {
	fakeHost
	calls   atomic.Int32
	gate    chan struct{}
	started chan struct{}
	outcome error
}

func (h *operationTestHost) StopPreview(context.Context, string, string) ([]RunTarget, error) {
	return []RunTarget{{SessionID: "s", RunID: "run", Name: "session"}}, nil
}
func (h *operationTestHost) Operate(ctx context.Context, o Operation, allowed func() bool) (OperationResult, error) {
	if h.started != nil {
		select {
		case h.started <- struct{}{}:
		default:
		}
	}
	if h.gate != nil {
		select {
		case <-h.gate:
		case <-ctx.Done():
			return OperationResult{}, ctx.Err()
		}
	}
	if !allowed() {
		return OperationResult{}, ErrAccessDenied
	}
	h.calls.Add(1)
	return OperationResult{SessionID: "s", RunID: "run"}, h.outcome
}

func operationRequest(p *phone, n uint64, o Operation) request {
	return request{T: "operate", HostID: p.welcome.HostID, Epoch: p.welcome.ServerEpoch, Sequence: n, Operation: &o, Digest: o.Digest()}
}

func operationState(t *testing.T, p *phone, sequence uint64, state string) map[string]any {
	t.Helper()
	for range 50 {
		m := until(t, p, "operation")
		if uint64(m["sequence"].(float64)) == sequence && m["state"] == state {
			return m
		}
	}
	t.Fatalf("no %s for %d", state, sequence)
	return nil
}

func TestOperationLostAcknowledgementAndNoReplay(t *testing.T) {
	s, _ := start(t)
	h := &operationTestHost{}
	s.SetHost(h)
	code, _ := s.Code()
	key := newDeviceKey(t)
	hello := hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityOperations}}
	p, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	r := operationRequest(p, 1, Operation{Action: "create", Project: "p", Agent: "Shell"})
	p.say(t, r)
	operationState(t, p, 1, "succeeded")
	// Same identity on a second connection can recover the result.
	hello.Code = ""
	q, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer q.ws.CloseNow()
	q.say(t, r)
	operationState(t, q, 1, "succeeded")
	if h.calls.Load() != 1 {
		t.Fatal("duplicate ran")
	}
	conflict := operationRequest(q, 1, Operation{Action: "create", Project: "other"})
	q.say(t, conflict)
	if m := operationState(t, q, 1, "failed"); m["error"] != "sequence_conflict" {
		t.Fatal(m)
	}
	// Evict the detailed receipt without dropping its high-water mark.
	s.mu.Lock()
	delete(s.operations, operationKey{q.welcome.Device, 1})
	s.mu.Unlock()
	q.say(t, r)
	if m := operationState(t, q, 1, "unknown"); m["error"] != "sequence_expired" {
		t.Fatal(m)
	}
	q.say(t, operationRequest(q, 3, Operation{Action: "restart", SessionID: "s"}))
	operationState(t, q, 3, "succeeded")
	q.say(t, operationRequest(q, 2, Operation{Action: "restart", SessionID: "s"}))
	operationState(t, q, 2, "unknown")
	q.say(t, request{T: "receipt", HostID: q.welcome.HostID, Epoch: q.welcome.ServerEpoch})
	if m := operationState(t, q, 0, "watermark"); m["highWater"] != float64(3) {
		t.Fatal(m)
	}
	if h.calls.Load() != 2 {
		t.Fatal("expired request ran")
	}
	old := r
	s.Stop()
	if err := s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	fresh, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.ws.CloseNow()
	fresh.say(t, old)
	if m := operationState(t, fresh, 1, "failed"); m["error"] != "server_epoch_changed" {
		t.Fatal(m)
	}
	old.T = "receipt"
	fresh.say(t, old)
	operationState(t, fresh, 1, "unknown")
	if h.calls.Load() != 2 {
		t.Fatal("old epoch ran")
	}
}

func TestOperationAcceptedSurvivesDisconnectButNotRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(map[bool]string{false: "disconnect", true: "revoke"}[revoke], func(t *testing.T) {
			s, _ := start(t)
			h := &operationTestHost{gate: make(chan struct{}), started: make(chan struct{}, 1)}
			s.SetHost(h)
			code, _ := s.Code()
			p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityOperations}})
			if err != nil {
				t.Fatal(err)
			}
			defer p.ws.CloseNow()
			p.say(t, operationRequest(p, 1, Operation{Action: "create"}))
			select {
			case <-h.started:
			case <-time.After(time.Second):
				t.Fatal("not executing")
			}
			if revoke {
				if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
					t.Fatal(err)
				}
			} else {
				p.ws.CloseNow()
			}
			close(h.gate)
			waitFor(t, func() bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				r := s.operations[operationKey{p.welcome.Device, 1}]
				return r != nil && (r.receipt.State == "failed" || r.receipt.State == "succeeded")
			})
			want := int32(1)
			if revoke {
				want = 0
			}
			if h.calls.Load() != want {
				t.Fatal("authorization/lifetime mismatch")
			}
		})
	}
}

func TestOperationCapacityDoesNotAdvanceWatermark(t *testing.T) {
	s, _ := start(t)
	s.SetHost(&operationTestHost{})
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityOperations}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	s.mu.Lock()
	for i := uint64(1); i <= 256; i++ {
		s.operations[operationKey{"busy", i}] = &operationRecord{receipt: OperationReceipt{State: "executing"}}
	}
	s.mu.Unlock()
	p.say(t, operationRequest(p, 1, Operation{Action: "create"}))
	if m := operationState(t, p, 1, "failed"); m["error"] != "operation_capacity" || m["highWater"] != float64(0) {
		t.Fatal(m)
	}
}

func TestOperationConcurrentConnectionsAndUnknownOutcome(t *testing.T) {
	s, _ := start(t)
	h := &operationTestHost{gate: make(chan struct{}), started: make(chan struct{}, 2), outcome: ErrOutcomeUnknown}
	s.SetHost(h)
	code, _ := s.Code()
	key := newDeviceKey(t)
	hello := hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityOperations}}
	p, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	hello.Code = ""
	q, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer q.ws.CloseNow()
	r := operationRequest(p, 1, Operation{Action: "stop", SessionID: "s", RunID: "run", Scope: []RunTarget{{SessionID: "s", RunID: "run", Name: "name"}}})
	p.say(t, r)
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	q.say(t, r)
	operationState(t, q, 1, "executing")
	close(h.gate)
	operationState(t, p, 1, "unknown")
	q.say(t, r)
	operationState(t, q, 1, "unknown")
	if h.calls.Load() != 1 {
		t.Fatal("uncertain stop was replayed")
	}
	// Real retention eviction selects the oldest completed receipt, while
	// execution and per-identity high-water records remain protected.
	s.mu.Lock()
	s.operations[operationKey{p.welcome.Device, 1}].at = time.Now().Add(-time.Minute)
	for i := uint64(2); i <= 256; i++ {
		s.operations[operationKey{p.welcome.Device, i}] = &operationRecord{receipt: OperationReceipt{State: "succeeded"}, at: time.Now()}
	}
	s.operationWater[p.welcome.Device] = 256
	s.mu.Unlock()
	q.say(t, operationRequest(q, 257, Operation{Action: "create"}))
	operationState(t, q, 257, "unknown")
	q.say(t, r)
	if m := operationState(t, q, 1, "unknown"); m["error"] != "sequence_expired" {
		t.Fatal(m)
	}
	if h.calls.Load() != 2 {
		t.Fatal("evicted stop was replayed")
	}
	s.mu.Lock()
	size := len(s.operations)
	s.mu.Unlock()
	if size != 256 {
		t.Fatalf("receipt size=%d", size)
	}
}
