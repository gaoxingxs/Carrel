package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// Opt-in, isolated local HTTPS plus a fake push provider. Browser API injection
// tests the real UI/protocol, never iOS permission or APNs delivery.
func TestPhonePushBrowserFixture(t *testing.T) {
	dir := os.Getenv("CARREL_PUSH_BROWSER_FIXTURE")
	if dir == "" {
		t.Skip("interactive push browser fixture")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if b, err := os.ReadFile(filepath.Join(dir, "provider-delay")); err == nil {
			if ms, err := strconv.Atoi(string(b)); err == nil && ms > 0 && ms <= 10000 {
				timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-r.Context().Done():
					return
				}
			}
		}
		code := 201
		if b, err := os.ReadFile(filepath.Join(dir, "provider-status")); err == nil {
			if n, err := strconv.Atoi(string(b)); err == nil {
				code = n
			}
		}
		w.WriteHeader(code)
	}))
	defer provider.Close()
	b := newBrowser(t)
	var links []string
	var hosts []*Server
	for _, name := range []string{"Alpha", "Beta"} {
		s, _ := start(t)
		s.SetInfo(Info{Name: name, Lang: "zh"})
		s.SetHost(&fakeHost{})
		s.pushClient = provider.Client()
		s.SetBoard(Board{})
		front := httptest.NewTLSServer(s.handler())
		defer front.Close()
		links = append(links, s.Link(front.URL))
		hosts = append(hosts, s)
	}
	data, _ := json.Marshal(map[string]any{"links": links, "sub": b.sub(provider.URL + "/test"), "vapid": hosts[0].vapidPublic()})
	if err := os.WriteFile(filepath.Join(dir, "fixture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("push HTTPS fixtures ready")
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(15 * time.Minute)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("fixture timed out")
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "stop-all")); err == nil {
				return
			}
			if _, err := os.Stat(filepath.Join(dir, "restart")); err == nil {
				for _, s := range hosts {
					s.Stop()
					_ = s.Start("127.0.0.1:0", nil)
				}
				_ = os.Remove(filepath.Join(dir, "restart"))
			}
			enabled := func(s *Server) int {
				count := 0
				for _, d := range s.Devices() {
					if d.Push != nil {
						count++
					}
				}
				return count
			}
			state, _ := json.Marshal(map[string]any{"requests": requests.Load(), "alpha": len(hosts[0].Devices()), "beta": len(hosts[1].Devices()), "alphaPush": enabled(hosts[0]), "betaPush": enabled(hosts[1])})
			_ = os.WriteFile(filepath.Join(dir, "state.json"), state, 0600)
		}
	}
}
