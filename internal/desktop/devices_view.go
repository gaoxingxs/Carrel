package desktop

import (
	"cmp"
	"slices"

	"carrel/internal/remote"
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

func (a *App) devicePicker(c *ui.Context) {
	d := &a.devices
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
	ui.Row(c.Key("device-picker")).FillWidth().Gap(4).Children(func() {
		if len(d.targets) == 0 {
			// There is nothing to switch until the first target is saved.
			// Avoid building and painting a dropdown on every local frame.
			ui.Text(c, T("This computer")).TextColor(muted).Grow(1)
		} else {
			dropdownOf(c, "selected-device", &d.choice, values, name, "").Label(T("Devices")).Grow(1).OnChange(func() { a.selectDevice(d.choice) })
		}
		iconButton(c, "add-device", "plus", T("Add device")).Disabled(!d.loaded || d.store == nil || d.busy).OnClick(func() { a.editDevice("") })
	})
	if d.err != "" {
		ui.Text(c, d.err).FontSize(textSmall).TextColor(red).SingleLine().Tooltip(d.err)
	}
}

func (a *App) deviceSidebar(c *ui.Context, v *deviceView) {
	ui.Column(c.Key("device-status")).Padding(4, 12, 8, 12).Gap(4).Children(func() {
		ui.Text(c, deviceStateLabel(v.state)).FontSize(textSmall).TextColor(muted).Tooltip(v.err)
		if v.state == remote.ConnectionOnline {
			label := T("Watch only")
			if remote.CanOperate(v.role) {
				label = T("Can operate")
			}
			ui.Text(c, label).FontSize(textSmall).TextColor(faint)
		}
	})
	v.list.Key = func(i int) any { e := v.rows[i].entry; return e.Kind + ":" + e.ID }
	ui.List(c.Key("remote-directory:"+v.target.ID), &v.list, len(v.rows), func(i int) {
		r := v.rows[i]
		e := r.entry
		selected := e.Kind == "session" && v.session == e.ID || e.Kind == "checkout" && v.checkout == e.ID && v.session == "" || e.Kind == "project" && v.project == e.ID && v.checkout == "" && v.session == ""
		ui.Row(c.Key(e.Kind+":"+e.ID)).Height(heightRow).Padding(0, 4, 0, float32(4+r.depth*12)).Gap(2).Children(func() {
			if e.Kind != "session" {
				glyph := "down"
				if v.folded[e.Kind+":"+e.ID] {
					glyph = "chevron"
				}
				iconButton(c, "fold", glyph, Tf("Toggle %s", e.Name)).Size(20, 20).OnClick(func() { k := e.Kind + ":" + e.ID; v.folded[k] = !v.folded[k]; v.rebuildRows() })
			}
			navButton(c, "entry", cmp.Or(e.Name, e.ID), selected).Grow(1).MinWidth(0).Padding(0, 6).Tooltip(e.Path).Children(func() {
				ui.Text(c, cmp.Or(e.Name, e.ID)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
				if e.Kind == "session" {
					color := faint
					if e.State == "running" {
						color = green
					}
					ui.Text(c, "●").FontSize(textMicro).TextColor(color).Tooltip(deviceSessionState(e.State))
				}
			}).OnClick(func() {
				switch e.Kind {
				case "project":
					v.project, v.checkout, v.session = e.ID, "", ""
				case "checkout":
					v.project, v.checkout, v.session = e.Project, e.ID, ""
				case "session":
					v.project, v.checkout, v.session = e.Project, e.Checkout, e.ID
				}
			})
		})
	}).Grow(1).MinHeight(0)
	if len(v.entries) == 0 && v.state == remote.ConnectionOnline {
		ui.Text(c, T("No sessions")).FontSize(textSmall).TextColor(muted).Padding(8)
	}
	paneBar(c, "device-foot").Children(func() {
		iconButton(c, "device-settings", "settings", T("Settings")).OnClick(a.openSettings)
		button(c, "edit-device", T("Edit device")).Disabled(a.devices.busy).OnClick(func() { a.editDevice(v.target.ID) })
	})
}

func (a *App) deviceTitle(c *ui.Context, v *deviceView) {
	bar := c.TitleBar()
	ui.Row(c.Key("device-titlebar")).Height(max(bar.Height, titleBarHeight)).Padding(0, bar.Right+8, 0, bar.Left+14).Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Image(c, carrelMarkImage()).Size(18, 18).Shrink(0)
		ui.Text(c, cmp.Or(v.target.Name, v.target.Endpoint)).FontSize(textLabel).SingleLine().Grow(1).MinWidth(0)
		button(c, "local-device", T("This computer")).OnClick(func() { a.selectDevice("") })
	})
}

