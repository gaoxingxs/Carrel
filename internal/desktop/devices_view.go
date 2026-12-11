package desktop

import (
	"cmp"
	"slices"
	"strings"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (v *deviceView) rebuildRows() {
	if v.folded == nil {
		v.folded = map[string]bool{}
	}
	if v.showAll == nil {
		v.showAll = map[string]bool{}
	}
	q := strings.ToLower(strings.TrimSpace(v.search))
	matchesEntry := func(e remote.DirectoryEntry) bool {
		if q == "" {
			return true
		}
		return strings.Contains(strings.ToLower(e.Name), q) ||
			strings.Contains(strings.ToLower(e.Branch), q) ||
			strings.Contains(strings.ToLower(e.Agent), q) ||
			strings.Contains(strings.ToLower(e.Path), q)
	}

	key := func(e remote.DirectoryEntry) string { return e.Kind + ":" + e.ID }
	all := make(map[string]remote.DirectoryEntry, len(v.entries))
	mainCheckout := map[string]remote.DirectoryEntry{}
	v.generalRows = nil
	v.runningRows = nil
	v.projectCount = 0

	for _, e := range v.entries {
		if e.Kind == "session" && (e.State == "running" || e.State == "starting") && matchesEntry(e) {
			v.runningRows = append(v.runningRows, e)
		}
		if e.Kind == "project" && workspace.IsGeneralProject(e.ID) {
			continue
		}
		if e.Kind != "project" && workspace.IsGeneralProject(e.Project) {
			if e.Kind == "session" && matchesEntry(e) {
				v.generalRows = append(v.generalRows, e)
			}
			continue
		}
		if e.Kind == "project" {
			v.projectCount++
		}
		if e.Kind == "checkout" && e.ID == workspace.CheckoutKey(e.Project, "") {
			mainCheckout[e.Project] = e
			continue
		}
		all[key(e)] = e
	}

	// Count sessions and active indicators per project/checkout.
	sessionCount := map[string]int{}
	hasActive := map[string]bool{}
	children := map[string][]remote.DirectoryEntry{}
	for _, e := range v.entries {
		if e.Kind == "project" && workspace.IsGeneralProject(e.ID) {
			continue
		}
		if e.Kind != "project" && workspace.IsGeneralProject(e.Project) {
			continue
		}
		if e.Kind == "checkout" && e.ID == workspace.CheckoutKey(e.Project, "") {
			continue
		}
		parent := ""
		if e.Kind != "project" {
			if _, ok := all["project:"+e.Project]; ok {
				parent = "project:" + e.Project
			}
		}
		if e.Kind == "session" {
			sessionCount["project:"+e.Project]++
			if e.State == "running" || e.State == "starting" {
				hasActive["project:"+e.Project] = true
			}
			if checkout, ok := all["checkout:"+e.Checkout]; ok && checkout.Project == e.Project {
				parent = "checkout:" + e.Checkout
				sessionCount[parent]++
				if e.State == "running" || e.State == "starting" {
					hasActive[parent] = true
				}
			}
			if p, ok := all["session:"+e.Parent]; ok && p.Project == e.Project && p.Checkout == e.Checkout && p.ID != e.ID {
				parent = "session:" + e.Parent
			}
		}
		children[parent] = append(children[parent], e)
	}

	// When searching, compute which subtrees contain a match.
	visibleInSearch := map[string]bool{}
	if q != "" {
		var mark func(k string, visiting map[string]bool) bool
		mark = func(k string, visiting map[string]bool) bool {
			if res, ok := visibleInSearch[k]; ok {
				return res
			}
			if visiting[k] {
				return false
			}
			visiting[k] = true
			hit := matchesEntry(all[k])
			for _, c := range children[k] {
				if mark(key(c), visiting) {
					hit = true
				}
			}
			delete(visiting, k)
			visibleInSearch[k] = hit
			return hit
		}
		for k := range all {
			mark(k, map[string]bool{})
		}
	}

	v.rows = nil
	seen := map[string]bool{}
	type pending struct {
		row    deviceRow
		hidden bool
	}
	makeRow := func(e remote.DirectoryEntry, depth int) deviceRow {
		k := key(e)
		r := deviceRow{entry: e, depth: depth, count: sessionCount[k], active: hasActive[k]}
		if e.Kind == "project" {
			if mc, ok := mainCheckout[e.ID]; ok {
				r.branch = mc.Branch
			}
		}
		return r
	}
	visit := func(root remote.DirectoryEntry) {
		stack := []pending{{row: makeRow(root, 0)}}
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if p.row.kind != "" {
				if !p.hidden {
					v.rows = append(v.rows, p.row)
				}
				continue
			}
			k := key(p.row.entry)
			if seen[k] {
				continue
			}
			if q != "" && !visibleInSearch[k] {
				seen[k] = true
				continue
			}
			seen[k] = true
			if !p.hidden {
				v.rows = append(v.rows, p.row)
			}
			kids := children[k]
			childHidden := p.hidden || (q == "" && v.folded[k])
			childDepth := min(p.row.depth+1, 8)

			// Apply Show more / Show less folding for direct session lists under a project or checkout.
			if q == "" && !childHidden && (p.row.entry.Kind == "project" || p.row.entry.Kind == "checkout") {
				var nonSessions, sessions []remote.DirectoryEntry
				for _, c := range kids {
					if c.Kind == "session" {
						sessions = append(sessions, c)
					} else {
						nonSessions = append(nonSessions, c)
					}
				}
				if len(sessions) > sessionsShown {
					if !v.showAll[k] {
						shown := make([]remote.DirectoryEntry, 0, sessionsShown+2)
						hidden := make([]remote.DirectoryEntry, 0, len(sessions))
						for i, c := range sessions {
							keep := i < sessionsShown || c.ID == v.session || c.State == "running" || c.State == "starting"
							if keep {
								shown = append(shown, c)
							} else {
								hidden = append(hidden, c)
							}
						}
						for _, c := range slices.Backward(hidden) {
							stack = append(stack, pending{row: makeRow(c, childDepth), hidden: true})
						}
						if len(hidden) > 0 {
							stack = append(stack, pending{row: deviceRow{kind: "more", count: len(hidden), parent: k, depth: childDepth}})
						}
						for _, c := range slices.Backward(shown) {
							stack = append(stack, pending{row: makeRow(c, childDepth)})
						}
						for _, c := range slices.Backward(nonSessions) {
							stack = append(stack, pending{row: makeRow(c, childDepth)})
						}
						continue
					}
					stack = append(stack, pending{row: deviceRow{kind: "less", parent: k, depth: childDepth}})
				}
			}

			for _, c := range slices.Backward(kids) {
				stack = append(stack, pending{row: makeRow(c, childDepth), hidden: childHidden})
			}
		}
	}
	for _, e := range children[""] {
		visit(e)
	}
	// A malformed/cyclic parent graph must not hang or hide otherwise
	// readable records. Navigation is metadata only, never local paths.
	for _, e := range v.entries {
		if e.Kind == "project" && workspace.IsGeneralProject(e.ID) {
			continue
		}
		if e.Kind != "project" && workspace.IsGeneralProject(e.Project) {
			continue
		}
		if e.Kind == "checkout" && e.ID == workspace.CheckoutKey(e.Project, "") {
			continue
		}
		if !seen[key(e)] {
			visit(e)
		}
	}
}

