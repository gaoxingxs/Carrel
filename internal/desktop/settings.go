package desktop

import (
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
}

func (a *App) openSettings() {
	f := settingsForm{theme: max(0, slices.Index(themeValues, a.state.Theme)), font: float64(a.state.FontSize), shells: shellChoices(), notify: !a.state.Quiet}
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
}

func (a *App) applyFont(size float32) {
	a.state.FontSize = size
	for _, l := range a.live {
		l.Term.SetFont(terminal.Font{Family: terminalFont, Size: size})
	}
	a.save()
}

func settingRow(c *ui.Context, label string, fn func()) {
	ui.Row(c).Height(38).Gap(12).Children(func() {
		ui.Text(c, label).Width(96).FontSize(12).TextColor(muted)
		fn()
	})
}

func (a *App) settingsDialog(c *ui.Context) {
	modal(c, "settings-dialog", &a.settingsOpen, 540, func() {
		f := &a.settings
		ui.Text(c, "设置").FontSize(20).Bold().Margin(0, 0, 6, 0)
		settingRow(c, "主题", func() {
			ui.Segmented(c.Key("theme"), &f.theme, "跟随系统", "深色", "浅色").Label("主题").OnChange(func() {
				a.state.Theme = themeValues[f.theme]
				a.save()
			})
		})
		settingRow(c, "终端字号", func() {
			ui.NumberInput(c.Key("font-size"), &f.font, 10, 24, 1).Label("终端字号").Width(130).OnChange(func() { a.applyFont(float32(f.font)) })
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
		ui.Text(c, a.store.Dir).TextColor(muted).FontSize(11).Selectable().Margin(8, 0, 0, 0)
		ui.Row(c).Justify(ui.End).Children(func() {
			ui.PrimaryButton(c.Key("settings-done"), "完成").Height(34).OnClick(func() { a.settingsOpen = false })
		})
	})
}

func (a *App) backendSetting(c *ui.Context) {
	if a.core != nil {
		ui.Box(c).Size(6, 6).Radius(3).Background(green)
		ui.Text(c, "herdr-core "+a.coreVersion).FontSize(12)
		return
	}
	ui.Text(c, "本地终端").FontSize(12)
}