func (a *App) deviceCenter(c *ui.Context, v *deviceView) {
	card(ui.Column(c.Key("device-center:"+v.target.ID)).Fill(), bgCenter).Children(func() {
		ui.Column(c).Fill().Padding(20).Gap(12).Children(func() {
			a.deviceOperationStatus(c, v)
			if v.err != "" && v.state == remote.ConnectionOnline {
				ui.Text(c, v.err).FontSize(textBody).TextColor(red)
			}
			if v.state != remote.ConnectionOnline {
				ui.Row(c.Key("device-connection")).Gap(12).AlignItems(ui.Center).Children(func() {
					label := deviceStateLabel(v.state)
					if len(v.entries) > 0 {
						label = T("Last known state")
					}
					ui.Text(c, label).FontSize(textBody).TextColor(muted).Grow(1).Tooltip(v.err)
					if v.state != remote.ConnectionConnecting {
						button(c, "retry-device", T("Reconnect")).OnClick(func() { a.selectDevice(v.target.ID) })
					}
				})
			}
			var selected *remote.DirectoryEntry
			for i := range v.entries {
				e := &v.entries[i]
				if e.Kind == "session" && e.ID == v.session || v.session == "" && e.Kind == "checkout" && e.ID == v.checkout || v.session == "" && v.checkout == "" && e.Kind == "project" && e.ID == v.project {
					selected = e
					break
				}
			}
			if selected == nil {
				ui.Text(c, T("Select a remote session")).FontSize(textHeading).TextColor(muted)
				return
			}
			e := *selected
			a.deviceOperationControls(c, v, e)
			if v.state == remote.ConnectionOnline && !slices.Contains(v.capabilities, remote.CapabilityDirectory) {
				ui.Text(c, T("This device only provides running sessions")).FontSize(textBody).TextColor(muted)
			}
			if e.Kind == "session" && e.Chat {
				if chat := v.conversation(); chat != nil {
					ui.Row(c.Key("remote-view-mode")).Gap(8).Children(func() {
						navButton(c, "remote-chat-mode", T("Chat"), !chat.terminal).OnClick(func() { chat.terminal = false })
						navButton(c, "remote-terminal-mode", T("Terminal"), chat.terminal).OnClick(func() { chat.terminal = true })
					})
				}
			}
			if e.Kind == "session" && v.terminal != nil {
				a.deviceTerminalView(c, v, e)
				return
			}
			if e.Kind == "session" && e.Chat {
				a.deviceConversationView(c, v, e)
				return
			}
			ui.Text(c, cmp.Or(e.Name, e.ID)).FontSize(textHeading).FontWeight(600)
			if e.Kind == "session" {
				ui.Text(c, deviceSessionState(e.State)).FontSize(textBody).TextColor(muted)
			}
			if e.Agent != "" {
				ui.Text(c, e.Agent).FontSize(textBody).TextColor(muted)
			}
			if e.Path != "" {
				ui.Text(c, e.Path).FontSize(textBody).TextColor(muted)
			}
			if e.Missing {
				ui.Text(c, T("Remote folder is unavailable")).FontSize(textBody).TextColor(red)
			}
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

func (a *App) deviceDialog(c *ui.Context) {
	f := a.devices.form
	if f == nil {
		return
	}
	if !f.Open {
		if f.cancel != nil {
			f.cancel()
		}
		return
	}
	modal(c, "device-dialog", &f.Open, 500, func() {
		title := T("Add device")
		if f.id != "" {
			title = T("Edit device")
		}
		dialogTitle(c, title)
		field(c, T("Device name"), func() {
			ui.TextInput(c.Key("device-name"), &f.name).Label(T("Device name")).Height(heightControl).Disabled(f.working)
		})
		label := T("Pairing link")
		if f.id != "" {
			label = T("Address or pairing link")
		}
		field(c, label, func() {
			ui.TextInput(c.Key("device-link"), &f.link).Label(label).Height(heightControl).Disabled(f.working).AutoFocus()
		})
		if f.err != "" {
			ui.Text(c, f.err).TextColor(red).FontSize(textBody)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if f.id != "" {
				button(c, "forget-device", T("Remove device")).Disabled(a.devices.busy).OnClick(func() { a.forgetDevice(f.id); f.Open = false })
			}
			button(c, "cancel-device", T("Cancel")).OnClick(func() {
				f.Open = false
				if f.cancel != nil {
					f.cancel()
				}
			})
			label := T("Connect")
			if f.working {
				label = T("Connecting…")
			}
			primaryButton(c, "save-device", label).Disabled(a.devices.busy || a.devices.store == nil).OnClick(a.connectDeviceForm)
		})
	})
}

func (a *App) savedDeviceSettings(c *ui.Context) {
	a.settingRow(c, T("Saved devices"), func() {
		button(c, "settings-add-device", T("Add device")).Disabled(!a.devices.loaded || a.devices.store == nil || a.devices.busy).OnClick(func() { a.editDevice("") })
	})
	for _, target := range a.devices.targets {
		a.settingRow(c, cmp.Or(target.Name, target.Endpoint), func() {
			button(c, "device-connect:"+target.ID, T("Connect")).OnClick(func() { a.settingsOpen = false; a.selectDevice(target.ID) })
			button(c, "device-edit:"+target.ID, T("Edit device")).Disabled(a.devices.busy).OnClick(func() { a.editDevice(target.ID) })
		})
	}
}
