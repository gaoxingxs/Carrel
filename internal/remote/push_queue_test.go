package remote

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func queueDevice(t *testing.T, s *Server, id string) Device {
	t.Helper()
	d := Device{ID: id, Push: newBrowser(t).sub("https://provider.test/" + id), PushRevision: 1}
	s.mu.Lock()
	s.devices = append(s.devices, d)
	s.mu.Unlock()
	return d
}

func TestPushDispatcherBoundsAndCancellation(t *testing.T) {
	s, _ := start(t)
	var active, peak atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	var ds []Device
	for i := range 20 {
		ds = append(ds, queueDevice(t, s, fmt.Sprint(i)))
	}
	s.mu.Lock()
	for _, d := range ds {
		for n := range 20 {
			s.enqueuePushLocked(d, Alert{SessionID: fmt.Sprint(n), RunID: "r", EventID: fmt.Sprintf("%s/%d", d.ID, n)}, "")
		}
	}
	if len(s.pushQueue.queue) != pushQueueLimit {
		t.Fatalf("queue=%d", len(s.pushQueue.queue))
	}
	counts := map[string]int{}
	for _, j := range s.pushQueue.queue {
		counts[j.device]++
	}
	for _, n := range counts {
		if n > pushDeviceLimit {
			t.Fatal("per-device queue overflow")
		}
	}
	q := s.pushQueue
	s.mu.Unlock()
	waitFor(t, func() bool { return active.Load() == 4 })
	s.mu.Lock()
	if len(q.active) != 4 {
		t.Fatal("concurrency mismatch")
	}
	s.mu.Unlock()
	started := time.Now()
	s.Stop()
	if active.Load() != 0 || peak.Load() > 4 || time.Since(started) > time.Second {
		t.Fatal("stop did not cancel requests", active.Load(), peak.Load(), time.Since(started))
	}
	select {
	case <-q.done:
	default:
		t.Fatal("worker retained")
	}
}

func TestPushRetriesBoundedAndDoNotHoldSlot(t *testing.T) {
	s, _ := start(t)
	d := queueDevice(t, s, "retry")
	var calls atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) { calls.Add(1); return pushHTTPResponse(503), nil })}
	now := time.Now()
	s.mu.Lock()
	s.now = func() time.Time { return now }
	s.enqueuePushLocked(d, Alert{EventID: "event"}, "")
	s.mu.Unlock()
	for attempt := 1; attempt <= 2; attempt++ {
		waitFor(t, func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			q := s.pushQueue
			return len(q.queue) == 1 && q.queue[0].attempt == attempt && len(q.active) == 0
		})
		s.mu.Lock()
		now = now.Add(15 * time.Second)
		s.pushQueue.signal()
		s.mu.Unlock()
	}
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pushResults[d.ID].State == "failed" && len(s.pushQueue.active) == 0 && len(s.pushQueue.queue) == 0
	})
	if calls.Load() != 3 {
		t.Fatal("retry count", calls.Load())
	}
	// A future Retry-After beyond the queue lifetime ends without retrying.
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		r := pushHTTPResponse(429)
		r.Header.Set("Retry-After", "3600")
		return r, nil
	})}
	s.mu.Lock()
	s.enqueuePushLocked(d, Alert{EventID: "next"}, "")
	s.mu.Unlock()
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.pushResults[d.ID].Code == "rate_limited" })
	if calls.Load() != 4 {
		t.Fatal("retry-after ignored")
	}
}

func TestPushReplacementRevocationAndDowngrade(t *testing.T) {
	s, _ := start(t)
	p := modernPushPhone(t, s)
	b := newBrowser(t)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
		entered <- struct{}{}
		<-release
		return pushHTTPResponse(410), nil
	})}
	savePhonePush(t, p, "enable", "0", b.sub("https://provider.test/old"))
	s.Alert(Alert{ID: "a", SessionID: "s", RunID: "r", EventID: "old"})
	<-entered
	v := savePhonePush(t, p, "replace", "1", b.sub("https://provider.test/new"))
	if v.Revision != "2" {
		t.Fatal("replacement")
	}
	close(release)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.pushQueue.active) == 0 })
	if d := s.Devices()[0]; d.Push == nil || !strings.HasSuffix(d.Push.Endpoint, "/new") || s.PushError(d.ID) != "" {
		t.Fatal("old 410 damaged new subscription")
	}
	var sent atomic.Int32
	var withPrompt atomic.Bool
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		var a Alert
		_ = json.Unmarshal(b.decrypt(t, body), &a)
		withPrompt.Store(a.Prompt != nil)
		sent.Add(1)
		return pushHTTPResponse(201), nil
	})}
	if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
		t.Fatal(err)
	}
	s.Alert(Alert{ID: "a", SessionID: "s", RunID: "r", EventID: "watch", Prompt: &Prompt{FP: "fp", Options: []Option{{Key: "1", Label: "Yes"}}}})
	waitFor(t, func() bool { return sent.Load() == 1 })
	if withPrompt.Load() {
		t.Fatal("watcher got action")
	}
	// A queued retry is removed immediately on revocation.
	s.mu.Lock()
	q := s.pushQueue
	d := s.devices[0]
	s.enqueuePushLocked(d, Alert{EventID: "queued"}, "")
	q.queue[len(q.queue)-1].due = s.now().Add(time.Minute)
	s.mu.Unlock()
	if err := s.Remove(d.ID); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	remaining := len(q.queue)
	s.mu.Unlock()
	if remaining != 0 {
		t.Fatal("revocation retained queued work")
	}
}

