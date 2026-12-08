package desktop

import (
	"context"
	"encoding/json"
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
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cloudflareSettingsTest(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.setPhone(true)
	a.state.Phone.Provider = string(tunnel.Cloudflare)
	a.state.Phone.CloudflareMode = tunnel.CloudflareAccount
	a.openSettings()
	tt := newTester(t, func() {
		c := ui.Current()
		mountTestApp(a)
		a.drain()
		a.followTheme()
		c.SetTheme(a.theme)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Background(bgCenter)).Children(func() { a.phoneSettings() })
	}, 850, 1100)
	return a, tt
}

func TestPhoneCloudflareAccountFlow(t *testing.T) {
	ui.TakeTurn(t)
	a, tt := cloudflareSettingsTest(t)
	var logins atomic.Int32
	a.phone.cloudflareLogin = func(context.Context, func(string)) error { logins.Add(1); return nil }
	type configCall struct {
		options tunnel.CloudflareOptions
		create  bool
	}
	configured := make(chan configCall, 1)
	a.phone.cloudflareConfigure = func(_ context.Context, options tunnel.CloudflareOptions, create bool) error {
		configured <- configCall{options, create}
		return nil
	}
	started := make(chan tunnel.CloudflareOptions, 1)
	a.phone.cloudflareRun = func(ctx context.Context, port int, options tunnel.CloudflareOptions, token string, ready func(string)) error {
		started <- options
		ready("https://phone.example.com")
		<-ctx.Done()
		return ctx.Err()
	}
	click(t, tt, "登录 Cloudflare")
	waitUI(t, tt, func() bool { return a.phone.cloudflareStatus == T("Signed in to Cloudflare") })
	if logins.Load() != 1 || a.phone.tunnelURL != "" {
		t.Fatal("login started an unconfigured tunnel")
	}
	typeField(t, tt, "隧道名称或 ID", "carrel")
	typeField(t, tt, "公网地址", "https://phone.example.com")
	click(t, tt, "创建并绑定")
	waitUI(t, tt, func() bool { return a.phone.cloudflareStatus == T("Hostname is bound. Connect when ready.") })
	call := <-configured
	if !call.create || call.options.Tunnel != "carrel" || call.options.URL != "https://phone.example.com" {
		t.Fatal(call)
	}
	click(t, tt, "连接")
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	if options := <-started; options.Mode != tunnel.CloudflareAccount || options.Tunnel != "carrel" {
		t.Fatal(options)
	}
	click(t, tt, "配对手机")
	if !strings.HasPrefix(a.phone.qrFor, "https://phone.example.com/#") {
		t.Fatal(a.phone.qrFor)
	}
	checkTunnelHost(t, a, "phone.example.com", http.StatusOK)
	saveCloudflareShot(t, tt, "account")
	click(t, tt, "Token")
	if a.phone.qr != nil || a.phone.tunnelURL != "" || a.state.Phone.CloudflareMode != tunnel.CloudflareToken {
		t.Fatal("mode change retained old URL")
	}
	checkTunnelHost(t, a, "phone.example.com", http.StatusForbidden)
}

func TestPhoneCloudflareTokenFlow(t *testing.T) {
	ui.TakeTurn(t)
	a, tt := cloudflareSettingsTest(t)
	click(t, tt, "Token")
	const secret = "test-token-not-in-workspace-json"
	seen := make(chan string, 2)
	a.phone.cloudflareRun = func(ctx context.Context, port int, options tunnel.CloudflareOptions, token string, ready func(string)) error {
		seen <- token
		ready("https://token.example.com")
		<-ctx.Done()
		return ctx.Err()
	}
	typeField(t, tt, "公网地址", "https://token.example.com")
	typeField(t, tt, "Tunnel Token", secret)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), secret) {
		t.Fatal("token displayed in clear text")
	}
	click(t, tt, "连接")
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	if <-seen != secret {
		t.Fatal("token did not reach worker")
	}
	if a.settings.cloudflareToken != "" {
		t.Fatal("saved token still in form")
	}
	state, _ := json.Marshal(a.state)
	if strings.Contains(string(state), secret) {
		t.Fatal("token in workspace state")
	}
	stored, err := tunnel.LoadToken(filepath.Join(a.store.Dir, "phone"))
	if err != nil || stored != secret {
		t.Fatal("saved token missing", err)
	}
	saveCloudflareShot(t, tt, "token")
	// Reopen settings and reconnect with an empty input, using the saved token.
	a.openSettings()
	publishFrame(tt)
	click(t, tt, "重新连接")
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	if <-seen != secret {
		t.Fatal("saved token not restored")
	}
}

func TestPhoneCloudflareCancelledLogin(t *testing.T) {
	ui.TakeTurn(t)
	a, tt := cloudflareSettingsTest(t)
	a.phone.cloudflareLogin = func(ctx context.Context, progress func(string)) error {
		progress("Open the authorization link")
		<-ctx.Done()
		progress("late login output")
		return errors.New("cancelled login")
	}
	click(t, tt, "登录 Cloudflare")
	waitUI(t, tt, func() bool { return a.phone.tunnelMessage != "" })
	click(t, tt, "Token")
	<-a.phone.tunnelDone
	publishFrame(tt)
	if a.phone.tunnelMessage != "" || a.phone.tunnelErr != nil || a.phone.tunnelLogin {
		t.Fatal("cancelled login mutated new mode")
	}
}

func TestPhoneCloudflareSettingsDialog(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.setPhone(true)
	a.state.Phone.Provider = string(tunnel.Cloudflare)
	a.state.Phone.CloudflareMode = tunnel.CloudflareAccount
	a.state.Phone.CloudflareTunnel = "carrel"
	a.state.Phone.CloudflareURL = "https://phone.example.com"
	a.phone.cloudflareRun = func(ctx context.Context, _ int, _ tunnel.CloudflareOptions, _ string, ready func(string)) error {
		ready("https://phone.example.com")
		<-ctx.Done()
		return ctx.Err()
	}
	a.openSettingsAt(settingsPhone)
	tt := newTester(t, func() {
		c := ui.Current()
		mountTestApp(a)
		a.drain()
		a.followTheme()
		c.SetTheme(a.theme)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bgCenter))
		a.settingsDialog()
	}, 1024, 768)
	tt.Advance(time.Second)
	for _, label := range []string{T("Sign in to Cloudflare"), T("Tunnel name or ID"), T("Public URL"), T("Create and bind")} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 1024 || r.Y < 0 || r.Y+r.H > 684 {
			t.Fatalf("account control outside the dialog: %s %+v", label, r)
		}
	}
	saveCloudflareShot(t, tt, "dialog-account")
	click(t, tt, T("Connect"))
	waitUI(t, tt, func() bool { return a.phone.tunnelURL != "" })
	click(t, tt, T("Pair a phone"))
	tt.Scroll(ui.Point{X: 800, Y: 480}, 0, 400)
	tt.Advance(time.Second)
	click(t, tt, T("Hide"))
	if a.phone.pairing {
		t.Fatal("pairing controls cannot be reached by scrolling")
	}
	tt.Scroll(ui.Point{X: 800, Y: 480}, 0, -1000)
	click(t, tt, "Token")
	saveCloudflareShot(t, tt, "dialog-token")
	click(t, tt, T("Done"))
	if a.settingsOpen {
		t.Fatal("settings footer is not accessible")
	}
}

func saveCloudflareShot(t *testing.T, tt *ui.Tester, mode string) {
	t.Helper()
	dir := os.Getenv("CARREL_CLOUDFLARE_SCREENSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, mode+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tt.Advance(time.Second)
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
