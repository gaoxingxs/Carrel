package remote

import (
	"testing"
)

type queuedPermissionHost struct {
	*fakeHost
	started  chan struct{}
	release  chan struct{}
	finished chan struct{}
}

func (h *queuedPermissionHost) Input(id, data string, paste bool, allowed func() bool) error {
	defer func() { h.finished <- struct{}{} }()
	h.started <- struct{}{}
	<-h.release
	if !allowed() {
		return ErrAccessDenied
	}
	if paste {
		return h.Paste(id, data)
	}
	return h.Type(id, []byte(data))
}

func (h *queuedPermissionHost) LaunchAllowed(project, agent string, allowed func() bool) (string, error) {
	defer func() { h.finished <- struct{}{} }()
	h.started <- struct{}{}
	<-h.release
	if !allowed() {
		return "", ErrAccessDenied
	}
	return h.Launch(project, agent)
}

func TestQueuedOperationsCheckCurrentPermission(t *testing.T) {
	for _, operation := range []string{"input", "paste", "launch", "answer"} {
		for _, revoke := range []bool{false, true} {
			t.Run(operation+map[bool]string{false: "/downgrade", true: "/revoke"}[revoke], func(t *testing.T) {
				s, p, base := pairedPhone(t)
				defer p.ws.CloseNow()
				h := &queuedPermissionHost{fakeHost: base, started: make(chan struct{}, 1), release: make(chan struct{}), finished: make(chan struct{}, 1)}
				s.SetHost(h)
				r := request{T: operation, ID: "a1", Data: "must not reach terminal", Project: "p1", Agent: "Pi"}
				if operation == "answer" {
					pr := ParsePrompt(base.screen)
					r.FP, r.Key = pr.FP, pr.Options[0].Key
				}
				p.say(t, r)
				receive(t, h.started)
				if revoke {
					if err := s.Remove(p.welcome.Device); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
						t.Fatal(err)
					}
				}
				close(h.release)
				receive(t, h.finished)
				if !revoke {
					until(t, p, "error")
					p.say(t, request{T: "ping"})
					until(t, p, "pong")
				} else {
					_, _ = p.next(t)
				}
				h.mu.Lock()
				defer h.mu.Unlock()
				if len(h.typed) != 0 || len(h.launched) != 0 {
					t.Fatal("operation executed after permission was withdrawn")
				}
			})
		}
	}
}

func TestUnknownRoleCannotOperate(t *testing.T) {
	s, p, h := pairedPhone(t)
	defer p.ws.CloseNow()
	if err := s.SetRole(p.welcome.Device, "future-role"); err != nil {
		t.Fatal(err)
	}
	until(t, p, "role")
	for _, operation := range []string{"input", "paste", "launch", "answer"} {
		p.say(t, request{T: operation, ID: "a1", Data: "denied", Project: "p1"})
		if m := until(t, p, "error"); m["code"] != "watch_only" {
			t.Fatal(m)
		}
	}
	// Viewing is still allowed; a future role is not interpreted as an operator.
	p.say(t, request{T: "open", ID: "a1"})
	until(t, p, "chat")
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.typed) != 0 || len(h.launched) != 0 {
		t.Fatal("unknown role performed writes")
	}
}
