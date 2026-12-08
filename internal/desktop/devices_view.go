package desktop

import (
	"cmp"
	"slices"

	"carrel/internal/remote"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (v *deviceView) rebuildRows() {
	key := func(e remote.DirectoryEntry) string { return e.Kind + ":" + e.ID }
	all := make(map[string]remote.DirectoryEntry, len(v.entries))
	for _, e := range v.entries {
		all[key(e)] = e
	}
	children := map[string][]remote.DirectoryEntry{}
	for _, e := range v.entries {
		parent := ""
		if e.Kind != "project" {
			if _, ok := all["project:"+e.Project]; ok {
				parent = "project:" + e.Project
			}
		}
		if e.Kind == "session" {
			if checkout, ok := all["checkout:"+e.Checkout]; ok && checkout.Project == e.Project {
				parent = "checkout:" + e.Checkout
			}
			if p, ok := all["session:"+e.Parent]; ok && p.Project == e.Project && p.Checkout == e.Checkout && p.ID != e.ID {
				parent = "session:" + e.Parent
			}
		}
		children[parent] = append(children[parent], e)
	}
	v.rows = nil
	seen := map[string]bool{}
	type pending struct {
		e      remote.DirectoryEntry
		depth  int
		hidden bool
	}
	visit := func(root remote.DirectoryEntry) {
		stack := []pending{{e: root}}
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			k := key(p.e)
			if seen[k] {
				continue
			}
			seen[k] = true
			if !p.hidden {
				v.rows = append(v.rows, deviceRow{p.e, p.depth})
			}
			for _, e := range slices.Backward(children[k]) {
				stack = append(stack, pending{e: e, depth: min(p.depth+1, 8), hidden: p.hidden || v.folded[k]})
			}
		}
	}
	for _, e := range children[""] {
		visit(e)
	}
	// A malformed/cyclic parent graph must not hang or hide otherwise
	// readable records. Navigation is metadata only, never local paths.
	for _, e := range v.entries {
		if !seen[key(e)] {
			visit(e)
		}
	}
}

func (a *App) devicePicker() {
	d := &a.devices
	modelSection(func() []remote.Target { return slices.Clone(d.targets) }, func() {
		values := []string{""}
		for _, t := range d.targets {
			values = append(values, t.ID)
		}
		name := func(id string) string {
			if id == "" {
				return T("This computer")
			}
			for _, t := range d.targets {
				if t.ID == id {
					return cmp.Or(t.Name, t.Endpoint)
				}
			}
			return id
		}
		ui.Row().Key("device-picker").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
			look := s.Of(s.Height(heightRow), s.Padding(0, 9), s.Gap(8), s.Align(s.Center),
				s.Radius(radiusControl), s.Grow(1), s.MinWidth(0), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
			content := func() {
				modelDynamic(func() bool { return d.selected == "" }, func(local bool) {
					glyph := "server"
					if local {
						glyph = "monitor"
					}
					icon(glyph).Style(s.Width(15), s.Height(15))
				})
				ui.Text(modelValue(func() string { return name(d.selected) })).Style(
					themeStyle(func() s.Attr { return s.FontSize(textLabel) }),
					s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if len(d.targets) > 0 {
					icon("down").Style(s.Width(12), s.Height(12))
				}
			}
			if len(d.targets) == 0 {
				// There is nothing to switch until the first target is saved.
				// Avoid building and painting a dropdown on every local frame.
				ui.Row().Style(look).Children(content)
			} else {
				sel := ui.SelectBase(bindField(&d.choice))
				sel.Trigger.Key("selected-device").Label(T("Devices")).Style(look,
					themeStyle(func() s.Attr {
						return s.Hover(s.Background(fillHover), s.TextColor(fg))
					}), themeStyle(func() s.Attr {
						return s.Focused(s.Background(fillHover), s.TextColor(fg))
					}), s.Dynamic(func() s.Attr {
						if sel.Open() {
							return s.Of(s.Background(fillHover), s.TextColor(fg))
						}
						return s.Attr{}
					}), fade).Children(content).
					Tooltip(modelValue(func() string { return name(d.selected) })).
					OnChange(modelAction(func() { a.selectDevice(d.choice) }))
				selectOptions(sel, d.choice, values, name)
			}
			iconButton("add-device", "plus", T("Add device")).Disabled(modelValue(func() bool {
				return !d.loaded || d.store == nil || d.busy
			})).OnClick(modelAction(func() { a.editDevice("") }))
		})
	})
	modelShow(
		func() bool {
			return d.err != ""
		}, func() {
			ui.Text(modelValue(func() string {
				return d.err
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(red)
			}), s.SingleLine(true)).Tooltip(modelValue(func() string {
				return d.err
			}))
		})
}

