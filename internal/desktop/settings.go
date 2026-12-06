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
	theme int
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
	phoneAddress, phoneTunnel                        string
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
	f := settingsForm{theme: max(0, slices.Index(themeValues, a.state.Theme)), font: float64(a.state.FontSize), spacing: a.letterSpacing(), notify: !a.state.Quiet,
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
func (a *App) settingRow(c *ui.Context, label string, fn func()) {
	if !a.settingShown(label) {
		return
	}
	ui.Row(c.Key("setting-"+label)).MinHeight(48).Padding(8, 0).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(settingLabel).Shrink(0).FontSize(textBody).TextColor(muted)
		fn()
	})
}

// settingBlock is a setting whose controls take several lines: its name
// sits level with the first, line high.
func (a *App) settingBlock(c *ui.Context, label string, line float32, fn func()) {
	if !a.settingShown(label) {
		return
	}
	ui.Row(c.Key("setting-"+label)).Padding(8, 0).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Width(settingLabel).Height(line).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(textBody).TextColor(muted)
		})
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Start).Children(fn)
	})
}

// settingsDialog is the sections on the left and the one chosen on the
// right, which scrolls on its own, its bar in a gutter clear of the
// controls.
func (a *App) settingsDialog(c *ui.Context) {
	ui.DialogBase(c.Key("settings-dialog"), &a.settingsOpen, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(800).Height(600).MaxWidthPercent(92).MaxHeightPercent(90).Clip().Label(T("Settings"))
		ui.Row(c.Key("settings-layout")).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
			a.settingsNav(c)
			ui.Column(c.Key("settings-pane")).Grow(1).MinWidth(0).Children(func() {
				found := a.findSettings()
				// A key per section, and for the search: each opens at its top.
				body := fmt.Sprintf("settings-body-%d", a.settingsSection)
				if found != nil {
					body = "settings-body-found"
				}
				ui.Scroll(c.Key(body)).Grow(1).MinHeight(0).Padding(16, 32, 16, 28).Children(func() {
					if found == nil {
						a.settingGroup(c, a.settingsSection)
						return
					}
					a.foundSettings(c, found)
				})
				ui.Row(c.Key("settings-footer")).Shrink(0).Justify(ui.End).Padding(8, 28, 20, 28).Children(func() {
					primaryButton(c, "settings-done", T("Done")).OnClick(func() { a.settingsOpen = false })
				})
			})
		})
	})
}

func (a *App) settingsNav(c *ui.Context) {
	ui.Column(c.Key("settings-nav")).Width(196).Shrink(0).Padding(20, 12).Gap(2).Background(settingsNavGround()).Children(func() {
		ui.Text(c, T("Settings")).FontSize(textHeading).FontWeight(700).Margin(0, 8, 14, 8)
		a.settingsSearchField(c)
		searching := strings.TrimSpace(a.settings.query) != ""
		for i, s := range settingsSections {
			id := settingsSection(i)
			on := id == a.settingsSection && !searching
			e := ui.ButtonBase(c.Key("section-"+s.icon)).Label(T(s.name)).Height(heightControl).Justify(ui.Start).Padding(0, 10).Gap(10).Radius(radiusControl).TextColor(muted).Background(fillHover.Alpha(0))
			switch {
			case on:
				e.Background(fillSelected).TextColor(fg)
			case e.Hovered():
				e.Background(fillHover).TextColor(fg)
			}
			e.Transition(fade).Children(func() {
				icon(c, s.icon).Size(15, 15)
				t := ui.Text(c, T(s.name)).FontSize(textBody).SingleLine()
				if on {
					t.FontWeight(500)
				}
			}).OnClick(func() { a.settingsSection, a.settings.query = id, "" })
		}
	})
}

// settingGroup is a section's settings.
func (a *App) settingGroup(c *ui.Context, s settingsSection) {
	ui.Column(c.Key(fmt.Sprintf("settings-rows-%d", s))).Children(func() { a.settingRows(c, &a.settings, s) })
}

// settingsNavGround sets the sections apart from the page by its shade
// alone, with no line between them.
func settingsNavGround() ui.Color {
	if dark {
		return gray.step(1)
	}
	return gray.step(2)
}

