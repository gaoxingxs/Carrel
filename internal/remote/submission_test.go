package remote

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
)

type runMessageHost struct{ *messageHost }

func (h *runMessageHost) MessageRun(ctx context.Context, id, run, text string, allowed func() bool) error {
	if run != "current-run" {
		return fmt.Errorf("stale run")
	}
	return h.Message(ctx, id, text, allowed)
}

func TestModernMessageRequiresCurrentTargetAndRun(t *testing.T) {
	s, _ := start(t)
	h := &runMessageHost{&messageHost{fakeHost: &fakeHost{}, gate: make(chan struct{}), started: make(chan struct{}, 1)}}
	close(h.gate)
	s.SetHost(h)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityChatStream, CapabilityMessages}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	p.say(t, request{T: "visible", On: true})
	for _, variant := range []string{"missing-run", "old-run", "old-epoch", "other-host", "valid"} {
		r := request{T: "submit", ID: "session", RunID: "current-run", Epoch: p.welcome.ServerEpoch, HostID: p.welcome.HostID, Token: variant, Data: "hello"}
		switch variant {
		case "missing-run":
			r.RunID = ""
		case "old-run":
			r.RunID = "previous-run"
		case "old-epoch":
			r.Epoch = "previous-epoch"
		case "other-host":
			r.HostID = "another-host"
		}
		p.say(t, r)
		m := until(t, p, "submission")
		if m["state"] == "sending" {
			m = until(t, p, "submission")
		}
		want := "failed"
		if variant == "valid" {
			want = "sent"
		}
		if m["state"] != want {
			t.Fatalf("%s: %v", variant, m)
		}
	}
	if h.calls.Load() != 1 {
		t.Fatalf("invalid input reached a process: %d calls", h.calls.Load())
	}
}

type messageHost struct {
	*fakeHost
	gate    chan struct{}
	started chan struct{}
	calls   atomic.Int32
	result  error
}

func (h *messageHost) Message(ctx context.Context, id, text string, allowed func() bool) error {
	h.calls.Add(1)
	h.started <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.gate:
	}
	if !allowed() {
		return context.Canceled
	}
	if err := h.Type(id, []byte(text)); err != nil {
		return err
	}
	return h.result
}

func TestUnconfirmedSubmissionIsNotReplayed(t *testing.T) {
	s, p, base := pairedPhone(t)
	h := &messageHost{fakeHost: base, gate: make(chan struct{}), started: make(chan struct{}, 1), result: ErrSubmissionUnconfirmed}
	close(h.gate)
	s.SetHost(h)
	p.say(t, request{T: "visible", On: true})
	r := request{T: "submit", ID: "a1", Token: "unconfirmed", Data: "hello"}
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "sending" {
		t.Fatal(m)
	}
	if m := until(t, p, "submission"); m["state"] != "unknown" {
		t.Fatal(m)
	}
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "unknown" || h.calls.Load() != 1 {
		t.Fatal("replayed ambiguous submission", m, h.calls.Load())
	}
}

func TestMessageReceiptReconnectAndPermissions(t *testing.T) {
	s, _ := start(t)
	h := &messageHost{fakeHost: &fakeHost{}, gate: make(chan struct{}), started: make(chan struct{}, 4)}
	s.SetHost(h)
	key := newDeviceKey(t)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), key, hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	p.say(t, request{T: "visible", On: true})
	r := request{T: "submit", ID: "a1", Token: "unique", Data: "two\nlines"}
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "sending" {
		t.Fatal(m)
	}
	receive(t, h.started)
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "sending" {
		t.Fatal(m)
	}
	close(h.gate)
	if m := until(t, p, "submission"); m["state"] != "sent" {
		t.Fatal(m)
	}
	p.ws.CloseNow()
	p, err = dial(t, s, s.PublicKey(), key, hello{V: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	p.say(t, request{T: "submission", ID: "a1", Token: "unique"})
	if m := until(t, p, "submission"); m["state"] != "sent" {
		t.Fatal(m)
	}
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "sent" {
		t.Fatal(m)
	}
	p.say(t, request{T: "submission", ID: "a1", Token: "missing"})
	if m := until(t, p, "submission"); m["state"] != "unknown" {
		t.Fatal(m)
	}
	if h.calls.Load() != 1 {
		t.Fatal("duplicate delivery", h.calls.Load())
	}
	if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
		t.Fatal(err)
	}
	r.Token = "watch"
	p.say(t, r)
	if m := until(t, p, "submission"); m["state"] != "failed" {
		t.Fatal(m)
	}
	if h.calls.Load() != 1 {
		t.Fatal("watch-only submitted")
	}
}

func TestMessagePermissionRevokedDuringPaste(t *testing.T) {
	s, p, base := pairedPhone(t)
	h := &messageHost{fakeHost: base, gate: make(chan struct{}), started: make(chan struct{}, 1)}
	s.SetHost(h)
	p.say(t, request{T: "visible", On: true})
	p.say(t, request{T: "submit", ID: "a1", Token: "revoked", Data: "hello"})
	until(t, p, "submission")
	receive(t, h.started)
	if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
		t.Fatal(err)
	}
	close(h.gate)
	if m := until(t, p, "submission"); m["state"] != "failed" {
		t.Fatal(m)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.typed) != 0 {
		t.Fatal("revoked message entered terminal")
	}
}