func (a *App) deviceSidebar(v *deviceView) {
	ui.Column().Key("device-status").Style(s.Padding(4, 12, 8, 12), s.Gap(4)).Children(func() {
		ui.Text(modelValue(func() string {
			return deviceStateLabel(v.state)
		})).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		})).Tooltip(modelValue(
			func() string {
				return v.err
			}))
		modelShow(func() bool {
			return v.state == remote.ConnectionOnline
		}, func() {
			ui.Text(modelValue(func() string {
				if remote.CanOperate(v.role) {
					return T("Can operate")
				}
				return T("Watch only")
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
		})
	})
	v.list.Item = func(i int) any {
		return struct {
			Row                        deviceRow
			Project, Checkout, Session string
			Folded                     bool
		}{v.rows[i], v.project, v.checkout, v.session, v.folded[v.rows[i].entry.Kind+":"+v.rows[i].entry.ID]}
	}
	v.list.Key = func(i int) any { e := v.rows[i].entry; return e.Kind + ":" + e.ID }
	indexedList(
		&v.list, func() int {
			return len(v.rows)
		}, func(i int) {
			r := v.rows[i]
			e := r.entry
			selected := e.Kind == "session" && v.session == e.ID || e.Kind == "checkout" && v.checkout == e.ID && v.session == "" || e.Kind == "project" && v.project == e.ID && v.checkout == "" && v.session == ""
			ui.Row().Key(e.Kind+":"+e.ID).Style(s.Height(heightRow), s.Padding(0, 4, 0, float32(4+r.depth*12)), s.Gap(2)).Children(func() {
				if e.Kind != "session" {
					glyph := "down"
					if v.folded[e.Kind+":"+e.ID] {
						glyph = "chevron"
					}
					iconButton("fold", glyph, Tf("Toggle %s", e.Name)).Style(s.Width(20), s.Height(20)).OnClick(modelAction(func() { k := e.Kind + ":" + e.ID; v.folded[k] = !v.folded[k]; v.rebuildRows() }))
				}
				navButton("entry", cmp.Or(e.Name, e.ID), selected).Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 6)).Tooltip(e.Path).Children(func() {
					ui.Text(cmp.Or(e.Name, e.ID)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					if e.Kind == "session" {
						color := faint
						if e.State == "running" {
							color = green
						}
						ui.Text("●").Style(themeStyle(func() s.Attr {
							return s.FontSize(textMicro)
						}), s.TextColor(color)).Tooltip(deviceSessionState(e.State))
					}
				}).OnClick(modelAction(func() {
					switch e.Kind {
					case "project":
						v.project, v.checkout, v.session = e.ID, "", ""
					case "checkout":
						v.project, v.checkout, v.session = e.Project, e.ID, ""
					case "session":
						v.project, v.checkout, v.session = e.Project, e.Checkout, e.ID
					}
				}))
			})
		}).Key("remote-directory:"+v.target.ID).
		Style(s.Grow(1), s.MinHeight(0))
	modelShow(
		func() bool {
			return len(v.entries) == 0 && v.state == remote.ConnectionOnline
		}, func() {
			ui.Text(T("No sessions")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.Padding(8))
		})
	paneBar("device-foot").Children(func() {
		iconButton("device-settings", "settings", T("Settings")).OnClick(modelAction(a.openSettings))
		button("edit-device", T("Edit device")).Disabled(modelValue(func() bool {
			return a.devices.busy
		})).OnClick(modelAction(func() { a.editDevice(v.target.ID) }))
	})
}

