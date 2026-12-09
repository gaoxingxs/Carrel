package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func startLocalBackend(t *testing.T) (int, *httptest.Server) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen-Host", r.Host)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(r.Method + ":" + string(body)))
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		// Send seen host as first text frame, then echo everything back.
		_ = c.Write(r.Context(), websocket.MessageText, []byte("host:"+r.Host))
		for {
			mt, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if err := c.Write(r.Context(), mt, data); err != nil {
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	_, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	return port, srv
}

func TestRelayHTTPAndWebSocketEndToEnd(t *testing.T) {
	port, _ := startLocalBackend(t)

	const secret = "test-relay-secret-token-1234"
	relayHandler, err := NewServer(secret)
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	// Before desktop connects, HTTP requests get 503 and health reports connected=false.
	resp, err := http.Get(relaySrv.URL + "/hello")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("offline status = %d, want 503", resp.StatusCode)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	readyCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- Connect(ctx, relaySrv.URL, secret, port, func(base string) {
			readyCh <- base
		})
	}()

	select {
	case base := <-readyCh:
		if base != relaySrv.URL {
			t.Fatalf("ready base = %q, want %q", base, relaySrv.URL)
		}
	case err := <-errCh:
		t.Fatalf("Connect exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for relay ready")
	}

	// Health endpoint reports connected=true.
	hResp, err := http.Get(relaySrv.URL + PathHealth)
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		OK        bool `json:"ok"`
		Connected bool `json:"connected"`
	}
	if err := json.NewDecoder(hResp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	hResp.Body.Close()
	if !health.OK || !health.Connected {
		t.Fatalf("health = %+v, want ok=true connected=true", health)
	}

	// HTTP POST forwarding preserves body and Host header.
	postResp, err := http.Post(relaySrv.URL+"/hello", "text/plain", bytes.NewBufferString("ping-carrel"))
	if err != nil {
		t.Fatal(err)
	}
	postBody, _ := io.ReadAll(postResp.Body)
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusOK || string(postBody) != "POST:ping-carrel" {
		t.Fatalf("POST response = %d %q", postResp.StatusCode, string(postBody))
	}
	wantHost := strings.TrimPrefix(relaySrv.URL, "http://")
	if got := postResp.Header.Get("X-Seen-Host"); got != wantHost {
		t.Fatalf("X-Seen-Host = %q, want %q", got, wantHost)
	}

	// WebSocket binary + text forwarding preserves frames and Host header.
	wsURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http") + "/ws"
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wsCancel()
	phoneConn, _, err := websocket.Dial(wsCtx, wsURL, nil)
	if err != nil {
		t.Fatalf("phone ws dial: %v", err)
	}
	defer phoneConn.Close(websocket.StatusNormalClosure, "")

	mt, data, err := phoneConn.Read(wsCtx)
	if err != nil {
		t.Fatalf("read host greeting: %v", err)
	}
	if mt != websocket.MessageText || string(data) != "host:"+wantHost {
		t.Fatalf("greeting = %v %q, want host:%s", mt, string(data), wantHost)
	}

	payload := []byte{0x00, 0x01, 0xfe, 0xff, 'N', 'o', 'i', 's', 'e'}
	if err := phoneConn.Write(wsCtx, websocket.MessageBinary, payload); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	mt, echoed, err := phoneConn.Read(wsCtx)
	if err != nil {
		t.Fatalf("read binary echo: %v", err)
	}
	if mt != websocket.MessageBinary || !bytes.Equal(echoed, payload) {
		t.Fatalf("binary echo = %v %x, want %x", mt, echoed, payload)
	}

	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Connect error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Connect did not exit on cancel")
	}
}