func (a *App) devicePicker() {
	d := &a.devices
	modelSection(func() any { return []any{d.choice, slices.Clone(d.targets)} }, func() {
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

func (a *App) deviceNewChatButton(v *deviceView) {
	modelSection(func() any { return v.newChatOpen }, func() {
		navButton("remote-new-chat-button", T("New conversation"), v.newChatOpen).Children(func() {
			icon("new-chat").Style(s.Width(15), s.Height(15))
			ui.Text(T("New conversation")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}), s.FontWeight(500))
		}).OnClick(modelAction(func() { a.openDeviceNewChat(v, v.project, v.checkout) }))
	})
}

func (a *App) deviceSearchEntry(v *deviceView) {
	modelSection(func() any { return !v.searchOpen && v.search == "" }, func() {
		label := T("Search projects and conversations")
		if !v.searchOpen && v.search == "" {
			navButton("remote-filter-button", label, false).Children(func() {
				icon("search").Style(s.Width(15), s.Height(15))
				ui.Text(T("Search")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textLabel)
				}))
			}).OnClick(modelAction(func() { v.searchOpen, v.searchFocus = true, true }))
			return
		}
		field := ui.Row().Key("remote-filter").Style(s.Height(heightRow), s.NoShrink(true), s.Padding(0, 4, 0, 9), s.Gap(8), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(controlFace)
		}), s.BorderWidth(1), themeStyle(func() s.Attr {
			return s.BorderColor(controlBorder)
		}))
		field.Style(themeStyle(func() s.Attr { return s.FocusWithin(s.BorderColor(accent)) }))
		model := currentModel()
		ui.Watch(field.FocusWithin, func(focused, _ bool) {
			if focused {
				v.searchFocused = true
			} else if v.searchFocused && v.search == "" {
				v.searchOpen, v.searchFocused = false, false
				model.schedule()
			}
		})
		field.Style(fade).Children(func() {
			icon("search").Style(s.Width(15), s.Height(15), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
			input := ui.TextInputBase(bindField(&v.search)).Placeholder(T("Search")).OnChange(modelAction(func() {
				v.rebuildRows()
			})).Key("remote-session-filter").Label(label).Style(s.Grow(1), themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}))
			if v.searchFocus {
				input.Focus()
				v.searchFocus = false
			}
			modelShow(func() bool { return v.search != "" }, func() {
				iconButton("remote-clear-filter", "close", T("Clear")).Style(s.Width(22), s.Height(22)).OnClick(modelAction(func() {
					v.search = ""
					v.rebuildRows()
				}))
			})
		})
	})
}