func (a *App) settingRows(c *ui.Context, f *settingsForm, section settingsSection) {
	switch section {
	case settingsGeneral:
		a.settingRow(c, T("Language"), func() {
			names := make([]string, len(i18n.Languages))
			for i, l := range i18n.Languages {
				names[i] = l.Name
			}
			segmented(c.Key("language"), &f.lang, names...).Label(T("Language")).OnChange(func() { a.setLanguage(i18n.Languages[f.lang].Code) })
		})
		a.settingRow(c, T("Notifications"), func() {
			ui.Switch(c.Key("notify"), &f.notify).Label(T("Notify me when an agent needs me")).OnChange(func() {
				a.state.Quiet = !f.notify
				a.save()
			})
		})
		a.dataDirectorySetting(c)
	case settingsAppearance:
		a.settingRow(c, T("Theme"), func() {
			segmented(c.Key("theme"), &f.theme, T("System"), T("Dark"), T("Light")).Label(T("Theme")).OnChange(func() {
				a.state.Theme = themeValues[f.theme]
				a.save()
			})
		})
		a.paletteSetting(c)
		a.settingRow(c, T("Text size"), func() {
			segmented(c.Key("text-size"), &f.textSize, T("Smaller"), T("Small"), T("Default"), T("Large"), T("Larger")).Label(T("Text size")).OnChange(func() {
				a.setTextSize(uiTextSizes[f.textSize])
			})
		})
		a.settingRow(c, T("Interface font"), func() {
			combo(c, "ui-font", T("Interface font"), &f.uiFont, fontChoices(f.uiFonts, f.uiFont), func() { a.applyUIFont(f.uiFont) }).Grow(1)
		})
		a.settingRow(c, T("Terminal font"), func() {
			combo(c, "mono-font", T("Terminal font"), &f.monoFont, fontChoices(f.monoFonts, f.monoFont), func() { a.applyMonoFont(f.monoFont) }).Grow(1)
			ui.NumberInput(c.Key("font-size"), &f.font, 10, 24, 1).Label(T("Terminal font size")).Width(110).OnChange(func() { a.applyFont(float32(f.font)) })
		})
		a.settingRow(c, T("Letter spacing"), func() {
			ui.NumberInput(c.Key("letter-spacing"), &f.spacing, 80, 130, 5).Label(T("Letter spacing")).Width(110).OnChange(func() {
				a.state.LetterSpacing = float32(f.spacing)
				if f.spacing == 100 {
					a.state.LetterSpacing = 0
				}
				a.applyFont(a.state.FontSize)
			})
			ui.Text(c, "%").FontSize(textBody).TextColor(muted)
		})
	case settingsEditor:
		a.settingRow(c, T("Open files"), func() {
			segmented(c.Key("file-open"), &f.fileOpen, T("In tabs"), T("Over the window")).Label(T("Open files")).OnChange(func() {
				a.state.FilePopup = f.fileOpen == 1
				a.save()
			})
		})
		a.settingRow(c, T("Auto save"), func() {
			ui.Switch(c.Key("auto-save"), &f.autoSave).Label(T("Auto save")).OnChange(func() {
				a.state.AutoSave = f.autoSave
				a.save()
			})
		})
		a.settingRow(c, T("Word wrap"), func() {
			ui.Switch(c.Key("word-wrap"), &f.wordWrap).Label(T("Word wrap")).OnChange(func() {
				a.state.WordWrap = f.wordWrap
				a.save()
			})
		})
		a.openerSetting(c)
	case settingsTerminal:
		a.settingRow(c, T("Shell"), func() {
			names := make([]string, len(f.shells))
			for i, s := range f.shells {
				names[i] = s.Name
			}
			dropdown(c, "shell", &f.shell, names).Label("Shell").Width(240).OnChange(func() {
				if i := slices.IndexFunc(f.shells, func(s shellChoice) bool { return s.Name == f.shell }); i >= 0 {
					a.state.Shell = f.shells[i].Argv
					a.save()
				}
			})
		})
		a.coreSettings(c)
	case settingsAgents:
		a.settingRow(c, T("Plus button"), func() {
			choices := append([]string{T("Terminal")}, defaultAgents...)
			dropdown(c, "add-action", &f.addAction, choices).Label(T("Plus button")).Width(240).OnChange(func() {
				a.state.AddAction = ""
				if slices.Contains(defaultAgents, f.addAction) {
					a.state.AddAction = f.addAction
				}
				a.save()
			})
		})
		a.agentCommandSettings(c, f)
	case settingsPhone:
		a.phoneSettings(c)
	case settingsAbout:
		a.aboutSettings(c)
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
func (a *App) agentCommandSettings(c *ui.Context, f *settingsForm) {
	for _, name := range defaultAgents {
		line := f.commands[name]
		if line == nil {
			continue
		}
		d, _ := findAgentDef(name)
		a.settingRow(c, name, func() {
			ui.TextInput(c.Key("command"), line).Label(Tf("%s command", name)).Placeholder(d.Program).Font(a.monoFont()).FontSize(textBody).Height(heightControl).Grow(1).OnChange(func() {
				a.setAgentCommand(name, *line)
			})
			if found, known := a.agentsFound[name]; known && !found {
				ui.Text(c, T("Not installed")).FontSize(textSmall).TextColor(yellow).Shrink(0)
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
