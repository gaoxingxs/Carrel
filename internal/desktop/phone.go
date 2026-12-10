package desktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentregistry"
	"carrel/internal/remote"
	"carrel/internal/tunnel"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// Phone access: phones on this network, or reaching it through the
// person's own tunnel, pair by a QR code and follow the agents. The server
// and its connections run off the main thread; what they need of the app,
// the board, is handed over as it changes.
type phoneState struct {
	terminalColors [4]style.Color
	terminalDark   bool
	terminalTheme  remote.TerminalTheme
	srv            *remote.Server
	err            string   // why it could not start
	addrs          []string // this computer's addresses phones may reach, as base URLs
	// pairing shows the QR code; qrFor is the link it holds.
	pairing bool
	qrFor   string
	qr      ui.ImageSource
	// refreshFor is the code a refresh is set for, as it runs out.
	refreshFor string
	// listen replaces every address on the port, for tests.
	listen                      string
	tunnelCancel                context.CancelFunc
	tunnelDone                  <-chan struct{}
	tunnelGeneration            uint64
	tunnelURL                   string
	tunnelErr                   error
	tunnelStarting, tunnelLogin bool
	tunnelMessage               string
	// Tests replace the external client, keeping the actual UI lifecycle.
	tunnelRun           func(context.Context, tunnel.Provider, int, func(string)) error
	cloudflareRun       func(context.Context, int, tunnel.CloudflareOptions, string, func(string)) error
	relayRun            func(context.Context, int, tunnel.RelayOptions, string, func(string)) error
	cloudflareLogin     func(context.Context, func(string)) error
	cloudflareConfigure func(context.Context, tunnel.CloudflareOptions, bool) error
	cloudflareBusy      bool
	cloudflareStatus    string
	boardSig            uint64
	boardSynced         bool
}

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

func (a *App) phonePort() int { return cmp.Or(a.state.Phone.Port, remote.DefaultPort) }

// startPhone opens the server, made the first time, and listens.
func (a *App) startPhone() {
	p := &a.phone
	if p.srv == nil {
		srv, err := remote.Open(filepath.Join(a.store.Dir, "phone"), func() { a.post(func() {}) })
		if err != nil {
			p.err = err.Error()
			return
		}
		srv.SetHost(phoneHost{a})
		p.srv = srv
	}
	p.srv.SetInfo(remote.Info{Name: hostName(), Lang: a.state.Language})
	p.srv.SetAllowedOrigins(a.phoneAllowedOrigins())
	if err := p.srv.Start(cmp.Or(p.listen, fmt.Sprintf(":%d", a.phonePort())), a.phoneHosts()); err != nil {
		p.err = Tf("Couldn't listen on port %d: %v", a.phonePort(), err)
		return
	}
	p.err = ""
	if a.agentsFound == nil {
		a.findAgents()
	}
	a.syncPhone()
	a.findPhoneAddresses()
	if a.state.Phone.Provider != "" && p.tunnelCancel == nil {
		a.startPhoneTunnel(false, false)
	}
}

func (a *App) stopPhone() {
	p := &a.phone
	p.pairing = false
	p.err = ""
	p.boardSynced = false
	a.stopPhoneTunnel()
	if p.srv != nil {
		p.srv.Stop()
	}
}

func (a *App) phoneRunning() bool { return a.phone.srv != nil && a.phone.srv.Running() }

