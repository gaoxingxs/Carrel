package desktop

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/remote"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var themeValues = []string{"", "dark", "light"}

type shellChoice struct {
	Name string
	Argv []string // nil: the system's shell
}

// shellChoices are the shells installed here.
func shellChoices() []shellChoice {
	choices := []shellChoice{{Name: T("System default")}}
	add := func(name string, argv ...string) {
		if path, err := exec.LookPath(argv[0]); err == nil {
			choices = append(choices, shellChoice{name, append([]string{path}, argv[1:]...)})
		}
	}
	if runtime.GOOS == "windows" {
		add("PowerShell 7", "pwsh.exe", "-NoLogo")
		add("Windows PowerShell", "powershell.exe", "-NoLogo")
		add(T("Command Prompt"), "cmd.exe")
		for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432"), os.Getenv("LOCALAPPDATA") + `\Programs`} {
			bash := filepath.Join(dir, "Git", "bin", "bash.exe")
			if _, err := os.Stat(bash); dir != "" && err == nil {
				choices = append(choices, shellChoice{"Git Bash", []string{bash, "--login", "-i"}})
				break
			}
		}
		return choices
	}
	add("zsh", "zsh", "-l")
	add("bash", "bash", "-l")
	add("fish", "fish", "-l")
	return choices
}

type settingsForm struct {
	theme    int
	backdrop int
	// textSize is the interface text size, as its tier in uiTextSizes.
	textSize int
	font     float64
	spacing  float64 // letter spacing, in percent
	shells   []shellChoice
	shell    string
	notify   bool
	backend  int // 0 herdr-core, 1 this app
	// The installed families, proportional and monospaced, each after
	// the platform's own; uiFont and monoFont are the choices shown.
	uiFonts, monoFonts []string
	uiFont, monoFont   string
	// fileOpen is 0 for tabs, 1 for the popup.
	fileOpen           int
	autoSave, wordWrap bool
	lang               int // in i18n.Languages
	// commands are the agents' command lines as typed, by agent.
	commands map[string]*string
	// addAction is what a project's + button starts, as the choice shows.
	addAction string
	// phone is phone access; phoneAddress the address chosen, or "Tunnel"
	// with phoneTunnel the one typed.
	phone                                            bool
	phoneAddress, phoneTunnel, phoneWebShell         string
	cloudflareMode                                   int
	cloudflareTunnel, cloudflareURL, cloudflareToken string
	relayURL, relayToken                             string
	// pairRole is the role a phone pairs in: 0 answers, 1 watches only.
	pairRole int
	// query searches the settings; found are the names of those it finds,
	// nil without a query.
	query string
	found map[string]bool
}

// defaultFont is how a font setting shows the platform's own. A change of
// language makes the settings form again, with the new word.
func defaultFont() string { return T("Default") }

// fontList puts a chosen family before the platform's, which fall back for
// what it lacks, as Chinese in a Latin font.
func fontList(chosen, base string) string {
	switch {
	case chosen == "":
		return base
	case base == "":
		return chosen
	}
	return chosen + ", " + base
}

// monoFont is the family of terminals and code.
func (a *App) monoFont() string { return fontList(a.state.TerminalFont, terminalFont) }

// loadFonts lists the installed families off the UI thread: the first
// listing asks the system, which takes a while with many fonts.
func (a *App) loadFonts() {
	go func() {
		prop, mono := []string{defaultFont()}, []string{defaultFont()}
		for _, f := range ui.FontFamilies() {
			if f.Monospaced {
				mono = append(mono, f.Name)
			} else {
				prop = append(prop, f.Name)
			}
		}
		a.post(func() { a.settings.uiFonts, a.settings.monoFonts = prop, mono })
	}()
}

func (a *App) applyUIFont(family string) {
	if family == defaultFont() {
		family = ""
	}
	a.state.UIFont = family
	a.theme = nil // followTheme makes it again with the font
	a.save()
}

// setTextSize sizes the interface's text: the theme is made again with
// it as the next frame starts.
func (a *App) setTextSize(size float32) {
	a.state.UIFontSize = snapTextSize(size)
	a.theme = nil
	a.save()
}

func (a *App) applyMonoFont(family string) {
	if family == defaultFont() {
		family = ""
	}
	a.state.TerminalFont = family
	a.applyFont(a.state.FontSize)
}