func (a *App) deviceRunningSection(v *deviceView) {
	modelSection(func() any { return []any{slices.Clone(v.runningRows), v.session, v.newChatOpen} }, func() {
		if len(v.runningRows) == 0 {
			return
		}
		ui.Column().Key("remote-running").Style(s.NoShrink(true), s.Padding(4, 4, 4, 4), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Height(24), s.Padding(0, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(T("Running")).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(600), themeStyle(func() s.Attr { return s.TextColor(muted) }))
				ui.Box().Style(s.Height(16), s.Padding(0, 5), s.Radius(8), themeStyle(func() s.Attr {
					return s.Background(green.Alpha(.14))
				}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Textf("%d", len(v.runningRows)).Style(themeStyle(func() s.Attr { return s.FontSize(textMicro) }), themeStyle(func() s.Attr { return s.TextColor(green) }))
				})
			})
			for _, e := range v.runningRows {
				entry := e
				selected := !v.newChatOpen && v.session == entry.ID
				a.deviceSessionButton(v, entry, selected, "run:"+entry.ID)
			}
		})
	})
}

func (a *App) deviceProjectsHeading(v *deviceView) {
	modelSection(func() any {
		anyExpanded := false
		for _, e := range v.entries {
			if e.Kind == "project" && !workspace.IsGeneralProject(e.ID) && !v.folded["project:"+e.ID] {
				anyExpanded = true
				break
			}
		}
		return []any{v.projectCount, anyExpanded}
	}, func() {
		anyExpanded := false
		for _, e := range v.entries {
			if e.Kind == "project" && !workspace.IsGeneralProject(e.ID) && !v.folded["project:"+e.ID] {
				anyExpanded = true
				break
			}
		}
		row := ui.Row().Key("remote-projects-heading").Style(s.Height(heightRow), s.NoShrink(true), s.Padding(0, 6, 0, 14), s.Gap(2))
		row.Children(func() {
			ui.Text(T("Projects")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), s.FontWeight(600), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.SingleLine(true))
			if v.projectCount > 0 {
				ui.Box().Style(s.Height(16), s.Padding(0, 5), s.Radius(8), themeStyle(func() s.Attr {
					return s.Background(fg.Alpha(.06))
				}), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, 0, 4)).Children(func() {
					ui.Textf("%d", v.projectCount).Style(themeStyle(func() s.Attr {
						return s.FontSize(textMicro)
					}), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}))
				})
			}
			ui.Box().Style(s.Grow(1))
			row.Group()
			if v.projectCount > 0 {
				name, label := "unfold", T("Expand all")
				if anyExpanded {
					name, label = "fold", T("Collapse all")
				}
				toneButton("remote-fold-all", label, &faint, func() {
					icon(name).Style(s.Width(14), s.Height(14))
				}).Style(s.Width(24), s.Height(24), themeStyle(func() s.Attr {
					return s.GroupHover(s.TextColor(muted))
				})).OnClick(modelAction(func() {
					fold := name == "fold"
					for _, e := range v.entries {
						if e.Kind == "project" && !workspace.IsGeneralProject(e.ID) {
							v.folded["project:"+e.ID] = fold
						}
					}
					v.rebuildRows()
				}))
			}
		})
	})
}

