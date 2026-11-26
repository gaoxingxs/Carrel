package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"carrel/internal/tunnel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var cloudflareModes = []string{tunnel.CloudflareQuick, tunnel.CloudflareAccount, tunnel.CloudflareToken}

func cloudflareModeIndex(mode string) int {
	for i, value := range cloudflareModes {
		if mode == value {
			return i
		}
	}
	return 0
}

func (a *App) phoneCloudflareOptions() tunnel.CloudflareOptions {
	p := a.state.Phone
	return tunnel.CloudflareOptions{Mode: p.CloudflareMode, Tunnel: p.CloudflareTunnel, URL: p.CloudflareURL}
}

func (a *App) applyCloudflareSettings() {
	f := &a.settings
	a.stopPhoneTunnel()
	a.state.Phone.CloudflareMode = cloudflareModes[f.cloudflareMode]
	a.state.Phone.CloudflareTunnel = strings.TrimSpace(f.cloudflareTunnel)
	a.state.Phone.CloudflareURL = strings.TrimSpace(f.cloudflareURL)
	a.save()
}

func (a *App) cloudflareSettings(c *ui.Context) {
	f, p := &a.settings, &a.phone
	a.settingRow(c, T("Cloudflare mode"), func() {
		segmented(c.Key("cloudflare-mode"), &f.cloudflareMode, T("Temporary URL"), T("Account tunnel"), "Token").Label(T("Cloudflare mode")).OnChange(func() {
			a.applyCloudflareSettings()
			if f.cloudflareMode == 0 {
				a.startPhoneTunnel(false, false)
			}
		})
	})
	if f.cloudflareMode == 0 {
		return
	}
	busy := p.cloudflareBusy || p.tunnelLogin || p.tunnelStarting
	if f.cloudflareMode == 1 {
		a.settingBlock(c, T("Cloudflare account"), heightControl, func() {
			ui.Column(c).Gap(8).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					button(c, "cloudflare-login", T("Sign in to Cloudflare")).Disabled(busy).OnClick(func() { a.startPhoneTunnel(true, false) })
					button(c, "cloudflare-dashboard", T("Dashboard")).OnClick(openCloudflareDashboard)
				})
			})
		})
		a.settingRow(c, T("Tunnel name or ID"), func() {
			ui.TextInput(c.Key("cloudflare-name"), &f.cloudflareTunnel).Label(T("Tunnel name or ID")).Placeholder("carrel").Grow(1).MinWidth(0).OnChange(a.applyCloudflareSettings)
		})
	} else {
		a.settingRow(c, "Tunnel Token", func() {
			ui.TextInput(c.Key("cloudflare-token"), &f.cloudflareToken).Label("Tunnel Token").Password().Placeholder(T("Paste a new token, or use the saved one")).Grow(1).MinWidth(0).OnChange(a.stopPhoneTunnel)
		})
	}
	a.settingRow(c, T("Public URL"), func() {
		ui.TextInput(c.Key("cloudflare-url"), &f.cloudflareURL).Label(T("Public URL")).Placeholder("https://carrel.example.com").Grow(1).MinWidth(0).OnChange(a.applyCloudflareSettings)
	})
	if f.cloudflareMode == 1 {
		a.settingRow(c, T("Hostname routing"), func() {
			button(c, "cloudflare-create", T("Create and bind")).Disabled(busy).OnClick(func() { a.configurePhoneCloudflare(true) })
			button(c, "cloudflare-bind", T("Bind hostname")).Disabled(busy).OnClick(func() { a.configurePhoneCloudflare(false) })
		})
	} else {
		a.settingBlock(c, T("Origin service"), heightControl, func() {
			ui.Column(c).Gap(8).Grow(1).MinWidth(0).Children(func() {
				origin := fmt.Sprintf("http://127.0.0.1:%d", a.phonePort())
				ui.Text(c, Tf("In Cloudflare, route this hostname to %s", origin)).FontSize(textSmall).TextColor(muted).Wrap().FillWidth()
				ui.Row(c).Gap(8).Children(func() {
					button(c, "cloudflare-copy-origin", T("Copy service URL")).OnClick(func() { c.WriteClipboard(origin) })
					button(c, "cloudflare-dashboard", T("Dashboard")).OnClick(openCloudflareDashboard)
				})
			})
		})
	}
}

func openCloudflareDashboard() {
	go func() { _ = mygo.Shell.OpenExternal("https://dash.cloudflare.com/?to=/:account/tunnels") }()
}

func (a *App) configurePhoneCloudflare(create bool) {
	if !a.phoneRunning() {
		return
	}
	a.applyCloudflareSettings()
	p := &a.phone
	ctx, cancel := context.WithCancel(a.ctx)
	p.tunnelCancel, p.cloudflareBusy = cancel, true
	previous, generation := p.tunnelDone, p.tunnelGeneration
	done := make(chan struct{})
	p.tunnelDone = done
	options := a.phoneCloudflareOptions()
	configure := p.cloudflareConfigure
	if configure == nil {
		configure = tunnel.ConfigureCloudflare
	}
	go func() {
		defer close(done)
		defer cancel()
		if previous != nil {
			<-previous
		}
		if ctx.Err() != nil {
			return
		}
		err := configure(ctx, options, create)
		a.post(func() {
			if p.tunnelGeneration != generation {
				return
			}
			p.tunnelCancel, p.cloudflareBusy = nil, false
			if err != nil && !errors.Is(err, context.Canceled) {
				p.tunnelErr = err
				return
			}
			p.cloudflareStatus = T("Hostname is bound. Connect when ready.")
		})
	}()
}
