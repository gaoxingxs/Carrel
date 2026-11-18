package desktop

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"carrel/internal/hc"
	"github.com/egoist/mygo/ui"
)

// Agent CLIs found here, and herdr-core: what the first screen sets up.

// findAgents looks the agent CLIs up on PATH, off the UI thread: the
// programs their commands in Settings start, else their own.
func (a *App) findAgents() {
	refresh := time.Since(a.pathRefreshed) > 30*time.Second
	if refresh {
		a.pathRefreshed = time.Now()
	}
	programs := map[string]string{}
	for _, name := range defaultAgents {
		programs[name] = a.agentProgram(name)
	}
	go func() {
		if refresh {
			refreshPath()
		}
		found := map[string]bool{}
		for name, program := range programs {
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

// coreInstall is an hc task the person asked for: installing herdr-core,
// updating it, or restarting its server. One that failed keeps its output.
type coreInstall struct {
	// Task says what runs, and Fail what went wrong, in English.
	Task, Fail string
	Running    bool
	Failed     bool
	Output     string
}

// installCore runs the installer the person asked for, then connects.
func (a *App) installCore() {
	argv := a.installerArgv
	if argv == nil {
		argv = coreInstaller()
	}
	a.coreTask("Installing herdr-core…", "Install failed", argv, func() bool { return findHC() != "" })
}

// updateCore brings hc and its server to the latest release.
func (a *App) updateCore() {
	if path := a.coreServer.Path; path != "" {
		a.coreTask("Updating herdr-core…", "Update failed", []string{path, "update"}, nil)
	}
}

// restartCore restarts the core server. That ends the programs in all its
// terminals, so it asks first.
func (a *App) restartCore() {
	path := a.coreServer.Path
	if path == "" {
		return
	}
	a.ask(T("Restart the herdr-core server? The programs in its terminals end."), func() {
		a.coreTask("Restarting the herdr-core server…", "Restart failed", []string{path, "server", "restart"}, nil)
	})
}

// coreTask runs argv off the UI thread, then connects and reads the
// server's state again. ok, if given, says whether it worked besides its
// exit code. Whatever it starts outlives Carrel, as the server must.
func (a *App) coreTask(task, fail string, argv []string, ok func() bool) {
	if a.install.Running {
		return
	}
	a.install = coreInstall{Task: task, Fail: fail, Running: true}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		defer cancel()
		cmd := hc.Command(ctx, argv[0], argv[1:]...)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		worked := err == nil && (ok == nil || ok())
		a.post(func() {
			a.install = coreInstall{Task: task, Fail: fail, Failed: !worked, Output: strings.TrimSpace(out.String())}
			if err != nil && a.install.Output == "" {
				a.install.Output = err.Error()
			}
			if worked {
				a.startCore()
			}
			a.readCoreStatus()
		})
	}()
}

func (a *App) showInstallOutput() {
	a.settingsOpen = false
	a.preview = &preview{Title: T("herdr-core output"), Lines: strings.Split(strings.ReplaceAll(a.install.Output, "\r\n", "\n"), "\n")}
}

// coreServer is where hc is and how its server is, read for Settings.
type coreServer struct {
	hc.ServerStatus
	Path string // "" when herdr-core is not installed
	Err  string // why the status could not be read: no server, mostly
}

// readCoreStatus finds hc and asks it how its server is, off the UI thread.
func (a *App) readCoreStatus() {
	go func() {
		st := coreServer{Path: findHC()}
		if st.Path != "" {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			s, err := hc.ReadServerStatus(ctx, st.Path)
			cancel()
			st.ServerStatus = s
			if err != nil {
				st.Err = err.Error()
			}
		}
		a.post(func() { a.coreServer = st })
	}()
}

// coreSetup is herdr-core's state and what can be done about it.
func (a *App) coreSetup(c *ui.Context) {
	switch {
	case a.install.Running:
		ui.Spinner(c).Size(12, 12)
		ui.Text(c, T(a.install.Task)).FontSize(textBody).TextColor(muted)
	case a.core != nil:
		ui.Box(c).Size(6, 6).Radius(3).Background(green)
		ui.Text(c, "herdr-core "+a.coreVersion).FontSize(textBody)
	case a.coreRunning && a.coreErr != "":
		ui.Text(c, T("herdr-core not connected")).FontSize(textBody).TextColor(yellow).Tooltip(a.coreErr)
	case a.coreRunning:
		ui.Text(c, T("Connecting to herdr-core…")).FontSize(textBody).TextColor(muted)
	default:
		ui.Text(c, T("Local terminals")).FontSize(textBody)
		label := T("Install herdr-core")
		if a.install.Failed {
			ui.Text(c, T(a.install.Fail)).FontSize(textBody).TextColor(red)
			button(c, "install-output", T("Show output")).OnClick(a.showInstallOutput)
			label = T("Retry")
		}
		button(c, "install-core", label).OnClick(a.installCore)
	}
}

// coreSettings are where new terminals run, and herdr-core: its version,
// server and place, and updating or restarting it; else installing it,
// with the command for this system.
func (a *App) coreSettings(c *ui.Context) {
	f := &a.settings
	srv := a.coreServer
	if srv.Path == "" && a.core == nil {
		settingRow(c, T("Terminal backend"), func() { a.coreSetup(c) })
		ui.Row(c.Key("core-install")).Gap(12).Padding(10, 0).BorderWidth(0, 0, 1, 0).BorderColor(border).AlignItems(ui.Start).Children(func() {
			ui.Text(c, T("Install command")).Width(settingLabel).FontSize(textBody).TextColor(muted)
			argv := coreInstaller()
			ui.Text(c, argv[len(argv)-1]).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).Grow(1).MinWidth(0).Selectable()
		})
		return
	}
	settingRow(c, T("Terminal backend"), func() {
		segmented(c.Key("backend"), &f.backend, "herdr-core", T("This app")).Label(T("Where new terminals run")).OnChange(func() {
			a.state.LocalTerminals = f.backend == 1
			a.save()
		})
	})
	ui.Row(c.Key("core-server")).Gap(12).Padding(10, 0).BorderWidth(0, 0, 1, 0).BorderColor(border).AlignItems(ui.Start).Children(func() {
		ui.Text(c, "herdr-core").Width(settingLabel).FontSize(textBody).TextColor(muted).Margin(3, 0, 0, 0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).Height(20).Gap(8).Children(func() {
				switch {
				case a.install.Running:
					ui.Spinner(c).Size(12, 12)
					ui.Text(c, T(a.install.Task)).FontSize(textBody).TextColor(muted)
				case srv.PID != 0:
					ui.Box(c).Size(6, 6).Radius(3).Background(green)
					ui.Text(c, srv.Version).FontSize(textBody)
					ui.Text(c, Tf("%d terminals", srv.Live)+" · "+Tf("up %s", humanDuration(time.Duration(srv.UptimeMs)*time.Millisecond))+" · PID "+strconv.Itoa(srv.PID)).FontSize(textSmall).TextColor(faint).SingleLine()
				default:
					ui.Box(c).Size(6, 6).Radius(3).Background(faint)
					ui.Text(c, T("Not running")).FontSize(textBody).TextColor(muted).Tooltip(srv.Err)
				}
				if a.install.Failed {
					ui.Text(c, T(a.install.Fail)).FontSize(textBody).TextColor(red)
				}
			})
			ui.Text(c, srv.Path).Font(a.monoFont()).FontSize(textMicro).TextColor(faint).SingleLine().Tooltip(srv.Path).Selectable()
			ui.Row(c).Gap(8).Children(func() {
				running := a.install.Running
				button(c, "core-update", T("Update")).Disabled(running).OnClick(a.updateCore)
				button(c, "core-restart", T("Restart server")).Disabled(running).OnClick(a.restartCore)
				button(c, "core-reveal", T("Show in folder")).OnClick(func() { revealFile(srv.Path) })
				if a.install.Failed {
					button(c, "install-output", T("Show output")).OnClick(a.showInstallOutput)
				}
			})
		})
	})
}