// phoneBoardSignature hashes the state that feeds remote.Board without
// allocating so view frames with unchanged board state skip SetBoard.
func (a *App) phoneBoardSignature() uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	mixU64 := func(h, v uint64) uint64 {
		h ^= v
		return h * prime64
	}
	mixStr := func(h uint64, s string) uint64 {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime64
		}
		return mixU64(h, 0xff)
	}
	mixBool := func(h uint64, b bool) uint64 {
		if b {
			return mixU64(h, 1)
		}
		return mixU64(h, 0)
	}
	mixColor := func(h uint64, c style.Color) uint64 {
		return mixU64(h, uint64(c.R)<<24|uint64(c.G)<<16|uint64(c.B)<<8|uint64(c.A))
	}

	var h uint64 = offset64
	h = mixBool(h, dark)
	h = mixStr(h, paletteID)
	h = mixColor(h, bgCenter)
	h = mixColor(h, fg)
	h = mixColor(h, accent)
	h = mixColor(h, fillSelected)
	h = mixBool(h, a.agentsFound == nil)
	h = mixU64(h, a.boardActivity.revision)
	for _, name := range defaultAgents {
		found, known := a.agentsFound[name]
		h = mixBool(h, found)
		h = mixBool(h, known)
	}
	h = mixU64(h, uint64(len(a.state.Projects)))
	for _, p := range a.state.Projects {
		h = mixStr(h, p.ID)
		h = mixStr(h, p.Name)
		h = mixStr(h, p.Root)
		h = mixStr(h, a.mainBranches[p.ID])
	}
	h = mixU64(h, uint64(len(a.terminals)))
	for _, t := range a.terminals {
		h = mixStr(h, t.ID)
		h = mixStr(h, t.ProjectID)
		h = mixStr(h, t.Name)
		h = mixStr(h, t.Agent)
		h = mixStr(h, t.Cwd)
	}
	// Combine map entries commutatively so hash is independent of iteration order.
	var liveSum, liveXor uint64
	for id, l := range a.live {
		var eh uint64 = offset64
		eh = mixStr(eh, id)
		if l != nil {
			eh = mixBool(eh, l.Running)
			eh = mixBool(eh, l.History)
			eh = mixStr(eh, l.SessionID)
			eh = mixStr(eh, l.title)
			eh = mixStr(eh, l.ShellCwd)
			eh = mixStr(eh, l.Detected.Name)
			eh = mixStr(eh, l.Detected.Cwd)
			eh = mixU64(eh, uint64(l.Created.UnixMilli()))
			eh = mixStr(eh, l.Status.State)
			eh = mixStr(eh, l.Status.Kind)
			eh = mixStr(eh, l.Status.Msg)
			eh = mixBool(eh, l.Status.Seen)
			eh = mixU64(eh, uint64(l.Status.Since.UnixNano()))
		}
		liveSum += eh
		liveXor ^= eh
	}
	h = mixU64(h, uint64(len(a.live)))
	h = mixU64(h, liveSum)
	h = mixU64(h, liveXor)
	return h
}

// syncPhone hands the board to the phones, which get it when it changed.
// It runs after main-thread update batches, and as the window's view builds.
func (a *App) syncPhone() {
	if !a.phoneRunning() {
		return
	}
	sig := a.phoneBoardSignature()
	if a.phone.boardSynced && a.phone.boardSig == sig {
		return
	}
	a.phone.boardSig = sig
	a.phone.boardSynced = true
	cards := a.agentCards()
	b := remote.Board{Agents: make([]remote.Agent, len(cards)), Launch: a.phoneLaunchable(), TerminalTheme: a.phoneTerminalTheme()}
	for i, card := range cards {
		b.Agents[i] = remote.Agent{Capabilities: agentregistry.Get(card.Agent).Capabilities(), ID: card.ID, Name: card.Name, Agent: card.Agent, Project: card.Project, ProjectID: a.terminalProject(card.ID), Group: card.group,
			State: card.Status.State, Kind: card.Status.Kind, Status: card.Status.describe(), Seen: card.Status.Seen, StatusID: card.Status.phoneID(), Title: card.Title, Since: card.Since.UnixMilli()}
	}
	// Terminals with no agent in them, which the board of agents leaves
	// out, a phone opens from their project.
	for _, t := range a.terminals {
		l := a.live[t.ID]
		if l == nil || !l.Running || l.History || l.Detected.Name != "" || t.Agent != "Shell" {
			continue
		}
		s := remote.Agent{ID: t.ID, Name: a.terminalTitle(t.ID, t.Name), ProjectID: t.ProjectID, Shell: true, Group: 2, Since: l.Created.UnixMilli()}
		if s.Name == "" {
			s.Name = T("Terminal")
		}
		if p := a.state.Project(t.ProjectID); p != nil {
			s.Project = p.Name
		}
		b.Agents = append(b.Agents, s)
	}
	for _, p := range a.state.Projects {
		b.Projects = append(b.Projects, remote.Project{ID: p.ID, Name: p.Name, Path: p.Root, Branch: a.mainBranches[p.ID]})
	}
	a.phone.srv.SetBoard(b)
}