// loadShells discovers installed shells off the UI thread and caches them.
func (a *App) loadShells() {
	go func() {
		choices := shellChoices()
		a.post(func() {
			a.shellChoicesCache = choices
			if !a.settingsOpen {
				return
			}
			a.applyShellChoices(&a.settings, choices)
		})
	}()
}

func (a *App) applyShellChoices(f *settingsForm, base []shellChoice) {
	choices := slices.Clone(base)
	if len(choices) == 0 {
		choices = []shellChoice{{Name: T("System default")}}
	}
	f.shells = choices
	f.shell = f.shells[0].Name
	for _, s := range f.shells {
		if slices.Equal(s.Argv, a.state.Shell) {
			f.shell = s.Name
		}
	}
	if len(a.state.Shell) > 0 && f.shell == f.shells[0].Name {
		// A shell set by hand that is not among those found.
		f.shells = append(f.shells, shellChoice{filepath.Base(a.state.Shell[0]), a.state.Shell})
		f.shell = filepath.Base(a.state.Shell[0])
	}
}

func (a *App) openSettings() {
	f := settingsForm{theme: max(0, slices.Index(themeValues, a.state.Theme)), backdrop: max(0, slices.Index(backdropValues, a.state.Backdrop)), font: float64(a.state.FontSize), spacing: a.letterSpacing(), notify: !a.state.Quiet,
		uiFont: cmp.Or(a.state.UIFont, defaultFont()), monoFont: cmp.Or(a.state.TerminalFont, defaultFont()),
		autoSave: a.state.AutoSave, wordWrap: a.state.WordWrap}
	f.textSize = max(0, slices.Index(uiTextSizes, snapTextSize(a.state.UIFontSize)))
	if a.state.FilePopup {
		f.fileOpen = 1
	}
	if a.state.LocalTerminals {
		f.backend = 1
	}
	f.lang = max(0, slices.IndexFunc(i18n.Languages, func(l i18n.Language) bool { return l.Code == i18n.Lang() }))
	f.commands = map[string]*string{}
	for _, name := range defaultAgents {
		line := a.state.AgentCommands[name]
		f.commands[name] = &line
	}
	f.addAction = cmp.Or(a.addAction(), T("Terminal"))
	a.applyShellChoices(&f, a.shellChoicesCache)
	if len(a.shellChoicesCache) == 0 {
		a.loadShells()
	}
	f.phone = a.state.Phone.On
	f.phoneTunnel = a.state.Phone.Address
	f.cloudflareMode = cloudflareModeIndex(a.state.Phone.CloudflareMode)
	f.cloudflareTunnel, f.cloudflareURL = a.state.Phone.CloudflareTunnel, a.state.Phone.CloudflareURL
	f.relayURL = a.state.Phone.RelayURL
	f.phoneWebShell = a.state.Phone.WebShellURL
	if a.phone.srv != nil {
		f.pairRole = roleIndex(a.phone.srv.PairRole())
	}
	a.settings = f
	a.settingsOpen = true
	a.phone.pairing = false
	if a.phoneRunning() {
		a.findPhoneAddresses()
	}
	a.loadFonts()
	a.readCoreStatus()
}

func (a *App) applyFont(size float32) {
	a.state.FontSize = size
	for _, l := range a.live {
		l.Term.SetFont(a.terminalFont())
	}
	a.save()
}

// terminalFont is the font of terminals: the family and size chosen, its
// columns as far apart as the letter spacing says.
func (a *App) terminalFont() terminal.Font {
	f := terminal.Font{Family: a.monoFont(), Size: a.state.FontSize}
	if a.state.LetterSpacing > 0 {
		f.CellWidth = a.state.LetterSpacing / 100
	}
	return f
}

// letterSpacing is the letter spacing in percent, as the setting shows it.
func (a *App) letterSpacing() float64 {
	if a.state.LetterSpacing <= 0 {
		return 100
	}
	return float64(a.state.LetterSpacing)
}

// fontChoices are the families listed, or while they load the one chosen.
func fontChoices(listed []string, chosen string) []string {
	if len(listed) == 0 {
		return []string{chosen}
	}
	return listed
}

// settingLabel is the width of the settings' names.
const settingLabel = 120

