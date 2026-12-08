package desktop

import (
	"context"
	"errors"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"carrel/internal/tunnel"
	"github.com/egoist/mygo/ui"
)

func TestPhoneTunnelUI(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	var active, peak atomic.Int32
	a.phone.tunnelRun = func(ctx context.Context, p tunnel.Provider, port int, ready func(string)) error {
		n := active.Add(1)
		defer active.Add(-1)
		if n > peak.Load() {
			peak.Store(n)
		}
		if port == 0 {
			return errors.New("missing actual port")
		}
		if p == tunnel.Cloudflare {
			ready("https://carrel-test.trycloudflare.com")
		} else {
			ready("https://carrel-test-7391.euw.devtunnels.ms")
		}
		<-ctx.Done()
		// Simulate a late callback while the old process is being reaped.
		ready("https://stale.trycloudflare.com")
		return ctx.Err()
	}
	tt := newTester(t, a.view, 1300, 1000)
	a.openSettingsAt(settingsPhone)
	publishFrame(tt)
	tt.Advance(time.Second)
	togglePhoneAccess(t, tt)
	waitUI(t, tt, func() bool { return a.phoneRunning() && len(a.phone.addrs) > 0 })
	selectPhoneAddress(t, tt, tunnel.Cloudflare.Name())
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	if a.state.Phone.Provider != string(tunnel.Cloudflare) {
		t.Fatal(a.state.Phone)
	}
	click(t, tt, "配对手机")
	if !strings.HasPrefix(a.phone.qrFor, "https://carrel-test.trycloudflare.com/#") || a.phone.qr == nil {
		t.Fatal("QR does not use public URL")
	}
	checkTunnelHost(t, a, "carrel-test.trycloudflare.com", http.StatusOK)
	selectPhoneAddress(t, tt, tunnel.DevTunnel.Name())
	waitUI(t, tt, func() bool { return strings.Contains(a.phone.tunnelURL, "devtunnels.ms") })
	if peak.Load() != 1 {
		t.Fatal("overlapping tunnel clients")
	}
	checkTunnelHost(t, a, "carrel-test.trycloudflare.com", http.StatusForbidden)
	checkTunnelHost(t, a, "carrel-test-7391.euw.devtunnels.ms", http.StatusOK)
	if strings.Contains(a.phone.qrFor, "stale") || !strings.Contains(a.phone.qrFor, "devtunnels.ms/#") {
		t.Fatal(a.phone.qrFor)
	}
	if out := os.Getenv("CARREL_TUNNEL_SCREENSHOT"); out != "" {
		if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	togglePhoneAccess(t, tt)
	waitUI(t, tt, func() bool { return active.Load() == 0 })
	if a.phoneRunning() || a.phone.tunnelURL != "" || a.phone.qr != nil {
		t.Fatal("phone access did not stop")
	}
}

func selectPhoneAddress(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RolePopUpButton, "地址")
	if !ok {
		t.Fatal("address dropdown missing")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Advance(time.Second)
	option, ok := tt.AccessByRole(ui.RoleListItem, name)
	if !ok {
		t.Fatalf("address option %s missing", name)
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
}

func checkTunnelHost(t *testing.T, a *App, host string, want int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://"+a.phone.srv.Addr()+"/", nil)
	req.Host = host
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("host %s: %d, want %d", host, resp.StatusCode, want)
	}
}

func TestPhoneTunnelFailureAndRetry(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.state.Phone.Provider = string(tunnel.Cloudflare)
	var tries atomic.Int32
	a.phone.tunnelRun = func(ctx context.Context, _ tunnel.Provider, _ int, ready func(string)) error {
		if tries.Add(1) == 1 {
			return tunnel.ErrMissingCLI
		}
		ready("https://retry.trycloudflare.com")
		<-ctx.Done()
		return ctx.Err()
	}
	a.setPhone(true)
	a.openSettingsAt(settingsPhone)
	tt := newTester(t, a.view, 1300, 1000)
	waitUI(t, tt, func() bool { return a.phone.tunnelErr != nil })
	if a.phoneBase() != "" || tt.HasText("配对手机") || !tt.HasText("请先安装 cloudflared") {
		t.Fatal("failure fell back to a LAN pairing URL")
	}
	click(t, tt, "连接")
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	if !tt.HasText("配对手机") {
		t.Fatal("pairing did not recover")
	}
	a.shutdown()
	select {
	case <-a.phone.tunnelDone:
	default:
		t.Fatal("shutdown did not wait for the client")
	}
}

func TestPhoneTunnelPendingSwitch(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.state.Phone.Address = "https://custom.example"
	a.state.Phone.Provider = string(tunnel.Cloudflare)
	started := make(chan struct{})
	a.phone.tunnelRun = func(ctx context.Context, _ tunnel.Provider, _ int, ready func(string)) error {
		close(started)
		<-ctx.Done()
		ready("https://stale.trycloudflare.com")
		return ctx.Err()
	}
	a.setPhone(true)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	if a.phoneBase() != "" {
		t.Fatal("pending tunnel used manual address")
	}
	a.state.Phone.Provider = ""
	a.stopPhoneTunnel()
	<-a.phone.tunnelDone
	a.drain()
	if a.phoneBase() != "https://custom.example" || a.phone.tunnelURL != "" {
		t.Fatal("late callback overwrote custom address")
	}
	checkTunnelHost(t, a, "stale.trycloudflare.com", http.StatusForbidden)
	checkTunnelHost(t, a, "custom.example", http.StatusOK)
}
