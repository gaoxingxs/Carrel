package desktop

import (
	"strings"

	"carrel/internal/tunnel"
	s "github.com/egoist/mygo/style"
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

func (a *App) relaySettings() {
	f := &a.settings
	a.settingRow(T("Relay URL"), func() {
		ui.TextInput(bindField(&f.relayURL)).Placeholder("https://relay.example.com").Key("relay-url").Label(T("Relay URL")).Style(s.Grow(1), s.MinWidth(0)).OnChange(modelAction(a.applyRelaySettings))
	})
	a.settingRow(T("Relay token"), func() {
		ui.TextInput(bindField(&f.relayToken)).Password(true).Placeholder(T("Paste a new token, or use the saved one")).Key("relay-token").Label(T("Relay token")).Style(s.Grow(1), s.MinWidth(0)).OnChange(modelAction(a.stopPhoneTunnel))
	})
}