func (a *App) deviceTitle(v *deviceView) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().Key("device-titlebar").Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, titleBarHeight)), s.Padding(0, b.Right+8, 0, b.Left+14))
	}), s.Gap(10), s.Align(s.Center)).DragWindow().Children(func() {
		ui.Image(func() ui.ImageSource {
			currentModel().appearance.Get()
			return carrelMarkImage()
		}).Style(s.Width(18), s.Height(18), s.NoShrink(true))
		ui.Text(modelValue(func() string {
			return cmp.Or(v.target.Name, v.target.Endpoint)
		})).Style(themeStyle(func() s.Attr {
			return s.FontSize(textLabel)
		}), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		button("local-device", T("This computer")).OnClick(modelAction(func() { a.selectDevice("") }))
	})
}

func (a *App) deviceCenter(v *deviceView) {
	card(ui.Column().Key("device-center:"+v.target.ID).Style(s.Width(s.Fill), s.Height(s.Fill)), &bgCenter).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(12)).Children(func() {
			a.deviceOperationStatus(v)
			modelShow(
				func() bool {
					return v.err != "" && v.state == remote.ConnectionOnline
				}, func() {
					ui.Text(modelValue(func() string {
						return v.err
					})).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), themeStyle(func() s.Attr {
						return s.TextColor(red)
					}))
				})
			modelShow(
				func() bool {
					return v.state != remote.ConnectionOnline
				}, func() {
					ui.Row().Key("device-connection").Style(s.Gap(12), s.Align(s.Center)).Children(func() {
						label := modelValue(func() string {
							if len(v.entries) > 0 {
								return T("Last known state")
							}
							return deviceStateLabel(v.state)
						})
						ui.Text(label).Style(themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						}), themeStyle(func() s.Attr {
							return s.TextColor(muted)
						}), s.Grow(1)).Tooltip(modelValue(func() string {
							return v.err
						}))
						modelShow(func() bool {
							return v.state != remote.ConnectionConnecting
						}, func() {
							button("retry-device", T("Reconnect")).OnClick(modelAction(func() { a.selectDevice(v.target.ID) }))
						})
					})
				})
			modelDynamic(func() string { return v.project + ":" + v.checkout + ":" + v.session }, func(string) {
				entry := func() remote.DirectoryEntry { return v.selectedEntry() }
				modelShow(func() bool { return entry().ID == "" }, func() {
					ui.Text(T("Select a remote session")).Style(themeStyle(func() s.Attr { return s.FontSize(textHeading) }), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				})
				modelSection(func() any {
					e := entry()
					e.Launch = slices.Clone(e.Launch)
					return []any{e, slices.Clone(v.capabilities)}
				}, func() {
					e := entry()

					a.deviceOperationControls(v, e)
					modelShow(
						func() bool {
							return v.state == remote.ConnectionOnline && !slices.Contains(v.capabilities, remote.CapabilityDirectory)
						}, func() {
							ui.Text(T("This device only provides running sessions")).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
						})
				})
				modelDynamic(func() *deviceConversation { return v.conversation() }, func(chat *deviceConversation) {
					if chat == nil {
						return
					}
					modelShow(func() bool { e := entry(); return e.Kind == "session" && e.Chat }, func() {
						ui.Row().Key("remote-view-mode").Style(s.Gap(8)).Children(func() {
							navButton("remote-chat-mode", T("Chat"), false).Style(styleWhen(func() bool { return !chat.terminal }, func() s.Attr { return s.Of(s.Background(fillActive), s.TextColor(accentInk)) })).OnClick(modelAction(func() { chat.terminal = false }))
							navButton("remote-terminal-mode", T("Terminal"), false).Style(styleWhen(func() bool { return chat.terminal }, func() s.Attr { return s.Of(s.Background(fillActive), s.TextColor(accentInk)) })).OnClick(modelAction(func() { chat.terminal = true }))
						})
					})
				})
				type contentKey struct {
					terminal            *deviceTerminal
					chat                *deviceConversation
					chatMode, isSession bool
				}

				modelDynamic(func() contentKey {
					e := entry()
					return contentKey{v.terminal, v.conversation(), e.Chat, e.Kind == "session"}
				}, func(contentKey) {
					e := entry()
					if e.Kind == "session" && v.terminal != nil {
						a.deviceTerminalView(v, e)
						return
					}
					if e.Kind == "session" && e.Chat {
						a.deviceConversationView(v, e)
						return
					}
					modelSection(entry, func() {
						e := entry()
						ui.Text(cmp.Or(e.Name, e.ID)).Style(themeStyle(func() s.Attr {
							return s.FontSize(textHeading)
						}), s.FontWeight(600))
						if e.Kind == "session" {
							ui.Text(deviceSessionState(e.State)).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
						}
						if e.Agent != "" {
							ui.Text(e.Agent).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
						}
						if e.Path != "" {
							ui.Text(e.Path).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
						}
						if e.Missing {
							ui.Text(T("Remote folder is unavailable")).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(red)
							}))
						}
					})
				})
			})
		})
	})
}

