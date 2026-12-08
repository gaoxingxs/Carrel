package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"carrel/internal/tunnel"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

func (a *App) cloudflareSettings() {
	c := ui.Current()
	f, p := &a.settings, &a.phone
	a.settingRow(T("Cloudflare mode"), func() {
		segmented(&f.cloudflareMode, T("Temporary URL"), T("Account tunnel"), "Token").Label(T("Cloudflare mode")).OnChange(modelAction(func() {
			a.applyCloudflareSettings()
			if f.cloudflareMode == 0 {
				a.startPhoneTunnel(false, false)
			}
		}))
	})
	modelDynamic(func() int { return f.cloudflareMode }, func(int) {
		if f.cloudflareMode == 0 {
			return
		}
		busy := modelValue(func() bool { return p.cloudflareBusy || p.tunnelLogin || p.tunnelStarting })
		if f.cloudflareMode == 1 {
			a.settingBlock(T("Cloudflare account"), heightControl, func() {
				ui.Column().Style(s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						button("cloudflare-login", T("Sign in to Cloudflare")).Disabled(busy).OnClick(modelAction(func() { a.startPhoneTunnel(true, false) }))
						button("cloudflare-dashboard", T("Dashboard")).OnClick(modelAction(openCloudflareDashboard))
					})
				})
			})
			a.settingRow(T("Tunnel name or ID"), func() {
				ui.TextInput(bindField(&f.cloudflareTunnel)).Placeholder("carrel").Key("cloudflare-name").Label(T("Tunnel name or ID")).Style(s.Grow(1), s.MinWidth(0)).OnChange(modelAction(a.applyCloudflareSettings))
			})
		} else {
			a.settingRow("Tunnel Token", func() {
				ui.TextInput(bindField(&f.cloudflareToken)).Password(true).Placeholder(T("Paste a new token, or use the saved one")).Key("cloudflare-token").Label("Tunnel Token").Style(s.Grow(1), s.MinWidth(0)).OnChange(modelAction(a.stopPhoneTunnel))
			})
		}
		a.settingRow(T("Public URL"), func() {
			ui.TextInput(bindField(&f.cloudflareURL)).Placeholder("https://carrel.example.com").Key("cloudflare-url").Label(T("Public URL")).Style(s.Grow(1), s.MinWidth(0)).OnChange(modelAction(a.applyCloudflareSettings))
		})
		if f.cloudflareMode == 1 {
			a.settingRow(T("Hostname routing"), func() {
				button("cloudflare-create", T("Create and bind")).Disabled(busy).OnClick(modelAction(func() { a.configurePhoneCloudflare(true) }))
				button("cloudflare-bind", T("Bind hostname")).Disabled(busy).OnClick(modelAction(func() { a.configurePhoneCloudflare(false) }))
			})
		} else {
			a.settingBlock(T("Origin service"), heightControl, func() {
				ui.Column().Style(s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
					origin := fmt.Sprintf("http://127.0.0.1:%d", a.phonePort())
					ui.Text(Tf("In Cloudflare, route this hostname to %s", origin)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}), s.Width(s.Fill))
					ui.Row().Style(s.Gap(8)).Children(func() {
						button("cloudflare-copy-origin", T("Copy service URL")).OnClick(modelAction(func() { c.WriteClipboard(origin) }))
						button("cloudflare-dashboard", T("Dashboard")).OnClick(modelAction(openCloudflareDashboard))
					})
				})
			})
		}
	})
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
