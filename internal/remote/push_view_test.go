package remote

import (
	"testing"
	"time"
)

func TestPushVisibilityBelongsToReceivingDeviceAndRun(t *testing.T) {
	s, _ := start(t)
	s.SetHost(&fakeHost{watcher: &fakeWatcher{events: make(chan fakeEvent), closed: make(chan struct{})}})
	code, _ := s.Code()
	key := newDeviceKey(t)
	h := hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityPushStatus}}
	a, err := dial(t, s, s.PublicKey(), key, h)
	if err != nil {
		t.Fatal(err)
	}
	defer a.ws.CloseNow()
	h.Code = ""
	tab, err := dial(t, s, s.PublicKey(), key, h)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.ws.CloseNow()
	b := modernPushPhone(t, s)
	alert := Alert{SessionID: "A", RunID: "run"}
	barrier := func(p *phone) { p.say(t, map[string]string{"t": "ping"}); until(t, p, "pong") }
	viewing := func(device string) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.pushViewingLocked(device, alert) }
	a.say(t, map[string]any{"t": "visible", "on": true})
	barrier(a)
	if viewing(a.welcome.Device) {
		t.Fatal("list suppressed")
	}
	a.say(t, map[string]string{"t": "open", "id": "A", "runId": "run", "hostId": a.welcome.HostID, "serverEpoch": a.welcome.ServerEpoch})
	barrier(a)
	if !viewing(a.welcome.Device) || viewing(b.welcome.Device) {
		t.Fatal("visibility leaked across device")
	}
	a.say(t, map[string]string{"t": "term", "id": "A", "runId": "run", "token": "terminal", "hostId": a.welcome.HostID, "serverEpoch": a.welcome.ServerEpoch})
	a.say(t, map[string]string{"t": "unterm", "id": "A", "token": "terminal"})
	barrier(a)
	if !viewing(a.welcome.Device) {
		t.Fatal("switching from terminal to Chat lost visible detail")
	}
	a.say(t, map[string]string{"t": "open", "id": "stopped-session"})
	barrier(a)
	if viewing(a.welcome.Device) {
		t.Fatal("unbound navigation retained previous session visibility")
	}
	a.say(t, map[string]string{"t": "open", "id": "B", "runId": "other", "hostId": a.welcome.HostID, "serverEpoch": a.welcome.ServerEpoch})
	barrier(a)
	if viewing(a.welcome.Device) {
		t.Fatal("different session suppressed")
	}
	tab.say(t, map[string]any{"t": "visible", "on": true})
	tab.say(t, map[string]string{"t": "open", "id": "A", "runId": "run", "hostId": tab.welcome.HostID, "serverEpoch": tab.welcome.ServerEpoch})
	barrier(tab)
	if !viewing(a.welcome.Device) {
		t.Fatal("second visible tab not recognized")
	}
	tab.say(t, map[string]any{"t": "visible", "on": false})
	barrier(tab)
	if viewing(a.welcome.Device) {
		t.Fatal("hidden view suppressed")
	}
	tab.say(t, map[string]any{"t": "visible", "on": true})
	barrier(tab)
	s.mu.Lock()
	for p := range s.peers {
		p.pushView.active = time.Now().Add(-61 * time.Second)
	}
	s.mu.Unlock()
	if viewing(a.welcome.Device) {
		t.Fatal("expired view suppressed")
	}
	barrier(tab)
	if !viewing(a.welcome.Device) {
		t.Fatal("existing ping did not refresh")
	}
	tab.say(t, map[string]string{"t": "close"})
	barrier(tab)
	if viewing(a.welcome.Device) {
		t.Fatal("closed view suppressed")
	}
}
