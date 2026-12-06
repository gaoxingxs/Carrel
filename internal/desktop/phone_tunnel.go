package desktop

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"carrel/internal/relay"
	"carrel/internal/tunnel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func phoneTunnelProviders() []string {
	return []string{tunnel.Cloudflare.Name(), tunnel.DevTunnel.Name(), phoneTunnelName(string(tunnel.Relay))}
}

func phoneTunnelName(provider string) string {
	if tunnel.Provider(provider) == tunnel.Relay {
		return T(tunnel.Relay.Name())
	}
	return tunnel.Provider(provider).Name()
}

func phoneTunnelProvider(name string) string {
	for _, p := range []tunnel.Provider{tunnel.Cloudflare, tunnel.DevTunnel, tunnel.Relay} {
		if p.Name() == name || phoneTunnelName(string(p)) == name {
			return string(p)
		}
	}
	return ""
}

// stopPhoneTunnel invalidates queued callbacks immediately. The worker owns
// process cleanup; replacing it waits off the UI thread for that cleanup.
func (a *App) stopPhoneTunnel() {
	p := &a.phone
	p.tunnelGeneration++
	if p.tunnelCancel != nil {
		p.tunnelCancel()
	}
	p.tunnelCancel = nil
	p.tunnelURL, p.tunnelMessage = "", ""
	p.tunnelErr = nil
	p.tunnelStarting, p.tunnelLogin = false, false
	p.cloudflareBusy = false
	p.cloudflareStatus = ""
	p.qrFor, p.qr = "", nil
	if p.srv != nil {
		p.srv.SetHosts(a.phoneHosts())
	}
}

func (a *App) startPhoneTunnel(login, github bool) {
	p := &a.phone
	a.stopPhoneTunnel()
	if !a.phoneRunning() || a.state.Phone.Provider == "" {
		return
	}
	provider := tunnel.Provider(a.state.Phone.Provider)
	ctx, cancel := context.WithCancel(a.ctx)
	p.tunnelCancel = cancel
	previous := p.tunnelDone
	done := make(chan struct{})
	p.tunnelDone = done
	generation := p.tunnelGeneration
	p.tunnelStarting, p.tunnelLogin = !login, login
	port := a.phonePort()
	if _, actual, err := net.SplitHostPort(p.srv.Addr()); err == nil {
		if n, err := strconv.Atoi(actual); err == nil {
			port = n
		}
	}
	run := p.tunnelRun
	if run == nil {
		run = tunnel.Run
	}
	cf := a.phoneCloudflareOptions()
	cfRun, cfLogin := p.cloudflareRun, p.cloudflareLogin
	if cfRun == nil {
		cfRun = tunnel.RunCloudflare
	}
	if cfLogin == nil {
		cfLogin = tunnel.LoginCloudflare
	}
	relayOpts := a.phoneRelayOptions()
	relayRun := p.relayRun
	if relayRun == nil {
		relayRun = tunnel.RunRelay
	}
	token, relayToken, tokenDir := a.settings.cloudflareToken, a.settings.relayToken, filepath.Join(a.store.Dir, "phone")
	go func() {
		defer close(done)
		defer cancel()
		if previous != nil {
			// Preserve the chain even if this request is cancelled while waiting,
			// so a rapid A/B/A switch never overlaps client processes.
			<-previous
		}
		if ctx.Err() != nil {
			return
		}
		var err error
		if login {
			progress := func(line string) {
				a.post(func() {
					if p.tunnelGeneration == generation {
						p.tunnelMessage += line + "\n"
						if len(p.tunnelMessage) > 4096 {
							p.tunnelMessage = p.tunnelMessage[len(p.tunnelMessage)-4096:]
						}
					}
				})
			}
			if provider == tunnel.Cloudflare {
				err = cfLogin(ctx, progress)
			} else {
				err = tunnel.Login(ctx, github, progress)
			}
			if err == nil {
				a.post(func() {
					if p.tunnelGeneration == generation {
						p.tunnelStarting, p.tunnelLogin = true, false
						p.tunnelMessage = ""
					}
				})
			}
		}
		// Cloudflare login is independent of choosing or creating a tunnel.
		if err == nil && login && provider == tunnel.Cloudflare {
			a.post(func() {
				if p.tunnelGeneration == generation {
					p.tunnelCancel = nil
					p.tunnelLogin, p.tunnelStarting = false, false
					p.cloudflareStatus = T("Signed in to Cloudflare")
				}
			})
			return
		}
		if err == nil {
			ready := func(base string) {
				a.post(func() {
					if p.tunnelGeneration != generation {
						return
					}
					p.tunnelURL = base
					p.tunnelStarting = false
					p.srv.SetHosts(a.phoneHosts())
				})
			}
			if provider == tunnel.Relay {
				_, err = tunnel.RelayURL(relayOpts.URL)
				if err == nil {
					if relayToken != "" {
						err = tunnel.SaveRelayToken(tokenDir, relayToken)
						if err == nil {
							a.post(func() {
								if p.tunnelGeneration == generation {
									a.settings.relayToken = ""
								}
							})
						}
					} else {
						relayToken, err = tunnel.LoadRelayToken(tokenDir)
						if errors.Is(err, os.ErrNotExist) {
							err = errors.New(T("Enter a relay token"))
						}
					}
				}
				if err == nil {
					err = relayRun(ctx, port, relayOpts, relayToken, ready)
				}
			} else if provider == tunnel.Cloudflare && cf.Mode != tunnel.CloudflareQuick {
				_, err = tunnel.CloudflareURL(cf.URL)
				if err == nil && cf.Mode == tunnel.CloudflareToken {
					if token != "" {
						err = tunnel.SaveToken(tokenDir, token)
						if err == nil {
							a.post(func() {
								if p.tunnelGeneration == generation {
									a.settings.cloudflareToken = ""
								}
							})
						}
					} else {
						token, err = tunnel.LoadToken(tokenDir)
						if errors.Is(err, os.ErrNotExist) {
							err = errors.New(T("Enter a Cloudflare tunnel token"))
						}
					}
				}
				if err == nil {
					err = cfRun(ctx, port, cf, token, ready)
				}
			} else {
				err = run(ctx, provider, port, ready)
			}
		}
		a.post(func() {
			if p.tunnelGeneration != generation {
				return
			}
			p.tunnelCancel = nil
			p.tunnelStarting, p.tunnelLogin = false, false
			p.tunnelURL, p.qrFor, p.qr = "", "", nil
			if err != nil && !errors.Is(err, context.Canceled) {
				p.tunnelErr = err
			}
			p.srv.SetHosts(a.phoneHosts())
		})
	}()
}

