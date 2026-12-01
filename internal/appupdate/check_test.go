package appupdate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func releaseClient(t *testing.T, status int, body string) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != LatestURL || r.Method != http.MethodGet || r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("User-Agent") == "" {
			t.Errorf("unexpected request: %+v", r)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > Timeout {
			t.Error("request has no bounded deadline")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"X-Ratelimit-Remaining": {"0"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

func TestCheckVersionComparison(t *testing.T) {
	for _, tc := range []struct {
		current, tag string
		newer, known bool
	}{
		{"0.5.0", "v0.5.0", false, true},
		{"v0.5.0", "v0.5.1", true, true},
		{"0.9.0", "v0.10.0", true, true},
		{"0.10.0", "v0.9.9", false, true},
		{"1.0.0", "v0.99.99", false, true},
		{"0.5.0-rc.2", "v0.5.0", true, true},
		{"0.6.0-beta.1", "v0.5.0", false, true},
		{"", "v0.5.0", false, false},
		{"(devel)", "v0.5.0", false, false},
	} {
		t.Run(tc.current+"/"+tc.tag, func(t *testing.T) {
			client := releaseClient(t, 200, `{"tag_name":"`+tc.tag+`","html_url":"https://untrusted.example/","body":"release notes"}`)
			r, err := Check(context.Background(), client, tc.current)
			if err != nil || r.Newer != tc.newer || r.Comparable != tc.known || r.URL != RepositoryURL+"/releases/tag/"+tc.tag {
				t.Fatalf("release=%+v err=%v", r, err)
			}
		})
	}
}

func TestCheckRejectsUnusableResponses(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"no release", "", 404, ErrNoRelease},
		{"rate limit", "", 403, ErrRateLimit},
		{"too many", "", 429, ErrRateLimit},
		{"server error", "", 502, nil},
		{"not JSON", "<html>bad gateway</html>", 200, ErrResponse},
		{"missing tag", `{}`, 200, ErrResponse},
		{"draft", `{"tag_name":"v1.0.0","draft":true}`, 200, ErrResponse},
		{"prerelease flag", `{"tag_name":"v1.0.0","prerelease":true}`, 200, ErrResponse},
		{"prerelease tag", `{"tag_name":"v1.0.0-rc.1"}`, 200, ErrResponse},
		{"bad tag", `{"tag_name":"../other"}`, 200, ErrResponse},
		{"leading zero", `{"tag_name":"v01.0.0"}`, 200, ErrResponse},
		{"overflow", `{"tag_name":"v999999999999999999999.0.0"}`, 200, ErrResponse},
		{"oversized", strings.Repeat(" ", maxResponse+1), 200, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Check(context.Background(), releaseClient(t, tc.status, tc.body), "0.5.0")
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error=%v, want %v", err, tc.want)
			}
		})
	}
}

func TestCheckCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	_, err := Check(ctx, client, "0.5.0")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