func TestPushDedupAndReceivingPhoneOnly(t *testing.T) {
	s, _ := start(t)
	s.SetHost(&fakeHost{})
	a := modernPushPhone(t, s)
	b := modernPushPhone(t, s)
	var countA, countB atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/a") {
			countA.Add(1)
		} else {
			countB.Add(1)
		}
		return pushHTTPResponse(201), nil
	})}
	savePhonePush(t, a, "a", "0", newBrowser(t).sub("https://provider.test/a"))
	savePhonePush(t, b, "b", "0", newBrowser(t).sub("https://provider.test/b"))
	a.say(t, map[string]any{"t": "visible", "on": true})
	a.say(t, map[string]string{"t": "open", "id": "session", "runId": "run", "hostId": a.welcome.HostID, "serverEpoch": a.welcome.ServerEpoch})
	a.say(t, map[string]string{"t": "ping"})
	until(t, a, "pong")
	alert := Alert{SessionID: "session", RunID: "run", EventID: "one"}
	s.Alert(alert)
	s.Alert(alert)
	waitFor(t, func() bool { return countB.Load() == 1 })
	if countA.Load() != 0 {
		t.Fatal("phone already viewing was alerted")
	}
	a.say(t, map[string]any{"t": "visible", "on": false})
	a.say(t, map[string]string{"t": "ping"})
	until(t, a, "pong")
	alert.EventID = "two"
	s.Alert(alert)
	waitFor(t, func() bool { return countA.Load() == 1 && countB.Load() == 2 })
}

func TestPushQueueExpiryAndStopRestart(t *testing.T) {
	s, _ := start(t)
	d := queueDevice(t, s, "expiry")
	var count atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) { count.Add(1); return pushHTTPResponse(201), nil })}
	s.mu.Lock()
	s.enqueuePushLocked(d, Alert{EventID: "expired"}, "")
	s.pushQueue.queue[0].expires = s.now().Add(-time.Second)
	s.mu.Unlock()
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.pushResults[d.ID].Code == "expired" })
	s.mu.Lock()
	s.enqueuePushLocked(d, Alert{EventID: "pending"}, "")
	s.pushQueue.queue[0].due = s.now().Add(time.Minute)
	s.mu.Unlock()
	s.Stop()
	if err := s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	queued := len(s.pushQueue.queue)
	s.mu.Unlock()
	if count.Load() != 0 || queued != 0 {
		t.Fatal("restart replayed queue")
	}
	s.Alert(Alert{EventID: "new"})
	waitFor(t, func() bool { return count.Load() == 1 })
}

func TestPushResolvedEventDoesNotRetryLateFailure(t *testing.T) {
	s, _ := start(t)
	d := queueDevice(t, s, "resolved")
	entered, release := make(chan struct{}), make(chan struct{})
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return pushHTTPResponse(503), nil
	})}
	s.Alert(Alert{SessionID: "session", RunID: "run", EventID: "old"})
	<-entered
	s.InvalidateAlert("session", "run")
	close(release)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.pushQueue.active) == 0 })
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pushQueue.queue) != 0 || s.pushResults[d.ID].Code != "superseded" {
		t.Fatal("resolved event was requeued")
	}
}

func TestPushNewQuestionSupersedesActiveRetry(t *testing.T) {
	s, _ := start(t)
	d := queueDevice(t, s, "new-question")
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			return pushHTTPResponse(503), nil
		}
		return pushHTTPResponse(201), nil
	})}
	s.Alert(Alert{SessionID: "session", RunID: "run", EventID: "old-question"})
	<-entered
	s.Alert(Alert{SessionID: "session", RunID: "run", EventID: "new-question"})
	close(release)
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pushResults[d.ID].State == "accepted" && len(s.pushQueue.active) == 0
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pushQueue.queue) != 0 || calls.Load() != 2 {
		t.Fatal("old question retained a retry")
	}
}

func TestPushExpiredSubscriptionStopsEvenWhenSaveFails(t *testing.T) {
	s, dir := start(t)
	p := modernPushPhone(t, s)
	sub := newBrowser(t).sub("https://provider.test/expired")
	savePhonePush(t, p, "enable", "0", sub)
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		close(entered)
		<-release
		return pushHTTPResponse(410), nil
	})}
	s.Alert(Alert{EventID: "first"})
	<-entered
	bad := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(bad, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.dir = bad
	s.mu.Unlock()
	close(release)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.pushQueue.active) == 0 })
	p.say(t, map[string]string{"t": "push-status", "requestId": "read"})
	v := pushReply(t, p, "read")
	if v.Enabled || v.Code != "subscription_gone" || v.Result == nil || v.Result.Code != "save_failed" {
		t.Fatalf("expired state: %+v", v)
	}
	s.Alert(Alert{EventID: "another"})
	s.mu.Lock()
	queued := len(s.pushQueue.queue)
	s.dir = dir
	s.mu.Unlock()
	if queued != 0 || calls.Load() != 1 {
		t.Fatal("expired subscription retried")
	}
	if v = savePhonePush(t, p, "same", "1", sub); v.Code != "subscription_gone" {
		t.Fatal("expired subscription reused")
	}
	if v = savePhonePush(t, p, "remove", "1", nil); v.Enabled || v.Code != "" || v.Revision != "2" {
		t.Fatal("repair failed", v)
	}
}
