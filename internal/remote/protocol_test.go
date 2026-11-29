package remote

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"testing"
)

func TestProtocolNegotiationAndLegacyWelcome(t *testing.T) {
	s, _ := start(t)
	s.SetHost(&fakeHost{})
	code, _ := s.Code()
	key := newDeviceKey(t)
	legacy, err := dial(t, s, s.PublicKey(), key, hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.ws.CloseNow()
	data, _ := json.Marshal(legacy.welcome)
	var fields map[string]any
	_ = json.Unmarshal(data, &fields)
	for _, field := range []string{"hostId", "serverKey", "serverEpoch", "capabilities"} {
		if _, exists := fields[field]; exists {
			t.Errorf("legacy client received extension %s", field)
		}
	}
	modern, err := dial(t, s, s.PublicKey(), key, hello{V: 1, Capabilities: []string{CapabilityViews, CapabilityIdentity, CapabilityViews, "unknown/9", CapabilityMessages}})
	if err != nil {
		t.Fatal(err)
	}
	defer modern.ws.CloseNow()
	w := modern.welcome
	if w.HostID != HostIdentity(s.PublicKey()) || len(w.HostID) != 64 || w.ServerEpoch == "" || w.ServerKey != base64.RawURLEncoding.EncodeToString(s.PublicKey()) {
		t.Fatalf("invalid identity: %+v", w)
	}
	if !slices.Equal(w.Capabilities, []string{CapabilityIdentity, CapabilityViews}) {
		t.Fatalf("capabilities = %v", w.Capabilities)
	}
	modern.say(t, request{T: "ping"})
	if got := until(t, modern, "pong"); got["t"] != "pong" {
		t.Fatal(got)
	}
}

func TestProtocolEpochChangesButPairingSurvives(t *testing.T) {
	s, dir := start(t)
	key := newDeviceKey(t)
	code, _ := s.Code()
	hello := hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity}}
	p, err := dial(t, s, s.PublicKey(), key, hello)
	if err != nil {
		t.Fatal(err)
	}
	first := p.welcome
	p.ws.CloseNow()
	hello.Code = ""
	for _, reopen := range []bool{false, true} {
		s.Stop()
		if reopen {
			s, err = Open(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Stop)
		}
		if err := s.Start("127.0.0.1:0", nil); err != nil {
			t.Fatal(err)
		}
		p, err = dial(t, s, s.PublicKey(), key, hello)
		if err != nil {
			t.Fatal(err)
		}
		if p.welcome.ServerEpoch == first.ServerEpoch || p.welcome.HostID != first.HostID || p.welcome.Device != first.Device {
			t.Fatalf("identity or epoch did not survive correctly: before=%+v after=%+v", first, p.welcome)
		}
		first = p.welcome
		p.ws.CloseNow()
	}
}

func TestProtocolOldWelcomeAndUnknownCapabilities(t *testing.T) {
	var w welcome
	if err := json.Unmarshal([]byte(`{"v":1,"device":"phone","name":"old host"}`), &w); err != nil {
		t.Fatal(err)
	}
	if len(w.Capabilities) != 0 || w.ServerEpoch != "" || w.HostID != "" {
		t.Fatal("old host gained unsupported features")
	}
	s, _ := start(t)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{"future/1"}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	if len(p.welcome.Capabilities) != 0 || p.welcome.HostID != "" {
		t.Fatal("unknown extension enabled")
	}
}
