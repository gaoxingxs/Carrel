package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestPublicURL(t *testing.T) {
	for _, tc := range []struct {
		p          Provider
		line, want string
	}{
		{Cloudflare, "INF | https://some-random-name.trycloudflare.com |", "https://some-random-name.trycloudflare.com"},
		{Cloudflare, `{"url":"https://some-random-name.trycloudflare.com/"}`, "https://some-random-name.trycloudflare.com"},
		{Cloudflare, "https://developers.cloudflare.com https://eviltrycloudflare.com https://a.trycloudflare.com.evil", ""},
		{DevTunnel, "Hosting port 7391 at https://abc.euw.devtunnels.ms:7391/, https://abc-7391.euw.devtunnels.ms/ and inspect it at https://abc-7391-inspect.euw.devtunnels.ms/", "https://abc-7391.euw.devtunnels.ms"},
		{DevTunnel, "https://abc-7391-inspect.euw.devtunnels.ms/", ""},
		{DevTunnel, "https://abc-8080.euw.devtunnels.ms/", ""},
		{DevTunnel, "https://abc-7391.euw.devtunnels.ms.evil/", ""},
	} {
		if got := publicURL(tc.p, 7391, tc.line); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestOutputBoundsAndSplitLines(t *testing.T) {
	var lines []string
	o := &output{onLine: func(s string) { lines = append(lines, s) }}
	for _, s := range []string{"\x1b[32mhttps://abc", ".trycloudflare.com\x1b[0m\r\n", "中文\n"} {
		_, _ = o.Write([]byte(s))
	}
	if len(lines) != 2 || lines[0] != "https://abc.trycloudflare.com" || lines[1] != "中文" {
		t.Fatal(lines)
	}
	o.onLine = nil
	_, _ = o.Write([]byte(strings.Repeat("x", 2<<20)))
	if len(o.tail) > outputLimit || len(o.line) >= outputLimit || cap(o.line) > 2*outputLimit {
		t.Fatal("unbounded output")
	}
}

// The real exec lifecycle, including hidden Windows processes, without
// requiring an account or opening any public network listener.
func TestTunnelHelper(t *testing.T) {
	if os.Getenv("CARREL_TUNNEL_HELPER") != "1" {
		return
	}
	mode := os.Args[len(os.Args)-1]
	switch mode {
	case "cloudflare", "noready":
		fmt.Fprintln(os.Stderr, "https://some-random-name.trycloudflare.com")
		if mode == "cloudflare" {
			fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
		}
	case "devtunnel":
		fmt.Println("Hosting port 7391 at https://abc-7391.euw.devtunnels.ms/ and inspect it at https://abc-7391-inspect.euw.devtunnels.ms/")
		fmt.Println("Ready to accept connections for tunnel: abc")
	case "fail":
		fmt.Fprintln(os.Stderr, "upstream connection refused")
		os.Exit(12)
	case "env":
		if os.Getenv("TUNNEL_TOKEN") != "" || os.Getenv("NO_COLOR") != "1" {
			os.Exit(13)
		}
		os.Exit(0)
	}
	for {
		time.Sleep(time.Second)
	}
}

func helper(t *testing.T, mode string) (string, []string) {
	t.Helper()
	t.Setenv("CARREL_TUNNEL_HELPER", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe, []string{"-test.run=^TestTunnelHelper$", "--", mode}
}

func TestClientReadyAndCancellation(t *testing.T) {
	for _, p := range []Provider{Cloudflare, DevTunnel} {
		t.Run(string(p), func(t *testing.T) {
			path, args := helper(t, string(p))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ready := make(chan string, 1)
			done := make(chan error, 1)
			go func() { done <- runHost(ctx, path, args, p, 7391, 5*time.Second, func(url string) { ready <- url }) }()
			select {
			case base := <-ready:
				if !strings.HasPrefix(base, "https://") || strings.Contains(base, "inspect") {
					t.Fatal(base)
				}
			case err := <-done:
				t.Fatalf("exited before ready: %v", err)
			case <-time.After(8 * time.Second):
				t.Fatal("never ready")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("client process survived cancellation")
			}
		})
	}
}

func TestClientTimeoutAndFailure(t *testing.T) {
	path, args := helper(t, "noready")
	err := runHost(context.Background(), path, args, Cloudflare, 7391, 300*time.Millisecond, func(string) { t.Error("URL alone is not readiness") })
	if !errors.Is(err, ErrStartupTimeout) {
		t.Fatal(err)
	}
	path, args = helper(t, "fail")
	err = runHost(context.Background(), path, args, Cloudflare, 7391, 5*time.Second, nil)
	if err == nil || !strings.Contains(err.Error(), "upstream connection refused") {
		t.Fatal(err)
	}
	path, args = helper(t, "env")
	t.Setenv("TUNNEL_TOKEN", "must-not-reach-client")
	if out, err := runCommand(context.Background(), path, args, nil); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

func TestHostCommandScope(t *testing.T) {
	args := strings.Join(hostArgs(Cloudflare, 12345, "isolated.yml"), " ")
	if !strings.Contains(args, "--config isolated.yml") || !strings.Contains(args, "--url http://127.0.0.1:12345") || !strings.Contains(args, "--no-autoupdate") {
		t.Fatal(args)
	}
	args = strings.Join(hostArgs(DevTunnel, 12345, ""), " ")
	if !strings.Contains(args, "-p 12345") || !strings.Contains(args, "--allow-anonymous") || !strings.Contains(args, "--expiration 1h") {
		t.Fatal(args)
	}
}

// Opt in explicitly: this exposes only a disposable HTTP test server, never
// the user's Carrel data or terminals. The clients must already be on PATH.
func TestInstalledTunnelPublicHTTP(t *testing.T) {
	p := Provider(os.Getenv("CARREL_TEST_PUBLIC_TUNNEL"))
	if !p.Valid() {
		t.Skip("set CARREL_TEST_PUBLIC_TUNNEL=cloudflare or devtunnel")
	}
	const marker = "Carrel tunnel verification"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			defer cancel()
			kind, data, err := conn.Read(ctx)
			if err == nil {
				_ = conn.Write(ctx, kind, data)
			}
			return
		}
		fmt.Fprint(w, marker)
	}))
	defer srv.Close()
	_, portText, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() { done <- Run(ctx, p, port, func(base string) { ready <- base }) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("client did not exit")
		}
	}()
	var base string
	select {
	case base = <-ready:
	case err := <-done:
		done <- err
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	t.Logf("%s ready: %s", p.Name(), base)
	client := &http.Client{Timeout: 8 * time.Second}
	var last string
	for i := 0; i < 6; i++ {
		resp, err := client.Get(base)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			last = fmt.Sprintf("%d %s", resp.StatusCode, body)
			if resp.StatusCode == 200 && string(body) == marker {
				wsCtx, wsCancel := context.WithTimeout(ctx, 10*time.Second)
				defer wsCancel()
				conn, _, err := websocket.Dial(wsCtx, "wss://"+strings.TrimPrefix(base, "https://")+"/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{base}}})
				if err != nil {
					t.Fatal(err)
				}
				defer conn.CloseNow()
				if err := conn.Write(wsCtx, websocket.MessageBinary, []byte(marker)); err != nil {
					t.Fatal(err)
				}
				_, payload, err := conn.Read(wsCtx)
				if err != nil || string(payload) != marker {
					t.Fatalf("WebSocket round trip: %s, %v", payload, err)
				}
				return
			}
		} else {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
	t.Fatal(last)
}
