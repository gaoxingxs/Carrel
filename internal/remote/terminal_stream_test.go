package remote

import (
	"context"
	"errors"
	"testing"
)

type boundTerminalHost struct{ *fakeHost }

func (h *boundTerminalHost) TerminalTarget(_ context.Context, id, run string) (string, error) {
	if id != "stable" || run != "run" {
		return "", errors.New("stale_session_run")
	}
	return "a1", nil
}
func (h *boundTerminalHost) InputRun(_ context.Context, id, run, data string, paste bool, allowed func() bool) error {
	if !allowed() || id != "stable" || run != "run" {
		return errors.New("stale_session_run")
	}
	return h.Type("a1", []byte(data))
}
func TestBoundTerminalStreamRejectsStaleRequests(t *testing.T) {
	s, legacy, base := pairedPhone(t)
	defer legacy.ws.CloseNow()
	s.SetHost(&boundTerminalHost{base})
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityTerminalStream}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	r := request{T: "term", HostID: p.welcome.HostID, Epoch: p.welcome.ServerEpoch, ID: "stable", RunID: "run", Token: "current"}
	p.say(t, r)
	m := until(t, p, "term")
	if m["token"] != "current" || m["id"] != "stable" || m["runId"] != "run" {
		t.Fatalf("unbound stream: %+v", m)
	}
	base.watcher.events <- fakeEvent{data: "before"}
	base.watcher.events <- fakeEvent{cols: 42, rows: 19}
	if m = until(t, p, "out"); m["token"] != "current" {
		t.Fatal(m)
	}
	if m = until(t, p, "size"); m["cols"] != float64(42) || m["token"] != "current" {
		t.Fatal(m)
	}
	old := r
	old.T = "unterm"
	old.Token = "previous"
	p.say(t, old)
	p.say(t, request{T: "ping"})
	until(t, p, "pong")
	select {
	case <-base.watcher.closed:
		t.Fatal("old view closed current subscription")
	default:
	}
	for _, bad := range []request{
		{T: "input", ID: "stable", Data: "legacy"},
		{T: "input", HostID: r.HostID, Epoch: r.Epoch, ID: r.ID, RunID: "old-run", Data: "stale"},
		{T: "input", HostID: r.HostID, Epoch: "old-epoch", ID: r.ID, RunID: r.RunID, Data: "stale"},
	} {
		p.say(t, bad)
		until(t, p, "error")
	}
	base.mu.Lock()
	n := len(base.typed)
	base.mu.Unlock()
	if n != 0 {
		t.Fatal("stale input delivered")
	}
	r.T, r.Data = "input", "中文"
	p.say(t, r)
	p.say(t, request{T: "ping"})
	until(t, p, "pong")
	base.mu.Lock()
	if len(base.typed) != 1 || base.typed[0] != "a1:中文" {
		t.Fatal(base.typed)
	}
	base.mu.Unlock()
	r.T = "unterm"
	p.say(t, r)
	p.say(t, request{T: "ping"})
	until(t, p, "pong")
	receive(t, base.watcher.closed)
}
