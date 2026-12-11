package remote

import "testing"

type seenHost struct {
	*fakeHost
	seen []string
}

func (h *seenHost) Seen(id, statusID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen = append(h.seen, id+":"+statusID)
}

func TestSeenOnlyFromVisibleOpenDetail(t *testing.T) {
	s, p, base := pairedPhone(t)
	h := &seenHost{fakeHost: base}
	s.SetHost(h)
	// Watch-only phones may acknowledge seeing, but never answer a prompt.
	if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		p.say(t, request{T: "ping"})
		until(t, p, "pong")
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.seen) != want {
			t.Fatalf("acknowledgements: %v, want %d", h.seen, want)
		}
	}
	p.say(t, request{T: "visible", On: true})
	p.say(t, request{T: "seen", ID: "a1", StatusID: "1"})
	check(0) // board only
	p.say(t, request{T: "open", ID: "a1"})
	p.say(t, request{T: "seen", ID: "a1", StatusID: "1"})
	check(1)
	p.say(t, request{T: "visible", On: false})
	p.say(t, request{T: "seen", ID: "a1", StatusID: "2"})
	check(1)
	p.say(t, request{T: "visible", On: true})
	p.say(t, request{T: "seen", ID: "a1", StatusID: "2"})
	check(2)
	p.say(t, request{T: "open", ID: "other"})
	p.say(t, request{T: "seen", ID: "a1", StatusID: "3"})
	p.say(t, request{T: "seen", ID: "other"})
	check(2)
	p.say(t, request{T: "close"})
	p.say(t, request{T: "seen", ID: "other", StatusID: "3"})
	check(2)
}
