package desktop

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/relay"
	"carrel/internal/tunnel"
	"github.com/egoist/mygo/ui"
)

func TestPhoneCustomRelayEndToEnd(t *testing.T) {
	ui.TakeTurn(t)
	const secret = "my-custom-relay-secret-2026"
	relayHandler, err := relay.NewServer(secret)
	if err != nil {
		t.Fatal(err)
	}
	relaySrv := httptest.NewServer(relayHandler)
	defer relaySrv.Close()

	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.state.Phone.On = true
	a.state.Phone.Provider = string(tunnel.Relay)
	a.state.Phone.RelayURL = relaySrv.URL
	a.openSettings()
	a.settings.relayToken = secret
	a.startPhone()
	defer a.stopPhone()

	tt := newTester(t, a.view, 1200, 800)
	waitUI(t, tt, func() bool {
		return a.phone.tunnelURL == relaySrv.URL && !a.phone.tunnelStarting
	})

	// Token should be cleared from the settings form and saved encrypted on disk.
	if a.settings.relayToken != "" {
		t.Fatal("relay token was not cleared from form after save")
	}
	saved, err := tunnel.LoadRelayToken(filepath.Join(a.store.Dir, "phone"))
	if err != nil || saved != secret {
		t.Fatalf("LoadRelayToken = %q, %v; want %q", saved, err, secret)
	}

	// Phone browser request through the relay reaches Carrel's embedded web app.
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(relaySrv.URL + "/")
	if err != nil {
		t.Fatalf("GET / via relay: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("GET / via relay = %d (%d bytes)", resp.StatusCode, len(body))
	}

	// Stopping the tunnel disconnects cleanly and revokes host allowance.
	a.stopPhoneTunnel()
	if a.phone.tunnelURL != "" {
		t.Fatalf("tunnelURL after stop = %q", a.phone.tunnelURL)
	}
}
