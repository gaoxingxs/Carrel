package remote

import (
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestPhoneTerminalWriteOrder(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	if out, err := exec.Command(node, "testdata/terminal.mjs").CombinedOutput(); err != nil {
		t.Fatalf("phone terminal ordering: %v\n%s", err, out)
	}
}

type orderedSizeHost struct {
	*fakeHost
	gate    chan struct{}
	started chan struct{}
	typedAt chan terminalSize
	size    terminalSize
	fail    bool
}

func (h *orderedSizeHost) TerminalSize(string) (SizeLease, error) { return h, nil }
func (h *orderedSizeHost) Resize(cols, rows int) error {
	h.started <- struct{}{}
	<-h.gate
	if h.fail {
		return errors.New("resize failed")
	}
	h.size = terminalSize{cols, rows}
	return nil
}
func (h *orderedSizeHost) Close() error { return nil }
func (h *orderedSizeHost) Type(id string, data []byte) error {
	h.typedAt <- h.size
	return h.fakeHost.Type(id, data)
}
func (h *orderedSizeHost) Paste(id, text string) error { return h.Type(id, []byte(text)) }

func TestPhoneInputWaitsForSize(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s, p, original := pairedPhone(t)
		h := &orderedSizeHost{fakeHost: original, gate: make(chan struct{}), started: make(chan struct{}, 4), typedAt: make(chan terminalSize, 4), fail: fail}
		s.SetHost(h)
		p.say(t, request{T: "term", ID: "a1"})
		until(t, p, "term")
		p.say(t, request{T: "input", ID: "a1", Data: "你好", Cols: 44, Rows: 36})
		receive(t, h.started)
		if len(h.typedAt) != 0 {
			t.Fatal("input overtook resize")
		}
		close(h.gate)
		p.say(t, request{T: "ping"})
		until(t, p, "pong")
		if fail {
			if len(h.typedAt) != 0 {
				t.Fatal("input sent after a failed resize")
			}
		} else {
			if got := receive(t, h.typedAt); got != (terminalSize{44, 36}) {
				t.Fatalf("typed at %v", got)
			}
			// Another device took the grid in between. Even an unchanged
			// requested size must be claimed again before the next paste.
			p.say(t, request{T: "paste", ID: "a1", Data: "next", Cols: 44, Rows: 36})
			receive(t, h.started)
			if got := receive(t, h.typedAt); got != (terminalSize{44, 36}) {
				t.Fatalf("pasted at %v", got)
			}
		}
		p.say(t, request{T: "unterm"})
		p.say(t, request{T: "input", ID: "a1", Data: "stale", Cols: 44, Rows: 36})
		p.say(t, request{T: "ping"})
		until(t, p, "pong")
		if len(h.typedAt) != 0 {
			t.Fatal("closed view sent input")
		}
		p.ws.CloseNow()
	}
}

func TestPhoneInputAfterTerminalEnds(t *testing.T) {
	s, p, h := pairedPhone(t)
	defer p.ws.CloseNow()
	s.SetHost(&sizeTestHost{fakeHost: h, leases: make(chan *sizeTestLease, 4)})
	p.say(t, request{T: "term", ID: "a1"})
	until(t, p, "term")
	close(h.watcher.events)
	until(t, p, "term")
	p.say(t, request{T: "input", ID: "a1", Data: "late", Cols: 44, Rows: 36})
	p.say(t, request{T: "ping"})
	until(t, p, "pong")
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.typed) != 0 {
		t.Fatal("ended terminal received input")
	}
}

func TestPhoneSizedInputToTextView(t *testing.T) {
	_, p, h := pairedPhone(t)
	defer p.ws.CloseNow()
	p.say(t, request{T: "term", ID: "local"})
	until(t, p, "screen")
	p.say(t, request{T: "input", ID: "local", Data: "stale", Cols: 44, Rows: 36})
	until(t, p, "error")
	p.say(t, request{T: "input", ID: "local", Data: "ordinary"})
	p.say(t, request{T: "ping"})
	until(t, p, "pong")
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.typed) != 1 || h.typed[0] != "local:ordinary" {
		t.Fatalf("input = %v", h.typed)
	}
}

type sizeTestHost struct {
	*fakeHost
	leases chan *sizeTestLease
}

type sizeTestLease struct {
	sizes  chan terminalSize
	closed chan struct{}
	once   sync.Once
}

func (h *sizeTestHost) TerminalSize(string) (SizeLease, error) {
	l := &sizeTestLease{sizes: make(chan terminalSize, 16), closed: make(chan struct{})}
	h.leases <- l
	return l, nil
}
func (l *sizeTestLease) Resize(c, r int) error { l.sizes <- terminalSize{c, r}; return nil }
func (l *sizeTestLease) Close() error          { l.once.Do(func() { close(l.closed) }); return nil }

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for terminal size/restore")
		var zero T
		return zero
	}
}

func TestPhoneSizeLifetime(t *testing.T) {
	for _, action := range []string{"unterm", "close", "hidden", "disconnect", "role", "unknown-role", "replace", "ended"} {
		t.Run(action, func(t *testing.T) {
			s, p, h := pairedPhone(t)
			defer p.ws.CloseNow()
			host := &sizeTestHost{fakeHost: h, leases: make(chan *sizeTestLease, 4)}
			s.SetHost(host)
			p.say(t, request{T: "term", ID: "a1"})
			if m := until(t, p, "term"); m["resizable"] != true {
				t.Fatalf("not resizable: %v", m)
			}
			// Invalid grids and unrelated terminal ids cannot seize a size.
			for _, r := range []request{{T: "resize", ID: "a1", Cols: 0, Rows: 20}, {T: "resize", ID: "a1", Cols: 501, Rows: 20}, {T: "resize", ID: "a1", Cols: 40, Rows: 201}, {T: "resize", ID: "other", Cols: 40, Rows: 20}} {
				p.say(t, r)
			}
			p.say(t, request{T: "ping"})
			until(t, p, "pong")
			if len(host.leases) != 0 {
				t.Fatal("invalid resize acquired a lease")
			}
			p.say(t, request{T: "resize", ID: "a1", Cols: 44, Rows: 36})
			lease := receive(t, host.leases)
			if got := receive(t, lease.sizes); got != (terminalSize{44, 36}) {
				t.Fatalf("size %v", got)
			}
			p.say(t, request{T: "resize", ID: "a1", Cols: 90, Rows: 14})
			if got := receive(t, lease.sizes); got != (terminalSize{90, 14}) {
				t.Fatalf("rotated %v", got)
			}
			switch action {
			case "hidden":
				p.say(t, request{T: "visible", On: false})
			case "disconnect":
				p.ws.CloseNow()
			case "role", "unknown-role":
				role := RoleWatch
				if action == "unknown-role" {
					role = "future-role"
				}
				if err := s.SetRole(s.Devices()[0].ID, role); err != nil {
					t.Fatal(err)
				}
				until(t, p, "role")
			case "replace":
				p.say(t, request{T: "term", ID: "local"})
			case "ended":
				close(h.watcher.events)
			default:
				p.say(t, request{T: action})
			}
			receive(t, lease.closed)
			if action != "disconnect" {
				p.say(t, request{T: "resize", ID: "a1", Cols: 55, Rows: 20})
				p.say(t, request{T: "ping"})
				until(t, p, "pong")
				if len(host.leases) != 0 {
					t.Fatal("inactive view reacquired the size")
				}
			}
		})
	}
}