func (a *App) deviceSessionButton(v *deviceView, e remote.DirectoryEntry, selected bool, key string) {
	btn := ui.ButtonBase().Key(key).Label(cmp.Or(e.Name, e.ID)).Style(
		s.Height(heightRow), s.Grow(1), s.MinWidth(0), s.Padding(0, 6, 0, 8), s.Radius(radiusControl), s.Gap(7),
		themeStyle(func() s.Attr {
			if selected {
				return s.Background(fillSelected)
			}
			return s.Background(fillHover.Alpha(0))
		}),
	)
	if !selected {
		btn.Style(themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover)) }))
	}
	btn.Tooltip(e.Path).Style(fade).Children(func() {
		if selected {
			ui.Box().Key("active-bar").Style(s.Position(s.Absolute), s.Left(1), s.Top((heightRow-14)/2), s.Width(2.5), s.Height(14), s.Radius(2), themeStyle(func() s.Attr {
				return s.Background(accent)
			}))
		}
		if e.Agent != "" && e.Agent != "Shell" {
			agentIcon(e.Agent, 15)
		} else {
			icon("terminal").Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr { return s.TextColor(muted) }))
		}
		ui.Text(cmp.Or(e.Name, e.ID)).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), themeStyle(func() s.Attr {
			if selected {
				return s.TextColor(fg)
			}
			return s.TextColor(muted)
		}), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if e.State == "running" || e.State == "starting" {
			dotColor := green
			if e.State == "starting" {
				dotColor = yellow
			}
			ui.Text("●").Style(themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), s.TextColor(dotColor)).Tooltip(deviceSessionState(e.State))
		}
	}).OnClick(modelAction(func() { a.selectDeviceSession(v, e) }))
}