func (a *App) phoneTunnelSettings(c *ui.Context) {
	provider := tunnel.Provider(a.state.Phone.Provider)
	if !provider.Valid() {
		return
	}
	p := &a.phone
	if provider == tunnel.Cloudflare {
		a.cloudflareSettings(c)
	} else if provider == tunnel.Relay {
		a.relaySettings(c)
	}
	a.settingBlock(c, T("Tunnel connection"), heightControl, func() {
		ui.Column(c).Gap(8).Grow(1).MinWidth(0).Children(func() {
			switch {
			case p.cloudflareBusy:
				ui.Text(c, T("Configuring Cloudflare…")).FontSize(textBody).TextColor(muted)
				ui.Row(c).Children(func() { button(c, "cloudflare-cancel", T("Cancel")).OnClick(a.stopPhoneTunnel) })
			case p.tunnelLogin:
				ui.Text(c, T("Complete sign-in in your browser")).FontSize(textBody)
				if p.tunnelMessage != "" {
					ui.Text(c, strings.TrimSpace(p.tunnelMessage)).FontSize(textSmall).Selectable().Wrap().FillWidth()
				}
				ui.Row(c).Gap(8).Children(func() {
					button(c, "tunnel-copy-login", T("Copy sign-in instructions")).OnClick(func() { c.WriteClipboard(p.tunnelMessage) })
					button(c, "tunnel-cancel-login", T("Cancel")).OnClick(a.stopPhoneTunnel)
				})
			case p.tunnelStarting:
				ui.Text(c, T("Starting tunnel…")).FontSize(textBody).TextColor(muted)
				ui.Row(c).Children(func() { button(c, "tunnel-cancel", T("Cancel")).OnClick(a.stopPhoneTunnel) })
			case p.tunnelURL != "":
				ui.Text(c, p.tunnelURL).FontSize(textSmall).Selectable().SingleLine().FillWidth().Tooltip(p.tunnelURL)
				ui.Row(c).Children(func() {
					button(c, "tunnel-reconnect", T("Reconnect")).OnClick(func() { a.startPhoneTunnel(false, false) })
				})
			default:
				if p.cloudflareStatus != "" {
					ui.Text(c, p.cloudflareStatus).FontSize(textSmall).TextColor(muted).Wrap().FillWidth()
				}
				if p.tunnelErr != nil {
					message := T("Couldn't start the tunnel")
					if errors.Is(p.tunnelErr, tunnel.ErrMissingCLI) {
						message = Tf("Install %s to continue", provider.Command())
					}
					if errors.Is(p.tunnelErr, tunnel.ErrLoginRequired) {
						message = T("Sign in to Dev Tunnels first")
					}
					if errors.Is(p.tunnelErr, tunnel.ErrCloudflareLogin) {
						message = T("Sign in to Cloudflare first")
					}
					if errors.Is(p.tunnelErr, tunnel.ErrStartupTimeout) {
						message = T("Tunnel connection timed out")
					}
					if errors.Is(p.tunnelErr, relay.ErrUnauthorized) {
						message = T("Relay rejected the token")
					}
					if errors.Is(p.tunnelErr, relay.ErrInvalidRelay) {
						message = T("Enter a valid relay URL")
					}
					ui.Text(c, message).FontSize(textBody).TextColor(red).Wrap().FillWidth().Tooltip(p.tunnelErr.Error())
				}
				ui.Row(c).Gap(8).Children(func() {
					button(c, "tunnel-start", T("Connect")).OnClick(func() { a.startPhoneTunnel(false, false) })
					if errors.Is(p.tunnelErr, tunnel.ErrMissingCLI) {
						if command := provider.InstallCommand(); command != "" {
							button(c, "tunnel-install", T("Copy install command")).OnClick(func() { c.WriteClipboard(command) })
						}
						button(c, "tunnel-docs", T("Installation guide")).OnClick(func() { go func() { _ = mygo.Shell.OpenExternal(provider.Docs()) }() })
					} else if p.tunnelErr != nil {
						button(c, "tunnel-error", T("Copy error")).OnClick(func() { c.WriteClipboard(p.tunnelErr.Error()) })
					}
				})
				if provider == tunnel.DevTunnel && !errors.Is(p.tunnelErr, tunnel.ErrMissingCLI) {
					ui.Row(c).Gap(8).Children(func() {
						button(c, "tunnel-login-ms", T("Sign in with Microsoft")).OnClick(func() { a.startPhoneTunnel(true, false) })
						button(c, "tunnel-login-gh", T("Sign in with GitHub")).OnClick(func() { a.startPhoneTunnel(true, true) })
					})
				}
			}
		})
	})
}