// terminalProject is the project terminal id works in.
func (a *App) terminalProject(id string) string {
	if t := a.terminalInfo(id); t != nil {
		return t.ProjectID
	}
	return ""
}

// phoneLaunchable are the agents a phone may start: those found
// installed, all of them before the search ends.
func (a *App) phoneLaunchable() []string {
	var names []string
	for _, name := range defaultAgents {
		if found, known := a.agentsFound[name]; found || !known && a.agentsFound == nil {
			names = append(names, name)
		}
	}
	return names
}

func hostName() string {
	name, err := os.Hostname()
	if err != nil {
		return "Carrel"
	}
	return name
}

// findPhoneAddresses lists this computer's addresses, off the main thread.
func (a *App) findPhoneAddresses() {
	port := a.phonePort()
	go func() {
		addrs := phoneAddresses(port)
		a.post(func() {
			a.phone.addrs = addrs
			if a.phone.srv != nil {
				a.phone.srv.SetHosts(a.phoneHosts())
			}
		})
	}()
}

// virtualAdapter: an adapter of a virtual machine, a container or a VPN,
// which a phone on the network does not reach.
func virtualAdapter(name string) bool {
	name = strings.ToLower(name)
	for _, s := range []string{"vethernet", "vmware", "virtualbox", "hyper-v", "wsl", "docker", "bluetooth", "loopback", "vpn", "utun", "zerotier", "npcap", "vmnet", "vboxnet", "br-", "veth"} {
		if strings.Contains(name, s) {
			return true
		}
	}
	return false
}

// phoneAddresses are the addresses phones may open, best first: the private
// network's, then a tailnet's, then those of virtual adapters.
func phoneAddresses(port int) []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	type found struct {
		url  string
		rank int
	}
	var list []found
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			if !ip.Is4() {
				continue
			}
			rank := -1
			switch {
			case tailnet.Contains(ip):
				rank = 1
			case ip.IsPrivate():
				rank = 0
				if virtualAdapter(ifc.Name) {
					rank = 2
				}
			}
			if rank >= 0 {
				list = append(list, found{fmt.Sprintf("http://%s:%d", ip, port), rank})
			}
		}
	}
	slices.SortStableFunc(list, func(x, y found) int { return x.rank - y.rank })
	urls := make([]string, len(list))
	for i, f := range list {
		urls[i] = f.url
	}
	return slices.Compact(urls)
}

// phoneBase is the page's address the pairing link names.
func (a *App) phoneBase() string {
	if a.state.Phone.Provider != "" {
		return a.phone.tunnelURL
	}
	if addr := strings.TrimSpace(a.state.Phone.Address); addr != "" {
		if !strings.Contains(addr, "://") {
			addr = "http://" + addr
		}
		return strings.TrimRight(addr, "/")
	}
	if len(a.phone.addrs) > 0 {
		return a.phone.addrs[0]
	}
	return fmt.Sprintf("http://localhost:%d", a.phonePort())
}

// phoneHosts are the names besides addresses the page answers under: the
// one typed, a tunnel's.
func (a *App) phoneHosts() []string {
	host := remote.HostOf(a.phoneBase())
	if host == "" {
		return nil
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	return []string{host}
}

func normalizeWebShellOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	norm, err := remote.NormalizeEndpoint(raw)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(norm, "http://") {
		host := remote.HostOf(norm)
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", errors.New(T("Hosted web shell URL must use https://"))
		}
	}
	return norm, nil
}

func (a *App) phoneWebShellOrigin() string {
	norm, err := normalizeWebShellOrigin(a.state.Phone.WebShellURL)
	if err != nil {
		return ""
	}
	return norm
}

func (a *App) phoneAllowedOrigins() []string {
	origin := a.phoneWebShellOrigin()
	if origin == "" {
		return nil
	}
	return []string{origin}
}

func (a *App) phonePairingLink() string {
	return a.phone.srv.HostedLink(a.phoneWebShellOrigin(), a.phoneBase())
}

// qrImage draws text as a QR code, black on white with a quiet zone.
func qrImage(text string) (ui.ImageSource, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	const quiet = 3
	n := code.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="`, n*4, n*4, n, n, n, n)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return ui.ParseSVG([]byte(b.String()))
}