// settingsSection is a page of Settings, chosen in its sidebar.
type settingsSection int

const (
	settingsGeneral settingsSection = iota
	settingsAppearance
	settingsEditor
	settingsTerminal
	settingsAgents
	settingsPhone
	settingsAbout
)

var settingsSections = [...]struct{ name, icon string }{
	settingsGeneral:    {"General", "settings"},
	settingsAppearance: {"Appearance", "palette"},
	settingsEditor:     {"Editor", "edit"},
	settingsTerminal:   {"Terminal", "terminal"},
	settingsAgents:     {"Agents", "spark"},
	settingsPhone:      {"Device access", "phone"},
	settingsAbout:      {"About", "info"},
}

// openSettingsAt opens Settings on a section.
func (a *App) openSettingsAt(s settingsSection) {
	a.openSettings()
	a.settingsSection = s
}

// settingRow is a setting: its name, then its controls, centered on one
// line. Settings are parted by room alone, the same above and below each.
// While searching, only those found show.
func (a *App) settingRow(label string, fn func()) {
	if !a.settingShown(label) {
		return
	}
	ui.Row().Key("setting-"+label).Style(style.MinHeight(48), style.Padding(8, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Text(label).Style(style.Width(settingLabel), style.NoShrink(true), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		fn()
	})
}

// settingBlock is a setting whose controls take several lines: its name
// sits level with the first, line high.
func (a *App) settingBlock(label string, line float32, fn func()) {
	if !a.settingShown(label) {
		return
	}
	ui.Row().Key("setting-"+label).Style(style.Padding(8, 0), style.Gap(12), style.Align(style.Start)).Children(func() {
		ui.Row().Style(style.Width(settingLabel), style.Height(line), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		})
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(12), style.Align(style.Start)).Children(fn)
	})
}

// settingsDialog is the sections on the left and the one chosen on the
// right, which scrolls on its own, its bar in a gutter clear of the
// controls.
func (a *App) settingsDialog() {
	ui.DialogBase(bindField(&a.settingsOpen), func(backdrop, panel ui.Element) {
		panel.Key(

			// A key per section, and for the search: each opens at its top.

			"settings-dialog")
		dialogLook(backdrop, panel)

		panel.Style(style.Width(800)).Style(style.Height(600)).Style(style.MaxWidth(style.Percent(92))).Style(style.MaxHeight(style.Percent(90))).Style(style.Overflow(style.Clip)).Label(T("Settings"))
		ui.Row().Key("settings-layout").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Align(style.Stretch)).Children(func() {
			a.settingsNav()
			ui.Column().Key("settings-pane").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				modelSection(func() any { return []any{a.settingsSection, a.settings.query, i18n.Lang()} }, func() {
					found := a.findSettings()

					body := fmt.Sprintf("settings-body-%d", a.settingsSection)
					if found != nil {
						body = "settings-body-found"
					}
					ui.ScrollView().Key(body).Style(style.Grow(1), style.MinHeight(0), style.Padding(16, 32, 16, 28)).Children(func() {
						if found == nil {
							a.settingGroup(a.settingsSection)
							return
						}
						a.foundSettings(found)
					})
				})
				ui.Row().Key("settings-footer").Style(style.NoShrink(true), style.Justify(style.End), style.Padding(8, 28, 20, 28)).Children(func() {
					primaryButton("settings-done", T("Done")).OnClick(modelAction(func() { a.settingsOpen = false }))
				})
			})
		})
	})

}

func (a *App) settingsNav() {
	ui.Column().Key("settings-nav").Style(style.Width(196), style.NoShrink(true), style.Padding(20, 12), style.Gap(2), themeStyle(func() style.Attr { return style.Background(settingsNavGround()) })).Children(func() {
		ui.Text(T("Settings")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textHeading)
		}), style.FontWeight(700), style.Margin(0, 8, 14, 8))
		a.settingsSearchField()
		for i, s := range settingsSections {
			id := settingsSection(i)
			on := func() bool { return id == a.settingsSection && strings.TrimSpace(a.settings.query) == "" }
			e := ui.ButtonBase().Key("section-"+s.icon).Label(T(s.name)).Style(style.Height(heightControl), style.Justify(style.Start), style.Padding(0, 10), style.Gap(10), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), themeStyle(func() style.Attr {
				return style.Background(fillHover.Alpha(0))
			}))
			e.Style(styleWhen(on, func() style.Attr { return style.Of(style.Background(fillSelected), style.TextColor(fg)) }),
				styleWhen(func() bool { return !on() }, func() style.Attr { return style.Hover(style.Background(fillHover), style.TextColor(fg)) }))

			e.Style(fade).Children(func() {
				icon(s.icon).Style(style.Width(15), style.Height(15))
				t := ui.Text(T(s.name)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.SingleLine(true))
				t.Style(styleWhen(on, func() style.Attr { return style.FontWeight(500) }))
			}).OnClick(modelAction(func() { a.settingsSection, a.settings.query = id, "" }))
		}
	})
}

