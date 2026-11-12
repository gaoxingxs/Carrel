package desktop

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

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
	choices := []shellChoice{{Name: "系统默认"}}
	add := func(name string, argv ...string) {
		if path, err := exec.LookPath(argv[0]); err == nil {
			choices = append(choices, shellChoice{name, append([]string{path}, argv[1:]...)})
		}
	}
	if runtime.GOOS == "windows" {
		add("PowerShell 7", "pwsh.exe", "-NoLogo")
		add("Windows PowerShell", "powershell.exe", "-NoLogo")
		add("命令提示符", "cmd.exe")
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
	shells  []shellChoice
	shell   string
	notify  bool
	backend string
	// The installed families, proportional and monospaced, each after
	// the platform's own; uiFont and monoFont are the choices shown.
	uiFonts, monoFonts []string
	uiFont, monoFont   string
}

// defaultFont is how a font setting shows the platform's own.
const defaultFont = "默认"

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
		prop, mono := []string{defaultFont}, []string{defaultFont}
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
	if family == defaultFont {
		family = ""
	}
	a.state.UIFont = family
	a.theme = nil // followTheme makes it again with the font
	a.save()
}

func (a *App) applyMonoFont(family string) {
	if family == defaultFont {
		family = ""
	}
	a.state.TerminalFont = family
	a.applyFont(a.state.FontSize)
}

func (a *App) openSettings() {
	f := settingsForm{theme: max(0, slices.Index(themeValues, a.state.Theme)), font: float64(a.state.FontSize), shells: shellChoices(), notify: !a.state.Quiet,
		uiFont: cmp.Or(a.state.UIFont, defaultFont), monoFont: cmp.Or(a.state.TerminalFont, defaultFont)}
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
}

func (a *App) applyFont(size float32) {
	a.state.FontSize = size
	for _, l := range a.live {
		l.Term.SetFont(terminal.Font{Family: a.monoFont(), Size: size})
	}
	a.save()
}

// fontChoices are the families listed, or while they load the one chosen.
func fontChoices(listed []string, chosen string) []string {
	if len(listed) == 0 {
		return []string{chosen}
	}
	return listed
}

func settingRow(c *ui.Context, label string, fn func()) {
	ui.Row(c).Height(40).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		ui.Text(c, label).Width(88).FontSize(12).TextColor(muted)
		fn()
	})
}

func (a *App) settingsDialog(c *ui.Context) {
	modal(c, "settings-dialog", &a.settingsOpen, 540, func() {
		f := &a.settings
		dialogTitle(c, "设置")
		settingRow(c, "主题", func() {
			ui.Segmented(c.Key("theme"), &f.theme, "跟随系统", "深色", "浅色").Label("主题").OnChange(func() {
				a.state.Theme = themeValues[f.theme]
				a.save()
			})
		})
		settingRow(c, "界面字体", func() {
			ui.Combobox(c.Key("ui-font"), &f.uiFont, fontChoices(f.uiFonts, f.uiFont)).Label("界面字体").Grow(1).OnChange(func() { a.applyUIFont(f.uiFont) })
		})
		settingRow(c, "终端字体", func() {
			ui.Combobox(c.Key("mono-font"), &f.monoFont, fontChoices(f.monoFonts, f.monoFont)).Label("终端字体").Grow(1).OnChange(func() { a.applyMonoFont(f.monoFont) })
			ui.NumberInput(c.Key("font-size"), &f.font, 10, 24, 1).Label("终端字号").Width(110).OnChange(func() { a.applyFont(float32(f.font)) })
		})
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
		settingRow(c, "通知", func() {
			ui.Switch(c.Key("notify"), &f.notify).Label("Agent 需要你时通知").OnChange(func() {
				a.state.Quiet = !f.notify
				a.save()
			})
		})
		settingRow(c, "终端后端", func() { a.backendSetting(c) })
		settingRow(c, "数据", func() {
			ui.Text(c, a.store.Dir).TextColor(faint).FontSize(11).SingleLine().Grow(1).MinWidth(0).Tooltip(a.store.Dir).Selectable()
		})
		ui.Row(c).Justify(ui.End).Margin(6, 0, 0, 0).Children(func() {
			ui.PrimaryButton(c.Key("settings-done"), "完成").Height(32).OnClick(func() { a.settingsOpen = false })
		})
	})
}

func (a *App) backendSetting(c *ui.Context) { a.coreSetup(c) }
