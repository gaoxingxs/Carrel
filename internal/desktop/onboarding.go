package desktop

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Agent CLIs found here, and herdr-core: what the first screen sets up.

var agentPrograms = map[string]string{"Claude Code": "claude", "Codex": "codex", "Gemini CLI": "gemini", "OpenCode": "opencode", "Pi": "pi"}

// findAgents looks the agent CLIs up on PATH, off the UI thread.
func (a *App) findAgents() {
	refresh := time.Since(a.pathRefreshed) > 30*time.Second
	if refresh {
		a.pathRefreshed = time.Now()
	}
	go func() {
		if refresh {
			refreshPath()
		}
		found := map[string]bool{}
		for name, program := range agentPrograms {
			_, err := exec.LookPath(program)
			found[name] = err == nil
		}
		a.post(func() { a.agentsFound = found })
	}()
}

// findHC is herdr-core's hc: on PATH, or where its installer puts it, which
// a process started before the install does not have on its PATH.
func findHC() string {
	if path, err := exec.LookPath("hc"); err == nil {
		return path
	}
	var path string
	if runtime.GOOS == "windows" {
		path = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "herdr-core", "hc.exe")
	} else if home, err := os.UserHomeDir(); err == nil {
		path = filepath.Join(home, ".local", "bin", "hc")
	}
	if info, err := os.Stat(path); path != "" && err == nil && !info.IsDir() {
		return path
	}
	return ""
}

// The official installers, which also update an hc already there.
func coreInstaller() []string {
	if runtime.GOOS == "windows" {
		return []string{"powershell.exe", "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", "irm https://releases.herdr.dev/core/install.ps1 | iex"}
	}
	return []string{"/bin/sh", "-c", "curl -fsSL https://releases.herdr.dev/core/install.sh | sh"}
}

type coreInstall struct {
	Running bool
	Failed  bool
	Output  string
}

// installCore runs the installer the person asked for, then connects.
func (a *App) installCore() {
	if a.install.Running {
		return
	}
	a.install = coreInstall{Running: true}
	argv := a.installerArgv
	if argv == nil {
		argv = coreInstaller()
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		hideConsole(cmd)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		a.post(func() {
			a.install = coreInstall{Failed: err != nil || findHC() == "", Output: strings.TrimSpace(out.String())}
			if err != nil && a.install.Output == "" {
				a.install.Output = err.Error()
			}
			if !a.install.Failed {
				a.startCore()
			}
		})
	}()
}

func (a *App) showInstallOutput() {
	a.preview = &preview{Title: "herdr-core 安装输出", Lines: strings.Split(strings.ReplaceAll(a.install.Output, "\r\n", "\n"), "\n")}
}

// coreSetup is herdr-core's state and what can be done about it.
func (a *App) coreSetup(c *ui.Context) {
	switch {
	case a.core != nil:
		ui.Box(c).Size(6, 6).Radius(3).Background(green)
		ui.Text(c, "herdr-core "+a.coreVersion).FontSize(12)
	case a.coreRunning && a.coreErr != "":
		ui.Text(c, "herdr-core 未连接").FontSize(12).TextColor(yellow).Tooltip(a.coreErr)
	case a.coreRunning:
		ui.Text(c, "正在连接 herdr-core…").FontSize(12).TextColor(muted)
	case a.install.Running:
		ui.Text(c, "正在安装 herdr-core…").FontSize(12).TextColor(muted)
	default:
		ui.Text(c, "本地终端").FontSize(12)
		label := "安装 herdr-core"
		if a.install.Failed {
			ui.Text(c, "安装失败").FontSize(12).TextColor(red)
			button(c, "install-output", "查看输出").OnClick(a.showInstallOutput)
			label = "重试"
		}
		button(c, "install-core", label).OnClick(a.installCore)
	}
}

// setupCard is the first screen's checklist: a project, the agents found,
// and the terminal backend.
func (a *App) setupCard(c *ui.Context) {
	ui.Column(c.Key("setup")).Width(460).Padding(6, 18).Radius(12).Background(bgSide).Border(1, border).Children(func() {
		first := true
		step := func(label string, done bool, fn func()) {
			row := ui.Row(c).Height(48).Gap(12)
			if !first {
				row.BorderWidth(1, 0, 0, 0).BorderColor(border)
			}
			first = false
			row.Children(func() {
				mark := ui.Box(c).Size(18, 18).Radius(9).Center().Shrink(0)
				if done {
					mark.Background(green.Alpha(.16)).Children(func() { icon(c, "check").Size(11, 11).TextColor(green) })
				} else {
					mark.Border(1.5, faint)
				}
				ui.Text(c, label).Width(76).FontSize(12).TextColor(muted)
				ui.Row(c).Grow(1).Gap(8).Children(fn)
			})
		}
		p := a.state.Project(a.state.ActiveProject)
		step("项目", p != nil, func() {
			if p != nil {
				ui.Text(c, p.Name).FontSize(12).SingleLine()
				return
			}
			button(c, "add-first-project", "添加第一个项目").OnClick(func() { a.editProject("") })
		})
		installed := 0
		for _, ok := range a.agentsFound {
			if ok {
				installed++
			}
		}
		step("Agent", installed > 0, func() {
			for _, name := range agentNames[1:5] {
				label, opacity := name, float32(1)
				if !a.agentsFound[name] {
					label, opacity = name+" · 未安装", .4
				}
				ui.Row(c.Key(name)).Label(label).Tooltip(label).Opacity(opacity).Children(func() { agentIcon(c, name, 26) })
			}
		})
		step("终端", a.core != nil, func() { a.coreSetup(c) })
	})
}