// settingGroup is a section's settings.
func (a *App) settingGroup(s settingsSection) {
	ui.Column().Key(fmt.Sprintf("settings-rows-%d", s)).Children(func() { a.settingRows(&a.settings, s) })
}

// settingsNavGround sets the sections apart from the page by its shade
// alone, with no line between them.
func settingsNavGround() style.Color {
	if dark {
		return gray.step(1)
	}
	return gray.step(2)
}

func (a *App) settingRows(f *settingsForm, section settingsSection) {
	switch section {
	case settingsGeneral:
		a.settingRow(T("Language"), func() {
			names := make([]string, len(i18n.Languages))
			for i, l := range i18n.Languages {
				names[i] = l.Name
			}
			segmented(&f.lang, names...).Label(T("Language")).OnChange(modelAction(func() { a.setLanguage(i18n.Languages[f.lang].Code) }))
		})
		a.settingRow(T("Notifications"), func() {
			ui.Switch(bindField(&f.notify), "").Key("notify").Label(T("Notify me when an agent needs me")).OnChange(modelAction(func() {
				a.state.Quiet = !f.notify
				a.save()
			}))
		})
		a.dataDirectorySetting()
	case settingsAppearance:
		a.settingRow(T("Theme"), func() {
			segmented(&f.theme, T("System"), T("Dark"), T("Light")).Label(T("Theme")).OnChange(modelAction(func() {
				a.state.Theme = themeValues[f.theme]
				a.save()
			}))
		})
		a.settingRow(T("Window backdrop"), func() {
			segmented(&f.backdrop, T("Soft"), T("Frosted"), T("Off")).Label(T("Window backdrop")).OnChange(modelAction(func() {
				a.state.Backdrop = backdropValues[f.backdrop]
				a.save()
			}))
		})
		a.paletteSetting()
		a.settingRow(T("Text size"), func() {
			segmented(&f.textSize, T("Smaller"), T("Small"), T("Default"), T("Large"), T("Larger")).Label(T("Text size")).OnChange(modelAction(func() {
				a.setTextSize(uiTextSizes[f.textSize])
			}))
		})
		a.settingRow(T("Interface font"), func() {
			comboOfSource("ui-font", T("Interface font"), &f.uiFont, func() []string { return fontChoices(f.uiFonts, f.uiFont) }, func(v string) string { return v }, "", func() { a.applyUIFont(f.uiFont) }).Style(style.Grow(1))
		})
		a.settingRow(T("Terminal font"), func() {
			comboOfSource("mono-font", T("Terminal font"), &f.monoFont, func() []string { return fontChoices(f.monoFonts, f.monoFont) }, func(v string) string { return v }, "", func() { a.applyMonoFont(f.monoFont) }).Style(style.Grow(1))
			ui.NumberInput(bindField(&f.font), 10, 24, 1).Key("font-size").Label(T("Terminal font size")).Style(style.Width(110)).OnChange(modelAction(func() { a.applyFont(float32(f.font)) }))
		})
		a.settingRow(T("Letter spacing"), func() {
			ui.NumberInput(bindField(&f.spacing), 80, 130, 5).Key("letter-spacing").Label(T("Letter spacing")).Style(style.Width(110)).OnChange(modelAction(func() {
				a.state.LetterSpacing = float32(f.spacing)
				if f.spacing == 100 {
					a.state.LetterSpacing = 0
				}
				a.applyFont(a.state.FontSize)
			}))
			ui.Text("%").Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		})
	case settingsEditor:
		a.settingRow(T("Open files"), func() {
			segmented(&f.fileOpen, T("In tabs"), T("Over the window")).Label(T("Open files")).OnChange(modelAction(func() {
				a.state.FilePopup = f.fileOpen == 1
				a.save()
			}))
		})
		a.settingRow(T("Auto save"), func() {
			ui.Switch(bindField(&f.autoSave), "").Key("auto-save").Label(T("Auto save")).OnChange(modelAction(func() {
				a.state.AutoSave = f.autoSave
				a.save()
			}))
		})
		a.settingRow(T("Word wrap"), func() {
			ui.Switch(bindField(&f.wordWrap), "").Key("word-wrap").Label(T("Word wrap")).OnChange(modelAction(func() {
				a.state.WordWrap = f.wordWrap
				a.save()
			}))
		})
		a.openerSetting()
	case settingsTerminal:
		modelSection(func() []shellChoice { return slices.Clone(f.shells) }, func() {
			a.settingRow(T("Shell"), func() {
				names := make([]string, len(f.shells))
				for i, s := range f.shells {
					names[i] = s.Name
				}
				dropdown("shell", &f.shell, names).Label("Shell").Style(style.Width(240)).OnChange(modelAction(func() {
					if i := slices.IndexFunc(f.shells, func(s shellChoice) bool { return s.Name == f.shell }); i >= 0 {
						a.state.Shell = f.shells[i].Argv
						a.save()
					}
				}))
			})
		})
		a.coreSettings()
	case settingsAgents:
		a.settingRow(T("Plus button"), func() {
			choices := append([]string{T("Terminal")}, defaultAgents...)
			dropdown("add-action", &f.addAction, choices).Label(T("Plus button")).Style(style.Width(240)).OnChange(modelAction(func() {
				a.state.AddAction = ""
				if slices.Contains(defaultAgents, f.addAction) {
					a.state.AddAction = f.addAction
				}
				a.save()
			}))
		})
		a.agentCommandSettings(f)
	case settingsPhone:
		a.phoneSettings()
	case settingsAbout:
		a.aboutSettings()
	}
}

