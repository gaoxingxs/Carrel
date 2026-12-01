package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type pushRoundTrip func(*http.Request) (*http.Response, error)

func (f pushRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func pushHTTPResponse(status int) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("secret provider error"))}
}

func TestPushTransportResultsAndPayload(t *testing.T) {
	s, _ := start(t)
	b := newBrowser(t)
	sub := b.sub("https://provider.test/private-token")
	for _, c := range []struct {
		status      int
		state, code string
		retry       bool
	}{{201, "accepted", "", false}, {403, "failed", "authentication_failed", false}, {410, "failed", "subscription_gone", false}, {429, "failed", "rate_limited", true}, {503, "failed", "service_rejected", true}} {
		s.pushClient = &http.Client{Transport: pushRoundTrip(func(r *http.Request) (*http.Response, error) {
			payload, _ := io.ReadAll(r.Body)
			if len(payload) > 4096 {
				t.Error("oversized ciphertext")
			}
			if string(b.decrypt(t, payload)) != "{}" {
				t.Error("bad encryption")
			}
			resp := pushHTTPResponse(c.status)
			resp.Header.Set("Retry-After", "30")
			return resp, nil
		})}
		r := s.postPush(t.Context(), sub, []byte("{}"))
		if r.state != c.state || r.code != c.code || r.retry != c.retry || r.retryAfter != 30*time.Second && c.retry {
			t.Fatalf("status %d %+v", c.status, r)
		}
	}
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret private-token") })}
	r := s.postPush(t.Context(), sub, []byte("{}"))
	if r.state != "unknown" || r.retry || strings.Contains(r.code, "secret") {
		t.Fatalf("ambiguous network %+v", r)
	}
	long := Alert{HostID: "host", SessionID: "session", RunID: "run", EventID: "event", Title: strings.Repeat("标", 1000), Body: strings.Repeat("正文", 3000), Prompt: &Prompt{FP: "fp", Options: []Option{{Key: "1", Label: strings.Repeat("choice", 2000)}}}}
	payload, err := pushPayload(long)
	if err != nil || len(payload) > 3072 {
		t.Fatal("payload not bounded", err)
	}
	if !strings.Contains(string(payload), `"runId":"run"`) || strings.Contains(string(payload), `"prompt"`) {
		t.Fatal("routing lost or prompt not removed")
	}
	_, err = pushPayload(Alert{HostID: strings.Repeat("x", 5000)})
	if !errors.Is(err, errPushPayload) {
		t.Fatal("oversized identity accepted")
	}
}

func TestPushVAPIDCacheReuseReopenAndExpiry(t *testing.T) {
	s, dir := start(t)
	sub := newBrowser(t).sub("https://provider.test/token")
	first, err := s.vapidAuth(sub)
	if err != nil {
		t.Fatal(err)
	}
	checkVAPID(t, s, first, "https://provider.test")
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			v, err := s.vapidAuth(sub)
			if err != nil || v != first {
				t.Error("concurrent token refresh", err)
			}
		})
	}
	wg.Wait()
	reopened, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := reopened.vapidAuth(sub)
	if err != nil || v != first {
		t.Fatal("reopen refreshed token", err)
	}
	now := time.Now().Add(11*time.Hour + 56*time.Minute)
	s.mu.Lock()
	s.now = func() time.Time { return now }
	s.mu.Unlock()
	v, err = s.vapidAuth(sub)
	if err != nil || v == first {
		t.Fatal("near-expiry token not refreshed", err)
	}
	if err := os.WriteFile(filepath.Join(dir, vapidCacheFile), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.vapidAuth(sub); err != nil {
		t.Fatal("damaged cache not recoverable", err)
	}
	// A full cache cannot grow with unbounded subscription origins.
	s.vapidMu.Lock()
	s.vapidTokens = map[string]vapidToken{}
	for i := range 64 {
		s.vapidTokens[string(rune(i))] = vapidToken{Issued: now, Expires: now.Add(12 * time.Hour)}
	}
	s.vapidMu.Unlock()
	if _, err = s.vapidAuth(sub); err == nil {
		t.Fatal("unbounded cache")
	}
	s.mu.Lock()
	now = now.Add(2 * time.Hour)
	s.mu.Unlock()
	if _, err = s.vapidAuth(sub); err != nil {
		t.Fatal("unreferenced older tokens were not evicted", err)
	}
	if len(s.vapidTokens) != 64 {
		t.Fatal("cache bound changed")
	}
}

func TestPushExplicitNetworkUnknownDoesNotRetry(t *testing.T) {
	s, _ := start(t)
	p := modernPushPhone(t, s)
	s.pushClient = &http.Client{Transport: pushRoundTrip(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })}
	savePhonePush(t, p, "enable", "0", newBrowser(t).sub("https://provider.test/token"))
	p.say(t, map[string]string{"t": "push-test", "requestId": "test", "pushRevision": "1"})
	pushReply(t, p, "test")
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pushResults[p.welcome.Device].State == "unknown"
	})
	p.say(t, map[string]string{"t": "push-status", "requestId": "read"})
	v := pushReply(t, p, "read")
	if !v.Enabled || v.Result.State != "unknown" {
		t.Fatalf("unknown %+v", v)
	}
	s.mu.Lock()
	queued := len(s.pushQueue.queue)
	s.mu.Unlock()
	if queued != 0 {
		t.Fatal("ambiguous request retried")
	}
}