func (a *App) deviceGeneralChatsSection(v *deviceView) {
	modelSection(func() any {
		return []any{slices.Clone(v.generalRows), v.generalCollapsed, v.showAll[workspace.GeneralProjectID], v.session, v.newChatOpen}
	}, func() {
		items := v.generalRows
		if len(items) == 0 {
			return
		}
		ui.Column().Key("remote-general-chats").Style(s.NoShrink(true), s.Padding(6, 4, 4, 4), s.Gap(1)).Children(func() {
			row := ui.Row().Key("remote-general-heading").Style(s.Height(heightRow), s.NoShrink(true), s.Padding(0, 2, 0, 10), s.Gap(2))
			row.Group()
			row.Children(func() {
				title := ui.ButtonBase().Key("remote-general-title").Label(T("Chats")).Style(s.Height(heightRow), s.Grow(1), s.MinWidth(0), s.Justify(s.Start), s.Gap(4), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}), themeStyle(func() s.Attr {
					return s.Hover(s.TextColor(fg))
				}))
				title.Children(func() {
					ui.Text(T("Chats")).Style(themeStyle(func() s.Attr { return s.FontSize(textBody) }), s.FontWeight(600), s.SingleLine(true))
					ui.Box().Style(s.Height(16), s.Padding(0, 5), s.Radius(8), themeStyle(func() s.Attr {
						return s.Background(fg.Alpha(.06))
					}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Textf("%d", len(items)).Style(themeStyle(func() s.Attr { return s.FontSize(textMicro) }), themeStyle(func() s.Attr { return s.TextColor(faint) }))
					})
					ui.Box().Style(s.Grow(1))
				}).OnClick(modelAction(func() { v.generalCollapsed = !v.generalCollapsed }))
				foldLabel := T("Collapse chats")
				if v.generalCollapsed {
					foldLabel = T("Expand chats")
				}
				toneButton("remote-general-fold", foldLabel, &faint, func() {
					ic := icon("chevron").Style(s.Width(12), s.Height(12))
					foldChevron(ic, func() bool { return !v.generalCollapsed })
				}).Style(s.Width(24), s.Height(24), themeStyle(func() s.Attr {
					return s.GroupHover(s.TextColor(muted))
				})).OnClick(modelAction(func() { v.generalCollapsed = !v.generalCollapsed }))
				toneButton("remote-new-general", T("New conversation"), &faint, func() {
					icon("plus").Style(s.Width(14), s.Height(14))
				}).Style(s.Width(24), s.Height(24), themeStyle(func() s.Attr {
					return s.GroupHover(s.TextColor(muted))
				})).OnClick(modelAction(func() {
					a.openDeviceNewChat(v, workspace.GeneralProjectID, workspace.CheckoutKey(workspace.GeneralProjectID, ""))
				}))
			})
			if v.generalCollapsed {
				return
			}
			limit := len(items)
			if !v.showAll[workspace.GeneralProjectID] && limit > sessionsShown {
				limit = sessionsShown
			}
			for i := 0; i < limit; i++ {
				e := items[i]
				a.deviceSessionButton(v, e, !v.newChatOpen && v.session == e.ID, "gen:"+e.ID)
			}
			if len(items) > sessionsShown {
				if !v.showAll[workspace.GeneralProjectID] {
					rem := len(items) - limit
					lbl := Tf("Show more · %d", rem)
					ui.ButtonBase().Key("remote-general-more").Label(lbl).Style(s.Height(heightSmall), s.Padding(0, 8), s.Radius(radiusControl), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), themeStyle(func() s.Attr {
						return s.Hover(s.Background(fillHover), s.TextColor(muted))
					})).Children(func() {
						ui.Text(lbl).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }))
					}).OnClick(modelAction(func() { v.showAll[workspace.GeneralProjectID] = true }))
				} else {
					lbl := T("Show less")
					ui.ButtonBase().Key("remote-general-less").Label(lbl).Style(s.Height(heightSmall), s.Padding(0, 8), s.Radius(radiusControl), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), themeStyle(func() s.Attr {
						return s.Hover(s.Background(fillHover), s.TextColor(muted))
					})).Children(func() {
						ui.Text(lbl).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }))
					}).OnClick(modelAction(func() { v.showAll[workspace.GeneralProjectID] = false }))
				}
			}
		})
	})
}