// setLanguage speaks code from now on. The settings form is made again, as
// it holds words of the language it was made in.
func (a *App) setLanguage(code string) {
	if code == "en" {
		code = ""
	}
	a.state.Language = code
	setUILanguage(code)
	a.save()
	if a.phone.srv != nil {
		a.phone.srv.SetInfo(remote.Info{Name: hostName(), Lang: code})
	}
	a.openSettings()
}

// agentCommandSettings sets the command line each agent starts with, as
// "codex --yolo": its program, then arguments added to every start. Empty
// is the agent's program alone, which the field shows.
func (a *App) agentCommandSettings(f *settingsForm) {
	for _, name := range defaultAgents {
		line := f.commands[name]
		if line == nil {
			continue
		}
		d, _ := findAgentDef(name)
		a.settingRow(name, func() {
			ui.TextInput(bindField(line)).Placeholder(d.Program).Key("command").Label(Tf("%s command", name)).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.Height(heightControl), style.Grow(1)).OnChange(modelAction(func() {
				a.setAgentCommand(name, *line)
			}))
			if found, known := a.agentsFound[name]; known && !found {
				ui.Text(T("Not installed")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(yellow)
				}), style.NoShrink(true))
			}
		})
	}
}

// setAgentCommand keeps the command line an agent starts with; one that
// is the agent's program alone is no setting.
func (a *App) setAgentCommand(name, line string) {
	line = strings.TrimSpace(line)
	if d, ok := findAgentDef(name); ok && line == d.Program {
		line = ""
	}
	if line == "" {
		delete(a.state.AgentCommands, name)
	} else {
		if a.state.AgentCommands == nil {
			a.state.AgentCommands = map[string]string{}
		}
		a.state.AgentCommands[name] = line
	}
	a.save()
	a.scheduleFindAgents()
}

const findAgentsDebounce = 250 * time.Millisecond

func (a *App) scheduleFindAgents() {
	if a.findAgentsTimer != nil {
		a.findAgentsTimer.Reset(findAgentsDebounce)
		return
	}
	a.findAgentsTimer = time.AfterFunc(findAgentsDebounce, func() {
		a.post(func() { a.findAgents() })
	})
}