func (a *App) setPhone(on bool) {
	a.state.Phone.On = on
	a.save()
	if on {
		a.startPhone()
	} else {
		a.stopPhone()
	}
}

// phoneSettings is the Settings section: the switch, the address, pairing
// and the devices paired.
func (a *App) phoneSettings() {
	c := ui.Current()
	a.savedDeviceSettings()
	f := &a.settings
	p := &a.phone
	a.settingRow(T("Allow device access"), func() {
		ui.Switch(bindField(&f.phone), "").Key("phone").Label(T("Allow device access")).OnChange(modelAction(func() { a.setPhone(f.phone) }))
		modelShow(
			func() bool {
				return p.err != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return p.err
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(modelValue(func() string {
					return p.err
				}))
			})
	})
	modelShow(func() bool { return f.phone && a.phoneRunning() }, func() {
		// The address is one of this computer's, or a tunnel's typed in.
		tunnel := T("Tunnel")
		setAddress := func(addr string) {
			a.state.Phone.Address = strings.TrimSpace(addr)
			if len(p.addrs) > 0 && a.state.Phone.Address == p.addrs[0] {
				a.state.Phone.Address = ""
			}
			a.save()
			p.srv.SetHosts(a.phoneHosts())
		}
		modelSection(func() []string { return slices.Clone(p.addrs) }, func() {
			a.settingRow(T("Address"), func() {
				choices := append(slices.Clone(p.addrs), tunnel)
				choices = append(choices, phoneTunnelProviders()...)
				if a.state.Phone.Provider != "" {
					f.phoneAddress = phoneTunnelName(a.state.Phone.Provider)
				}
				// Once the addresses are found, or one was set before.
				if f.phoneAddress == "" && (len(p.addrs) > 0 || a.state.Phone.Address != "") {
					f.phoneAddress = a.phoneBase()
					if !slices.Contains(p.addrs, f.phoneAddress) {
						f.phoneTunnel, f.phoneAddress = f.phoneAddress, tunnel
					}
				}
				dropdown("phone-address", &f.phoneAddress, choices).Label(T("Address")).Style(style.Width(240)).OnChange(modelAction(func() {
					if provider := phoneTunnelProvider(f.phoneAddress); provider != "" {
						a.state.Phone.Provider = provider
						a.save()
						a.startPhoneTunnel(false, false)
						return
					}
					a.state.Phone.Provider = ""
					a.stopPhoneTunnel()
					if f.phoneAddress == tunnel {
						setAddress(f.phoneTunnel)
						return
					}
					setAddress(f.phoneAddress)
				}))
				modelShow(func() bool { return f.phoneAddress == tunnel }, func() {
					ui.TextInput(bindField(&f.phoneTunnel)).Placeholder("https://…").Key("phone-tunnel").Label(tunnel).Style(style.Grow(1), style.MinWidth(0)).OnChange(modelAction(func() { setAddress(f.phoneTunnel) }))
				})
			})
		})
		modelDynamic(func() string { return a.state.Phone.Provider }, func(string) { a.phoneTunnelSettings() })
		modelShow(func() bool { return a.phoneBase() != "" }, func() {
			a.settingBlock(T("Pair"), heightControl, func() {
				modelDynamic(func() string {
					if !p.pairing {
						return ""
					}
					return a.phonePairingLink()
				}, func(link string) {
					if !p.pairing {
						button("phone-show-qr", T("Pair a phone")).OnClick(modelAction(func() { p.pairing = true }))
						return
					}
					if link != p.qrFor {
						p.qrFor = link
						p.qr, _ = qrImage(link)
					}
					code, until := p.srv.Code()
					if p.refreshFor != code {
						// A new code, and with it a new QR code, as this one runs out.
						p.refreshFor = code
						time.AfterFunc(time.Until(until)+time.Second, func() { a.post(func() {}) })
					}
					ui.Box().Key("qr").Style(style.Width(176), style.Height(176), style.Padding(6), style.Radius(radiusSurface), style.Background(style.Hex("#ffffff")), style.NoShrink(true)).Children(func() {
						if p.qr != nil {
							ui.Image(func() ui.ImageSource {
								return p.qr
							}).Style(style.Width(164), style.Height(164))
						}
					})
					ui.Column().Style(style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
						// The role the phone pairs in; another spends the code.
						roles := []string{T("Can answer"), T("Watch only")}
						segmented(&f.pairRole, roles...).Label(T("Pair as")).OnChange(modelAction(func() {
							p.srv.SetPairRole(roleOf(f.pairRole))
						}))
						ui.Text(code[:3]+" "+code[3:]).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
							return style.FontSize(textDisplay)
						}), style.FontWeight(600)).Selectable()
						ui.Text(Tf("Expires in %s", humanDuration(max(time.Minute, time.Until(until))))).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
						ui.Row().Style(style.Gap(8)).Children(func() {
							button("phone-copy", T("Copy link")).OnClick(modelAction(func() { c.WriteClipboard(link) }))
							button("phone-hide-qr", T("Hide")).OnClick(modelAction(func() { p.pairing = false }))
						})
					})
				})
			})
		})
		a.settingRow(T("Web shell URL"), func() {
			ui.TextInput(bindField(&f.phoneWebShell)).Placeholder("https://carrel-web.pages.dev").Key("phone-web-shell").Label(T("Web shell URL")).Style(style.Grow(1), style.MinWidth(0)).OnChange(modelAction(func() {
				raw := strings.TrimSpace(f.phoneWebShell)
				if raw == "" {
					a.state.Phone.WebShellURL = ""
					p.err = ""
					a.save()
					if p.srv != nil {
						p.srv.SetAllowedOrigins(nil)
					}
					return
				}
				norm, err := normalizeWebShellOrigin(raw)
				if err != nil {
					p.err = err.Error()
					return
				}
				p.err = ""
				a.state.Phone.WebShellURL = norm
				f.phoneWebShell = norm
				a.save()
				if p.srv != nil {
					p.srv.SetAllowedOrigins(a.phoneAllowedOrigins())
				}
			}))
		})
		modelSection(func() any {
			return struct {
				Devices   []remote.Device
				Connected map[string]int
			}{p.srv.Devices(), p.srv.Connected()}
		}, func() {
			devices := p.srv.Devices()
			if len(devices) == 0 {
				return
			}
			on := p.srv.Connected()
			a.settingBlock(T("Devices"), 30, func() {
				ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
					for _, d := range devices {
						ui.Row().Key("device-"+d.ID).Style(style.Height(30), style.Gap(8)).Children(func() {
							dot := faint
							if on[d.ID] > 0 {
								dot = green
							}
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
							ui.Text(modelValue(func() string {
								return cmp.Or(d.Label, d.ID)
							})).Style(themeStyle(func() style.Attr {
								return style.FontSize(textBody)
							}), style.SingleLine(true), style.MinWidth(0))
							seen := T("Connected")
							if on[d.ID] == 0 {
								seen = Tf("%s ago", humanDuration(max(time.Minute, time.Since(d.Seen))))
							}
							if d.Push != nil {
								seen += " · " + T("Alerts")
							}
							status := ui.Text(seen).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
							if e := p.srv.PushError(d.ID); e != "" {
								status.Style(themeStyle(func() style.Attr {
									return style.TextColor(red)
								})).Tooltip(e)
							}
							id := d.ID
							// The role shown is the device's, each frame.
							role := new(int)
							*role = roleIndex(d.Role)
							segmented(role, T("Can answer"), T("Watch only")).Label(modelValue(func() string {
								return Tf("Role of %s", cmp.Or(d.Label, d.ID))
							})).OnChange(modelAction(func() {
								if err := p.srv.SetRole(id, roleOf(*role)); err != nil {
									a.notify(err.Error())
								}
							}))
							button("remove-"+id, T("Remove")).OnClick(modelAction(func() {
								if err := p.srv.Remove(id); err != nil {
									a.notify(err.Error())
								}
							}))
						})
					}
				})
			})
		})
	})
}

// roleOf is the role at index i of the choice: answer, or watch only.
func roleOf(i int) string {
	if i == 1 {
		return remote.RoleWatch
	}
	return ""
}

func roleIndex(role string) int {
	if !remote.CanOperate(role) {
		return 1
	}
	return 0
}