func (a *App) deviceSidebar(v *deviceView) {
	// Compact connection & role strip
	ui.Row().Key("device-status").Style(s.NoShrink(true), s.Padding(2, 12, 6, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text("●").Style(themeStyle(func() s.Attr {
			return s.FontSize(textMicro)
		}), s.Dynamic(func() s.Attr {
			currentModel().appearance.Get()
			switch modelValue(func() remote.ConnectionState { return v.state }).Get() {
			case remote.ConnectionOnline:
				return s.TextColor(green)
			case remote.ConnectionConnecting:
				return s.TextColor(yellow)
			default:
				return s.TextColor(faint)
			}
		}))
		ui.Text(modelValue(func() string {
			return deviceStateLabel(v.state)
		})).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}), s.SingleLine(true)).Tooltip(modelValue(func() string { return v.err }))
		ui.Spacer()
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
			}), s.SingleLine(true))
		})
	})

	a.deviceRunningSection(v)
	a.deviceProjectsHeading(v)

	v.list.Item = func(i int) any {
		r := v.rows[i]
		return struct {
			Row                        deviceRow
			Project, Checkout, Session string
			Folded, NewChat            bool
		}{r, v.project, v.checkout, v.session, v.folded[r.entry.Kind+":"+r.entry.ID], v.newChatOpen}
	}
	v.list.Key = func(i int) any {
		r := v.rows[i]
		if r.kind != "" {
			return r.kind + ":" + r.parent
		}
		return r.entry.Kind + ":" + r.entry.ID
	}
	indexedList(
		&v.list, func() int {
			return len(v.rows)
		}, func(i int) {
			r := v.rows[i]
			if r.kind == "more" || r.kind == "less" {
				lbl := T("Show less")
				if r.kind == "more" {
					lbl = Tf("Show more · %d", r.count)
				}
				ui.Row().Key(r.kind+":"+r.parent).Style(s.Height(heightSmall), s.Padding(0, 4, 0, float32(10+r.depth*14))).Children(func() {
					ui.ButtonBase().Key("toggle-more").Label(lbl).Style(s.Height(heightSmall), s.Padding(0, 8), s.Radius(radiusControl), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), themeStyle(func() s.Attr {
						return s.Hover(s.Background(fillHover), s.TextColor(muted))
					})).Children(func() {
						ui.Text(lbl).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }))
					}).OnClick(modelAction(func() {
						v.showAll[r.parent] = r.kind == "more"
						v.rebuildRows()
					}))
				})
				return
			}
			e := r.entry
			selected := !v.newChatOpen && (e.Kind == "session" && v.session == e.ID || e.Kind == "checkout" && v.checkout == e.ID && v.session == "" || e.Kind == "project" && v.project == e.ID && v.checkout == "" && v.session == "")
			if e.Kind == "session" {
				indent := float32(max(r.depth-1, 0) * 14)
				ui.Row().Key(e.Kind+":"+e.ID).Style(s.Height(heightRow), s.Padding(0, 4, 0, 14+indent)).Children(func() {
					a.deviceSessionButton(v, e, selected, "entry")
				})
				return
			}
			// Project or non-main Checkout row
			row := ui.Row().Key(e.Kind+":"+e.ID).Style(
				s.Height(projectHeight), s.Padding(0, 2, 0, float32(4+r.depth*12)), s.Gap(2), s.Align(s.Center), s.Radius(radiusControl),
				themeStyle(func() s.Attr {
					if selected {
						return s.Background(fillSelected)
					}
					return s.Background(fillHover.Alpha(0))
				}),
				themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover)) }),
			)
			row.Group()
			row.Style(fade).Children(func() {
				k := e.Kind + ":" + e.ID
				folded := v.folded[k]
				glyph := "down"
				if folded {
					glyph = "chevron"
				}
				iconButton("fold", glyph, Tf("Toggle %s", cmp.Or(e.Name, e.ID))).Style(s.Width(20), s.Height(20)).OnClick(modelAction(func() {
					v.folded[k] = !v.folded[k]
					v.rebuildRows()
				}))
				entryBtn := ui.ButtonBase().Key("entry").Label(cmp.Or(e.Name, e.ID)).Style(
					s.Height(projectHeight), s.Grow(1), s.MinWidth(0), s.Padding(0, 4), s.Gap(6), s.Justify(s.Start),
					themeStyle(func() s.Attr {
						if selected {
							return s.TextColor(fg)
						}
						return s.TextColor(muted)
					}),
					themeStyle(func() s.Attr { return s.GroupHover(s.TextColor(fg)) }),
				).Tooltip(e.Path)
				entryBtn.Children(func() {
					ic := "folder"
					if e.Kind == "checkout" {
						ic = "branch"
					}
					icon(ic).Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					ui.Text(cmp.Or(e.Name, e.ID)).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), s.FontWeight(500), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					if r.branch != "" {
						ui.Text(r.branch).Style(themeStyle(func() s.Attr {
							return s.FontSize(textMicro)
						}), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}), s.SingleLine(true), s.MaxWidth(70))
					}
					if r.active {
						ui.Text("●").Style(themeStyle(func() s.Attr { return s.FontSize(textMicro) }), s.TextColor(green))
					}
				}).OnClick(modelAction(func() {
					if e.Kind == "project" {
						a.selectDeviceProject(v, e.ID)
					} else {
						a.selectDeviceCheckout(v, e.Project, e.ID)
					}
				}))
				toneButton("quick-new", Tf("New session in %s", cmp.Or(e.Name, e.ID)), &faint, func() {
					icon("plus").Style(s.Width(13), s.Height(13))
				}).Style(s.Width(22), s.Height(22), themeStyle(func() s.Attr {
					return s.GroupHover(s.TextColor(muted))
				})).OnClick(modelAction(func() {
					if e.Kind == "project" {
						a.openDeviceNewChat(v, e.ID, "")
					} else {
						a.openDeviceNewChat(v, e.Project, e.ID)
					}
				}))
			})
		}).Key("remote-directory:"+v.target.ID).
		Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 4, 4, 4))

	modelShow(
		func() bool {
			return strings.TrimSpace(v.search) != "" && len(v.rows) == 0 && len(v.generalRows) == 0
		}, func() {
			ui.Text(T("No matching projects or sessions")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.Padding(8, 12))
		})
	modelShow(
		func() bool {
			return strings.TrimSpace(v.search) == "" && len(v.entries) == 0 && v.state == remote.ConnectionOnline
		}, func() {
			ui.Text(T("No sessions")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.Padding(8, 12))
		})

	a.deviceGeneralChatsSection(v)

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
		iconButton("remote-inspector-toggle", "panel-right", T("Remote inspector")).OnClick(modelAction(func() { a.toggleDeviceInspector(v) }))
	})
}

