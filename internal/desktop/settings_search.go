package desktop

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// settingEntry is a setting as the search finds it: by its name, its
// section's, and other words it answers to, each in English and in the
// language shown.
type settingEntry struct {
	section settingsSection
	label   string // as T translates it for its row
	terms   []string
}

// settingIndex is every setting shown now, as the sections render them:
// one that shows only in some states (pairing while phone access is off)
// is not found then, though the setting that brings it is.
func (a *App) settingIndex() []settingEntry {
	f := &a.settings
	e := []settingEntry{
		{settingsGeneral, "Language", []string{"English", "Chinese", "中文", "locale"}},
		{settingsAbout, "Version", []string{"Carrel", "build", "版本"}},
		{settingsAbout, "Check for updates", []string{"update", "download", "升级", "下载"}},
		{settingsAbout, "GitHub", []string{"repository", "source", "仓库", "源码"}},
		{settingsAbout, "Release notes", []string{"changelog", "history", "更新日志"}},
		{settingsAbout, "Report an issue", []string{"feedback", "bug", "反馈", "问题"}},
		{settingsGeneral, "Notifications", []string{"notify", "alert", "Notify me when an agent needs me"}},
		{settingsGeneral, "Data directory", []string{"folder", "storage", "path", "worktree"}},
		{settingsAppearance, "Theme", []string{"System", "Dark", "Light", "mode", "color"}},
		{settingsAppearance, "Window backdrop", []string{"vibrancy", "blur", "glass", "mica", "acrylic", "transparent", "Soft", "Frosted", "Off", "透明", "模糊", "毛玻璃", "磨砂", "柔和"}},
		{settingsAppearance, "Palette", []string{"theme", "color", "accent", "Carrel", "Slate", "Indigo", "Violet", "Rose", "Ember", "Jade", "Graphite"}},
		{settingsAppearance, "Interface font", []string{"font", "typeface"}},
		{settingsAppearance, "Terminal font", []string{"font", "size", "monospace", "Terminal font size"}},
		{settingsAppearance, "Letter spacing", []string{"font", "width", "cell"}},
		{settingsEditor, "Open files", []string{"In tabs", "Over the window", "popup"}},
		{settingsEditor, "Auto save", []string{"save"}},
		{settingsEditor, "Word wrap", []string{"wrap", "lines"}},
		{settingsEditor, "Open with", []string{"app", "VS Code", "Explorer", "IDE", "Add app…"}},
		{settingsAgents, "Plus button", []string{"+", "new", "default", "Terminal", "agent", "project", "start"}},
		{settingsTerminal, "Shell", []string{"PowerShell", "bash", "zsh", "cmd", "Command Prompt"}},
		{settingsTerminal, "Terminal backend", []string{"herdr-core", "This app", "Where new terminals run"}},
		{settingsPhone, "Allow device access", []string{"Phone", "Phone access", "mobile", "remote", "QR", "Pair", "Address", "Devices", "Cloudflare", "devtunnel", "Microsoft", "手机访问", "穿透"}},
		{settingsPhone, "Saved devices", []string{"Add device", "remote", "连接", "设备"}},
	}
	if a.coreServer.Path == "" && a.core == nil {
		e = append(e, settingEntry{settingsTerminal, "Install command", []string{"herdr-core", "install"}})
	} else {
		e = append(e, settingEntry{settingsTerminal, "herdr-core", []string{"server", "Update", "Restart server", "version"}})
	}
	for _, name := range defaultAgents {
		if f.commands[name] != nil {
			e = append(e, settingEntry{settingsAgents, name, []string{"agent", "command", "CLI", "arguments"}})
		}
	}
	if f.phone && a.phoneRunning() {
		e = append(e, settingEntry{settingsPhone, "Address", []string{"Tunnel", "network", "LAN", "Cloudflare", "devtunnel", "Microsoft", "穿透"}},
			settingEntry{settingsPhone, "Pair", []string{"QR", "code", "Pair a phone"}})
		if a.state.Phone.Provider != "" {
			e = append(e, settingEntry{settingsPhone, "Tunnel connection", []string{"Cloudflare", "devtunnel", "Microsoft", "Tunnel", "穿透", "login", "install"}})
		}
		if a.state.Phone.Provider == "cloudflare" {
			for _, label := range []string{"Cloudflare mode", "Cloudflare account", "Tunnel name or ID", "Tunnel Token", "Public URL", "Hostname routing", "Origin service"} {
				e = append(e, settingEntry{settingsPhone, label, []string{"Cloudflare", "Tunnel", "穿透", "login", "token", "domain", "登录", "域名"}})
			}
		}
		if len(a.phone.srv.Devices()) > 0 {
			e = append(e, settingEntry{settingsPhone, "Devices", []string{"phone", "Can answer", "Watch only"}})
		}
	}
	return e
}

// matches is whether every word of the query is in the entry's words.
func (e settingEntry) matches(words []string) bool {
	sec := settingsSections[e.section].name
	parts := []string{e.label, T(e.label), sec, T(sec)}
	for _, t := range e.terms {
		parts = append(parts, t, T(t))
	}
	hay := strings.ToLower(strings.Join(parts, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// findSettings marks the settings the query finds, for their rows, and
// is the sections they are in, in order: nil when there is no query.
func (a *App) findSettings() []settingsSection {
	f := &a.settings
	words := strings.Fields(strings.ToLower(f.query))
	if len(words) == 0 {
		f.found = nil
		return nil
	}
	f.found = map[string]bool{}
	var in [len(settingsSections)]bool
	for _, e := range a.settingIndex() {
		if e.matches(words) {
			f.found[T(e.label)] = true
			in[e.section] = true
		}
	}
	sections := []settingsSection{}
	for s, ok := range in {
		if ok {
			sections = append(sections, settingsSection(s))
		}
	}
	return sections
}

// settingShown is whether a setting shows: all do but while searching.
func (a *App) settingShown(label string) bool {
	return a.settings.found == nil || a.settings.found[label]
}

// foundSettings shows what the search found, under their sections' names.
func (a *App) foundSettings(found []settingsSection) {
	if len(found) == 0 {
		ui.Column().Key("settings-none").Style(style.Width(style.Fill), style.Padding(48, 0), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
			icon("search").Style(style.Width(20), style.Height(20), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
			ui.Text(T("No matching settings")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		})
		return
	}
	for i, s := range found {
		top := float32(20)
		if i == 0 {
			top = 4
		}
		ui.Text(T(settingsSections[s].name)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.FontWeight(600), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.Margin(top, 0, 2, 0))
		a.settingGroup(s)
	}
}

// settingsSearchField filters the settings of every section as it is typed.
func (a *App) settingsSearchField() {
	f := &a.settings
	field := ui.Row().Key("settings-search").Style(style.Height(heightControl), style.NoShrink(true), style.Margin(0, 0, 10, 0), style.Padding(0, 4, 0, 10), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(controlFace)
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(controlBorder)
	}))
	field.Style(themeStyle(func() style.
		Attr {
		return style.FocusWithin(

			style.BorderWidth(1), style.BorderColor(accent))
	}))

	field.Style(fade).Children(func() {
		icon("search").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))

		ui.TextInputBase(bindField(&f.query)).Placeholder(T("Search")).Key("settings-query").Label(T("Search settings")).Style(style.Grow(1), style.MinWidth(0), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		})).AutoFocus()
		modelShow(func() bool {
			return f.query != ""
		}, func() {
			iconButton("settings-clear", "close", T("Clear")).Style(style.Width(22), style.Height(22)).OnClick(modelAction(func() { f.query = "" }))
		})
	})
}
