package desktop

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"agentdesk/internal/i18n"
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
	theme   int
	font    float64
	spacing float64 // letter spacing, in percent
	shells  []shellChoice
	shell   string
	notify  bool
	backend int // 0 herdr-core, 1 this app
	// The installed families, proportional and monospaced, each after
	// the platform's own; uiFont and monoFont are the choices shown.
	uiFonts, monoFonts []string
	uiFont, monoFont   string
	// fileOpen is 0 for tabs, 1 for the popup.
	fileOpen           int
	autoSave, wordWrap bool
	lang               int // in i18n.Languages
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

func (a *App) applyMonoFont(family string) {
	if family == defaultFont() {
		family = ""
	}
	a.state.TerminalFont = family
	a.applyFont(a.state.FontSize)
}

func (a *App) openSettings() {
	f := settingsForm{theme: max(0, slices.Index(themeValues, a.state.Theme)), font: float64(a.state.FontSize), spacing: a.letterSpacing(), shells: shellChoices(), notify: !a.state.Quiet,
		uiFont: cmp.Or(a.state.UIFont, defaultFont()), monoFont: cmp.Or(a.state.TerminalFont, defaultFont()),
		autoSave: a.state.AutoSave, wordWrap: a.state.WordWrap}
	if a.state.FilePopup {
		f.fileOpen = 1
	}
	if a.state.LocalTerminals {
		f.backend = 1
	}
	f.lang = max(0, slices.IndexFunc(i18n.Languages, func(l i18n.Language) bool { return l.Code == i18n.Lang() }))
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
	a.settings = f
	a.settingsOpen = true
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
const settingLabel = 112

func settingRow(c *ui.Context, label string, fn func()) {
	ui.Row(c).Height(40).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		ui.Text(c, label).Width(settingLabel).FontSize(12).TextColor(muted)
		fn()
	})
}

func (a *App) settingsDialog(c *ui.Context) {
	modal(c, "settings-dialog", &a.settingsOpen, 560, func() {
		f := &a.settings
		dialogTitle(c, T("Settings"))
		// The settings scroll in a window too low for them; Done stays.
		ui.Scroll(c.Key("settings-body")).Grow(1).MinHeight(0).Margin(0, -8, 0, 0).Padding(0, 8, 0, 0).Children(func() {
			a.settingRows(c, f)
		})
		ui.Row(c).Justify(ui.End).Margin(6, 0, 0, 0).Shrink(0).Children(func() {
			ui.PrimaryButton(c.Key("settings-done"), T("Done")).Height(32).OnClick(func() { a.settingsOpen = false })
		})
	})
}

func (a *App) settingRows(c *ui.Context, f *settingsForm) {
	ui.Column(c).Gap(14).Children(func() {
		settingRow(c, T("Language"), func() {
			names := make([]string, len(i18n.Languages))
			for i, l := range i18n.Languages {
				names[i] = l.Name
			}
			ui.Segmented(c.Key("language"), &f.lang, names...).Label(T("Language")).OnChange(func() { a.setLanguage(i18n.Languages[f.lang].Code) })
		})
		settingRow(c, T("Theme"), func() {
			ui.Segmented(c.Key("theme"), &f.theme, T("System"), T("Dark"), T("Light")).Label(T("Theme")).OnChange(func() {
				a.state.Theme = themeValues[f.theme]
				a.save()
			})
		})
		settingRow(c, T("Interface font"), func() {
			ui.Combobox(c.Key("ui-font"), &f.uiFont, fontChoices(f.uiFonts, f.uiFont)).Label(T("Interface font")).Grow(1).OnChange(func() { a.applyUIFont(f.uiFont) })
		})
		settingRow(c, T("Terminal font"), func() {
			ui.Combobox(c.Key("mono-font"), &f.monoFont, fontChoices(f.monoFonts, f.monoFont)).Label(T("Terminal font")).Grow(1).OnChange(func() { a.applyMonoFont(f.monoFont) })
			ui.NumberInput(c.Key("font-size"), &f.font, 10, 24, 1).Label(T("Terminal font size")).Width(110).OnChange(func() { a.applyFont(float32(f.font)) })
		})
		settingRow(c, T("Letter spacing"), func() {
			ui.NumberInput(c.Key("letter-spacing"), &f.spacing, 80, 130, 5).Label(T("Letter spacing")).Width(110).OnChange(func() {
				a.state.LetterSpacing = float32(f.spacing)
				if f.spacing == 100 {
					a.state.LetterSpacing = 0
				}
				a.applyFont(a.state.FontSize)
			})
			ui.Text(c, "%").FontSize(12).TextColor(muted)
		})
		settingRow(c, T("Open files"), func() {
			ui.Segmented(c.Key("file-open"), &f.fileOpen, T("In tabs"), T("Over the window")).Label(T("Open files")).OnChange(func() {
				a.state.FilePopup = f.fileOpen == 1
				a.save()
			})
		})
		settingRow(c, T("Editor"), func() {
			ui.Checkbox(c.Key("auto-save"), &f.autoSave, T("Auto save")).FontSize(12).OnChange(func() {
				a.state.AutoSave = f.autoSave
				a.save()
			})
			ui.Checkbox(c.Key("word-wrap"), &f.wordWrap, T("Word wrap")).FontSize(12).OnChange(func() {
				a.state.WordWrap = f.wordWrap
				a.save()
			})
		})
		a.openerSetting(c)
		settingRow(c, "Shell", func() {
			names := make([]string, len(f.shells))
			for i, s := range f.shells {
				names[i] = s.Name
			}
			ui.Select(c.Key("shell"), &f.shell, names).Label("Shell").Width(240).OnChange(func() {
				if i := slices.IndexFunc(f.shells, func(s shellChoice) bool { return s.Name == f.shell }); i >= 0 {
					a.state.Shell = f.shells[i].Argv
					a.save()
				}
			})
		})
		settingRow(c, T("Notifications"), func() {
			ui.Switch(c.Key("notify"), &f.notify).Label(T("Notify me when an agent needs me")).OnChange(func() {
				a.state.Quiet = !f.notify
				a.save()
			})
		})
		a.coreSettings(c)
		settingRow(c, T("Data"), func() {
			ui.Text(c, a.store.Dir).TextColor(faint).FontSize(11).SingleLine().Grow(1).MinWidth(0).Tooltip(a.store.Dir).Selectable()
		})
	})
}

// setLanguage speaks code from now on. The settings form is made again, as
// it holds words of the language it was made in.
func (a *App) setLanguage(code string) {
	if code == "en" {
		code = ""
	}
	a.state.Language = code
	i18n.Set(code)
	a.save()
	a.openSettings()
}
