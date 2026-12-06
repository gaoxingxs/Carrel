package desktop

import (
	"strings"

	"carrel/internal/tunnel"
	"github.com/egoist/mygo/ui"
)

func (a *App) phoneRelayOptions() tunnel.RelayOptions {
	return tunnel.RelayOptions{URL: a.state.Phone.RelayURL}
}

func (a *App) applyRelaySettings() {
	f := &a.settings
	a.stopPhoneTunnel()
	a.state.Phone.RelayURL = strings.TrimSpace(f.relayURL)
	a.save()
}

func (a *App) relaySettings(c *ui.Context) {
	f := &a.settings
	a.settingRow(c, T("Relay URL"), func() {
		ui.TextInput(c.Key("relay-url"), &f.relayURL).Label(T("Relay URL")).Placeholder("https://relay.example.com").Grow(1).MinWidth(0).OnChange(a.applyRelaySettings)
	})
	a.settingRow(c, T("Relay token"), func() {
		ui.TextInput(c.Key("relay-token"), &f.relayToken).Label(T("Relay token")).Password().Placeholder(T("Paste a new token, or use the saved one")).Grow(1).MinWidth(0).OnChange(a.stopPhoneTunnel)
	})
}
