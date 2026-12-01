package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func modernPushPhone(t *testing.T, s *Server) *phone {
	t.Helper()
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityPushStatus}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.ws.CloseNow() })
	return p
}

func pushReply(t *testing.T, p *phone, id string) PushState {
	t.Helper()
	for range 50 {
		m := until(t, p, "push-state")
		if m["requestId"] != id {
			continue
		}
		b, _ := json.Marshal(m)
		var v PushState
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	t.Fatal("missing push response")
	return PushState{}
}

func savePhonePush(t *testing.T, p *phone, id, revision string, sub *PushSub) PushState {
	p.say(t, map[string]any{"t": "push", "requestId": id, "pushRevision": revision, "sub": sub})
	return pushReply(t, p, id)
}

func TestPushStatusPersistenceAndConflict(t *testing.T) {
	s, dir := start(t)
	p := modernPushPhone(t, s)
	if !slices.Contains(p.welcome.Capabilities, CapabilityPushStatus) {
		t.Fatal("capability missing")
	}
	b := newBrowser(t)
	sub := b.sub("https://push.example.test/private-token")
	v := savePhonePush(t, p, "enable", "0", sub)
	if !v.Enabled || v.Revision != "1" || v.Digest != pushDigest(sub, s.vapidPublic()) || v.Code != "" {
		t.Fatalf("save %+v", v)
	}
	data, err := loadDevices(dir)
	if err != nil || data[0].PushRevision != 1 || data[0].Push == nil {
		t.Fatal("not persisted", err)
	}
	v = savePhonePush(t, p, "repeat", "1", sub)
	if v.Revision != "1" {
		t.Fatal("duplicate changed revision")
	}
	v = savePhonePush(t, p, "off", "1", nil)
	if v.Enabled || v.Revision != "2" {
		t.Fatalf("off %+v", v)
	}
	v = savePhonePush(t, p, "late", "1", sub)
	if v.Enabled || v.Code != "conflict" {
		t.Fatalf("stale write %+v", v)
	}
	p.say(t, map[string]string{"t": "push-status", "requestId": "query"})
	v = pushReply(t, p, "query")
	if v.Enabled || v.Revision != "2" {
		t.Fatal("query did not reconcile")
	}
	s.Stop()
	reopened, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := reopened.Devices()[0]; d.PushRevision != 2 || d.Push != nil {
		t.Fatal("reopen lost revision")
	}
	// Old records still decode with revision zero and preserve subscriptions.
	legacy := `[{"id":"old","push":{"endpoint":"https://p.example/x","p256dh":"k","auth":"a"}}]`
	legacyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacyDir, devicesFile), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := loadDevices(legacyDir)
	if err != nil || old[0].PushRevision != 0 || old[0].Push == nil {
		t.Fatal("legacy load", err)
	}
}