// humanDuration is a span of time in its largest unit.
func humanDuration(d time.Duration) string {
	switch {
	case d < time.Hour:
		return Tf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return Tf("%d h", int(d.Hours()))
	}
	return Tf("%d d", int(d.Hours()/24))
}

// setupCard is the first screen's checklist: a project, the agents found,
// and the terminal backend.
func (a *App) setupCard(c *ui.Context) {
	ui.Column(c.Key("setup")).Width(460).Padding(6, 18).Radius(radiusDialog).Background(bgSide).Border(1, border).Children(func() {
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
				ui.Text(c, label).Width(76).FontSize(textBody).TextColor(muted)
				ui.Row(c).Grow(1).Gap(8).Children(fn)
			})
		}
		p := a.state.Project(a.state.ActiveProject)
		step(T("Project"), p != nil, func() {
			if p != nil {
				ui.Text(c, p.Name).FontSize(textBody).SingleLine()
				return
			}
			button(c, "add-first-project", T("Add your first project")).OnClick(func() { a.editProject("") })
		})
		installed := 0
		for _, ok := range a.agentsFound {
			if ok {
				installed++
			}
		}
		step("Agent", installed > 0, func() {
			// An agent installed starts in the project at a click.
			for _, name := range defaultAgents {
				found := a.agentsFound[name]
				label := Tf("Start %s", name)
				if !found {
					label = name + " · " + T("Not installed")
				}
				e := ui.ButtonBase(c.Key(name)).Label(label).Tooltip(label).Size(32, 32).Center().Radius(radiusControl).Background(fillHover.Alpha(0)).Disabled(!found || p == nil)
				if !found {
					e.Opacity(.4)
				} else if e.Hovered() && p != nil {
					e.Background(fillHover)
				}
				e.Transition(fade).Children(func() { agentIcon(c, name, 26) }).OnClick(func() {
					if err := a.startAgent(name, "", "", ""); err != nil {
						a.notify(err.Error())
					}
				})
			}
		})
		step(T("Terminal"), a.core != nil, func() { a.coreSetup(c) })
	})
}