func deviceSessionState(state string) string {
	switch state {
	case "running":
		return T("Running")
	case "starting":
		return T("Starting…")
	case "stopped":
		return T("Stopped")
	default:
		return T("Unknown")
	}
}

func (a *App) deviceDialog() {
	modelDynamic(func() *deviceForm { return a.devices.form }, func(f *deviceForm) {
		if f == nil {
			return
		}
		ui.Watch(modelValue(func() bool { return f.Open }).Get, func(open, _ bool) {
			if !open && f.cancel != nil {
				f.cancel()
			}
		})
		modal("device-dialog", &f.Open, 500, func() {
			title := T("Add device")
			if f.id != "" {
				title = T("Edit device")
			}
			dialogTitle(title)
			field(T("Device name"), func() {
				ui.TextInput(bindField(&f.name)).Key("device-name").Label(T("Device name")).Style(s.Height(heightControl)).Disabled(modelValue(func() bool {
					return f.working
				}))
			})
			label := T("Pairing link")
			if f.id != "" {
				label = T("Address or pairing link")
			}
			field(label, func() {
				ui.TextInput(bindField(&f.link)).Key("device-link").Label(label).Style(s.Height(heightControl)).Disabled(modelValue(func() bool {
					return f.working
				})).AutoFocus()
			})
			modelShow(
				func() bool {
					return f.err != ""
				}, func() {
					ui.Text(modelValue(func() string {
						return f.err
					})).Style(themeStyle(func() s.Attr {
						return s.TextColor(red)
					}), themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}))
				})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				modelShow(func() bool {
					return f.id != ""
				}, func() {
					button("forget-device", T("Remove device")).Disabled(modelValue(func() bool {
						return a.devices.busy
					})).OnClick(modelAction(func() { a.forgetDevice(f.id); f.Open = false }))
				})
				button("cancel-device", T("Cancel")).OnClick(modelAction(func() {
					f.Open = false
					if f.cancel != nil {
						f.cancel()
					}
				}))
				primaryButton("save-device", T("Connect")).Disabled(modelValue(func() bool {
					return a.devices.busy || a.devices.store == nil
				})).OnClick(modelAction(a.connectDeviceForm))
			})
		})
	})
}

func (a *App) savedDeviceSettings() {
	a.settingRow(T("Saved devices"), func() {
		button("settings-add-device", T("Add device")).Disabled(modelValue(func() bool {
			return !a.devices.loaded || a.devices.store == nil || a.devices.busy
		})).OnClick(modelAction(func() { a.editDevice("") }))
	})
	modelSection(func() []remote.Target { return slices.Clone(a.devices.targets) }, func() {
		for _, target := range a.devices.targets {
			a.settingRow(cmp.Or(target.Name, target.Endpoint), func() {
				button("device-connect:"+target.ID, T("Connect")).OnClick(modelAction(func() { a.settingsOpen = false; a.selectDevice(target.ID) }))
				button("device-edit:"+target.ID, T("Edit device")).Disabled(modelValue(func() bool {
					return a.devices.busy
				})).OnClick(modelAction(func() { a.editDevice(target.ID) }))
			})
		}
	})
}
