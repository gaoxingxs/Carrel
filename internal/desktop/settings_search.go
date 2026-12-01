package desktop

import (
	"strings"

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
func (a *App) foundSettings(c *ui.Context, found []settingsSection) {
	if len(found) == 0 {
		ui.Column(c.Key("settings-none")).FillWidth().Padding(48, 0).Center().Gap(10).Children(func() {
			icon(c, "search").Size(20, 20).TextColor(faint)
			ui.Text(c, T("No matching settings")).FontSize(textBody).TextColor(muted)
		})
		return
	}
	for i, s := range found {
		top := float32(20)
		if i == 0 {
			top = 4
		}
		ui.Text(c, T(settingsSections[s].name)).FontSize(textSmall).FontWeight(600).TextColor(faint).Margin(top, 0, 2, 0)
		a.settingGroup(c, s)
	}
}

// settingsSearchField filters the settings of every section as it is typed.
func (a *App) settingsSearchField(c *ui.Context) {
	f := &a.settings
	field := ui.Row(c.Key("settings-search")).Height(heightControl).Shrink(0).Margin(0, 0, 10, 0).Padding(0, 4, 0, 10).Gap(8).Radius(radiusControl).Background(controlFace).Border(1, controlBorder)
	if field.FocusWithin() {
		field.Border(1, accent)
	}
	field.Transition(fade).Children(func() {
		icon(c, "search").Size(14, 14).TextColor(faint)
		ui.TextInputBase(c.Key("settings-query"), &f.query).Placeholder(T("Search")).Label(T("Search settings")).Grow(1).MinWidth(0).FontSize(textBody).AutoFocus()
		if f.query != "" {
			iconButton(c, "settings-clear", "close", T("Clear")).Size(22, 22).OnClick(func() { f.query = "" })
		}
	})
}