func TestRelayRejectsInvalidToken(t *testing.T) {
	relayHandler, err := NewServer("correct-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = Connect(ctx, relaySrv.URL, "wrong-secret-token", 7391, func(string) {
		t.Error("ready must not be called for unauthorized token")
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestRelayNormalizeURLRequiresHTTPSForRemote(t *testing.T) {
	if _, err := NormalizeURL("http://relay.example.com"); err == nil {
		t.Fatal("expected http:// remote relay URL to be rejected")
	}
	for _, okURL := range []string{
		"https://relay.example.com",
		"https://relay.example.com/sub/",
		"http://127.0.0.1:8080",
		"http://localhost:8080",
		"http://[::1]:8080",
	} {
		if _, err := NormalizeURL(okURL); err != nil {
			t.Fatalf("NormalizeURL(%q) unexpected error: %v", okURL, err)
		}
	}
}

func TestLocalTargetURLBlocksSSRF(t *testing.T) {
	for _, bad := range []string{
		"",
		"@evil.com/secret",
		":80@evil.com/",
		"evil.com/path",
		"/bad\r\nHeader: injected",
	} {
		if got, err := localTargetURL("http", 7391, bad); err == nil {
			t.Fatalf("localTargetURL(%q) = %q, want error", bad, got)
		}
	}
	for _, good := range []string{"/", "/ws", "/hello?a=1&b=2"} {
		got, err := localTargetURL("http", 7391, good)
		if err != nil || !strings.HasPrefix(got, "http://127.0.0.1:7391/") {
			t.Fatalf("localTargetURL(%q) = %q, %v", good, got, err)
		}
	}
}

func TestRelayLargeHTTPPayloadNoBase64Overflow(t *testing.T) {
	port, _ := startLocalBackend(t)
	const secret = "large-payload-secret-token"
	relayHandler, err := NewServer(secret)
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyCh := make(chan string, 1)
	go func() {
		_ = Connect(ctx, relaySrv.URL, secret, port, func(base string) { readyCh <- base })
	}()
	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for relay ready")
	}

	// 3.8 MiB body: would expand to ~5.1 MiB under JSON Base64 and disconnect
	// the control WebSocket if not binary-framed.
	big := bytes.Repeat([]byte("A"), 3800*1024)
	resp, err := http.Post(relaySrv.URL+"/hello", "application/octet-stream", bytes.NewReader(big))
	if err != nil {
		t.Fatalf("large POST failed: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read large response: %v", err)
	}
	if resp.StatusCode != http.StatusOK || len(got) != len("POST:")+len(big) {
		t.Fatalf("large POST status=%d len=%d, want 200 len=%d", resp.StatusCode, len(got), len("POST:")+len(big))
	}
	if !relayHandler.Connected() {
		t.Fatal("control WebSocket disconnected after large HTTP payload")
	}
}

func TestRelayWebSocketPreservesStrictOrder(t *testing.T) {
	port, _ := startLocalBackend(t)
	const secret = "ordered-ws-secret-token"
	relayHandler, err := NewServer(secret)
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyCh := make(chan string, 1)
	go func() {
		_ = Connect(ctx, relaySrv.URL, secret, port, func(base string) { readyCh <- base })
	}()
	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for relay ready")
	}

	wsURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http") + "/ws"
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer wsCancel()
	phoneConn, _, err := websocket.Dial(wsCtx, wsURL, nil)
	if err != nil {
		t.Fatalf("phone ws dial: %v", err)
	}
	defer phoneConn.Close(websocket.StatusNormalClosure, "")

	// Drain initial greeting frame.
	if _, _, err := phoneConn.Read(wsCtx); err != nil {
		t.Fatalf("read greeting: %v", err)
	}

	const total = 100
	writeErr := make(chan error, 1)
	go func() {
		for i := range total {
			msg := []byte("seq-" + strconv.Itoa(i))
			if err := phoneConn.Write(wsCtx, websocket.MessageBinary, msg); err != nil {
				writeErr <- err
				return
			}
		}
		writeErr <- nil
	}()

	for i := range total {
		mt, data, err := phoneConn.Read(wsCtx)
		if err != nil {
			t.Fatalf("read frame %d: %v", i, err)
		}
		want := "seq-" + strconv.Itoa(i)
		if mt != websocket.MessageBinary || string(data) != want {
			t.Fatalf("frame %d out of order: got (%v, %q), want %q", i, mt, string(data), want)
		}
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("write burst: %v", err)
	}
}

func TestRelayAuthRateLimit(t *testing.T) {
	relayHandler, err := NewServer("rate-limit-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	for i := range authFailLimit {
		req, _ := http.NewRequest(http.MethodGet, relaySrv.URL+PathConnect, nil)
		req.Header.Set("Authorization", "Bearer wrong-token")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i, resp.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, relaySrv.URL+PathConnect, nil)
	req.Header.Set("Authorization", "Bearer rate-limit-secret-token")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("blocked attempt status = %d, want 429", resp.StatusCode)
	}
}