func TestPushSaveFailureDoesNotPublishOrSend(t *testing.T) {
	s, dir := start(t)
	p := modernPushPhone(t, s)
	// A file where a directory is required forces atomic persistence to fail.
	bad := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(bad, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.dir = bad
	s.mu.Unlock()
	v := savePhonePush(t, p, "enable", "0", newBrowser(t).sub("https://push.example/x"))
	if v.Code != "save_failed" || v.Enabled || s.Devices()[0].Push != nil {
		t.Fatalf("false success %+v", v)
	}
	s.mu.Lock()
	queued := len(s.pushQueue.queue) + len(s.pushQueue.active)
	s.dir = dir
	s.mu.Unlock()
	if queued != 0 {
		t.Fatal("failed save queued notification")
	}
	v = savePhonePush(t, p, "retry", "0", newBrowser(t).sub("https://push.example/x"))
	if !v.Enabled {
		t.Fatal("retry failed")
	}
}

func TestPushAckLossAndConcurrentConnections(t *testing.T) {
	s, _ := start(t)
	key := newDeviceKey(t)
	code, _ := s.Code()
	h := hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityPushStatus}}
	p, err := dial(t, s, s.PublicKey(), key, h)
	if err != nil {
		t.Fatal(err)
	}
	sub := newBrowser(t).sub("https://push.example/x")
	p.say(t, map[string]any{"t": "push", "requestId": "lost", "pushRevision": "0", "sub": sub})
	waitFor(t, func() bool { return s.Devices()[0].Push != nil })
	p.ws.CloseNow()
	h.Code = ""
	q, err := dial(t, s, s.PublicKey(), key, h)
	if err != nil {
		t.Fatal(err)
	}
	defer q.ws.CloseNow()
	q.say(t, map[string]string{"t": "push-status", "requestId": "reconcile"})
	v := pushReply(t, q, "reconcile")
	if !v.Enabled || v.Revision != "1" {
		t.Fatalf("lost ack %+v", v)
	}
	r, err := dial(t, s, s.PublicKey(), key, h)
	if err != nil {
		t.Fatal(err)
	}
	defer r.ws.CloseNow()
	q.say(t, map[string]any{"t": "push", "requestId": "off", "pushRevision": "1", "sub": nil})
	r.say(t, map[string]any{"t": "push", "requestId": "replace", "pushRevision": "1", "sub": newBrowser(t).sub("https://push.example/new")})
	a, b := pushReply(t, q, "off"), pushReply(t, r, "replace")
	if (a.Code == "conflict") == (b.Code == "conflict") {
		t.Fatalf("CAS did not serialize %+v %+v", a, b)
	}
}

func TestPushExplicitTestStatusAndDeduplication(t *testing.T) {
	s, _ := start(t)
	p := modernPushPhone(t, s)
	var count atomic.Int32
	status := atomic.Int32{}
	status.Store(201)
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { count.Add(1); w.WriteHeader(int(status.Load())) }))
	defer provider.Close()
	s.pushClient = provider.Client()
	v := savePhonePush(t, p, "enable", "0", newBrowser(t).sub(provider.URL+"/private-token"))
	if !v.Enabled || count.Load() != 0 {
		t.Fatal("saving sent implicit test")
	}
	p.say(t, map[string]string{"t": "push-test", "requestId": "test-1", "pushRevision": "1"})
	if v = pushReply(t, p, "test-1"); v.Result == nil || v.Result.State != "pending" {
		t.Fatalf("pending %+v", v)
	}
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pushResults[p.welcome.Device].State == "accepted"
	})
	p.say(t, map[string]string{"t": "push-test", "requestId": "test-1", "pushRevision": "1"})
	v = pushReply(t, p, "test-1")
	if v.Result.State != "accepted" || count.Load() != 1 {
		t.Fatal("duplicate test resent")
	}
	p.say(t, map[string]string{"t": "push-test", "requestId": "test-2", "pushRevision": "1"})
	if v = pushReply(t, p, "test-2"); v.Code != "rate_limited" {
		t.Fatal("missing rate limit")
	}
	s.mu.Lock()
	s.pushLastTest[p.welcome.Device] = time.Time{}
	s.mu.Unlock()
	status.Store(403)
	p.say(t, map[string]string{"t": "push-test", "requestId": "test-3", "pushRevision": "1"})
	pushReply(t, p, "test-3")
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pushResults[p.welcome.Device].Code == "authentication_failed"
	})
	p.say(t, map[string]string{"t": "push-status", "requestId": "query", "testId": "test-3"})
	v = pushReply(t, p, "query")
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "private-token") || strings.Contains(string(b), provider.URL) || !v.Enabled {
		t.Fatal("unsafe or false diagnostic", string(b))
	}
	p.say(t, map[string]string{"t": "push-status", "requestId": "unknown", "testId": "missing"})
	v = pushReply(t, p, "unknown")
	if v.Result.State != "unknown" {
		t.Fatal("missing receipt not unknown")
	}
}