func (a *App) deviceCenter(v *deviceView) {
	card(ui.Column().Key("device-center:"+v.target.ID).Style(s.Width(s.Fill), s.Height(s.Fill)), &bgCenter).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14, 18, 14, 18), s.Gap(10)).Children(func() {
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
					ui.Row().Key("device-connection").Style(s.Gap(12), s.Align(s.Center), s.Padding(6, 10), s.Radius(radiusControl), themeStyle(func() s.Attr {
						return s.Background(fg.Alpha(.04))
					})).Children(func() {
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
			modelShow(
				func() bool {
					return v.state == remote.ConnectionOnline && !slices.Contains(v.capabilities, remote.CapabilityDirectory)
				}, func() {
					ui.Text(T("This device only provides running sessions")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}))
				})

			type stageKey struct {
				project, checkout, session string
				entryKind, entryID         string
				newChat                    bool
			}
			modelDynamic(func() stageKey {
				e := v.selectedEntry()
				return stageKey{v.project, v.checkout, v.session, e.Kind, e.ID, v.newChatOpen}
			}, func(sk stageKey) {
				entry := func() remote.DirectoryEntry { return v.selectedEntry() }
				if sk.newChat || entry().ID == "" {
					a.deviceNewChatView(v)
					return
				}
				e := entry()
				if e.Kind != "session" {
					a.deviceTargetView(v, e)
					return
				}

				// Unified remote session header
				ui.Row().Key("remote-session-header").Style(s.NoShrink(true), s.Gap(10), s.Align(s.Center), s.Padding(0, 0, 6, 0)).Children(func() {
					if e.Agent != "" && e.Agent != "Shell" {
						agentIcon(e.Agent, 18)
					} else {
						icon("terminal").Style(s.Width(16), s.Height(16), themeStyle(func() s.Attr { return s.TextColor(muted) }))
					}
					ui.Text(modelValue(func() string { return cmp.Or(v.selectedEntry().Name, v.selectedEntry().ID) })).Style(
						themeStyle(func() s.Attr { return s.FontSize(textHeading) }),
						s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true),
					)
					ui.Box().Style(s.Height(20), s.Padding(0, 8), s.Radius(10), s.Dynamic(func() s.Attr {
						currentModel().appearance.Get()
						if modelValue(func() bool { return v.selectedEntry().State == "running" }).Get() {
							return s.Background(green.Alpha(.14))
						}
						return s.Background(fg.Alpha(.06))
					}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(modelValue(func() string { return deviceSessionState(v.selectedEntry().State) })).Style(
							themeStyle(func() s.Attr { return s.FontSize(textSmall) }),
							s.Dynamic(func() s.Attr {
								currentModel().appearance.Get()
								if modelValue(func() bool { return v.selectedEntry().State == "running" }).Get() {
									return s.TextColor(green)
								}
								return s.TextColor(muted)
							}),
						)
					})
					modelDynamic(func() *deviceConversation { return v.conversation() }, func(chat *deviceConversation) {
						if chat == nil || !e.Chat {
							return
						}
						ui.Row().Key("remote-view-mode").Style(s.Padding(2), s.Gap(2), s.Radius(radiusControl), themeStyle(func() s.Attr {
							return s.Background(controlFace)
						}), s.BorderWidth(1), themeStyle(func() s.Attr {
							return s.BorderColor(edge)
						})).Children(func() {
							seg := func(key, lbl string, active func() bool, onClick func()) {
								b := ui.ButtonBase().Key(key).Label(lbl).Style(
									s.Height(24), s.Padding(0, 10), s.Radius(radiusSmall),
									themeStyle(func() s.Attr { return s.TextColor(muted) }),
									styleWhen(active, func() s.Attr { return s.Of(s.Background(fillActive), s.TextColor(accentInk)) }),
									fade,
								)
								b.Children(func() {
									ui.Text(lbl).Style(themeStyle(func() s.Attr { return s.FontSize(textSmall) }), s.FontWeight(500))
								}).OnClick(modelAction(onClick))
							}
							seg("remote-chat-mode", T("Chat"), func() bool { return !chat.terminal }, func() { chat.terminal = false })
							seg("remote-terminal-mode", T("Terminal"), func() bool { return chat.terminal }, func() { chat.terminal = true })
						})
					})
					modelSection(func() any {
						cur := v.selectedEntry()
						return []any{cur.State, cur.Resume, slices.Clone(v.capabilities)}
					}, func() {
						a.deviceSessionActions(v, v.selectedEntry())
					})
				})

				type contentKey struct {
					terminal *deviceTerminal
					chat     *deviceConversation
					chatMode bool
				}
				modelDynamic(func() contentKey {
					cur := entry()
					return contentKey{v.terminal, v.conversation(), cur.Chat}
				}, func(contentKey) {
					cur := entry()
					if v.terminal != nil {
						a.deviceTerminalView(v, cur)
						return
					}
					if cur.Chat {
						a.deviceConversationView(v, cur)
						return
					}
					modelSection(entry, func() {
						cur := entry()
						if cur.Agent != "" {
							ui.Text(cur.Agent).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
							}))
						}
						if cur.Path != "" {
							ui.Text(cur.Path).Style(themeStyle(func() s.Attr {
								return s.FontSize(textBody)
							}), themeStyle(func() s.Attr {
								return s.TextColor(muted)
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
