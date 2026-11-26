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
	"carrel/internal/workspace"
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
		briefAllowed := !codexHasInstructions()
		a.post(func() { a.agentsFound, a.codexBriefAllowed = found, briefAllowed })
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
		spinner(c, 12)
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
		a.settingRow(c, T("Terminal backend"), func() { a.coreSetup(c) })
		a.settingBlock(c, T("Install command"), 20, func() {
			argv := coreInstaller()
			ui.Text(c, argv[len(argv)-1]).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).Grow(1).MinWidth(0).Selectable()
		})
		return
	}
	a.settingRow(c, T("Terminal backend"), func() {
		segmented(c.Key("backend"), &f.backend, "herdr-core", T("This app")).Label(T("Where new terminals run")).OnChange(func() {
			a.state.LocalTerminals = f.backend == 1
			a.save()
		})
	})
	a.settingBlock(c, "herdr-core", 20, func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
			ui.Row(c).Height(20).Gap(8).Children(func() {
				switch {
				case a.install.Running:
					spinner(c, 12)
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

// addProjectChoice is the project picker's last choice: adding one.
const addProjectChoice = "+add-project"

// launcher is what the first screen starts things with: the project they
// start in, picked at its head, then a terminal and each agent, a click
// away; the agents not installed last, unusable. Without herdr-core, its
// foot says where terminals run and installs it.
func (a *App) launcher(c *ui.Context) {
	p := a.state.Project(a.state.ActiveProject)
	ui.Column(c.Key("launcher")).FillWidth().MaxWidth(440).Padding(6).Gap(2).Radius(radiusDialog).Background(bgSide).Border(1, border).Children(func() {
		if p == nil {
			ui.Column(c).FillWidth().Padding(18, 0).Center().Children(func() {
				primaryButton(c, "add-first-project", T("Add your first project")).OnClick(func() { a.editProject("") })
			})
		} else {
			a.launchProject(c, p)
			ui.Box(c).Height(1).FillWidth().Background(border).Margin(4, 6)
			a.launchRow(c, "", T("New terminal"), true, shortcut("T"))
			var missing []string
			for _, name := range defaultAgents {
				if found, known := a.agentsFound[name]; known && !found {
					missing = append(missing, name)
					continue
				}
				a.launchRow(c, name, name, true, "")
			}
			for _, name := range missing {
				a.launchRow(c, name, name, false, T("Not installed"))
			}
		}
		if a.core == nil {
			ui.Row(c.Key("core")).FillWidth().Height(44).Padding(0, 10).Gap(8).Margin(4, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(border).Children(func() {
				a.coreSetup(c)
			})
		}
	})
}

// launchProject picks the project the launcher starts in: its name, large,
// over the projects to choose from and adding one. Choosing keeps the
// first screen, now in that project.
func (a *App) launchProject(c *ui.Context, p *workspace.Project) {
	if a.launchBase != a.state.ActiveProject {
		a.launchPick, a.launchBase = a.state.ActiveProject, a.state.ActiveProject
	}
	ids := make([]string, 0, len(a.state.Projects)+1)
	for _, q := range a.state.Projects {
		ids = append(ids, q.ID)
	}
	ids = append(ids, addProjectChoice)
	name := func(id string) string {
		if id == addProjectChoice {
			return T("Add project") + "…"
		}
		if q := a.state.Project(id); q != nil {
			return q.Name
		}
		return id
	}
	sel := ui.SelectBase(c.Key("launch-project"), &a.launchPick)
	trigger := sel.Trigger.Label(T("Project")).Height(44).FillWidth().Padding(0, 10).Gap(10).Radius(radiusControl).Background(fillHover.Alpha(0)).TextColor(fg)
	switch {
	case sel.Open():
		trigger.Background(fillPressed)
	case trigger.Hovered():
		trigger.Background(fillHover)
	}
	trigger.Transition(fade).Children(func() {
		icon(c, "folder").Size(16, 16).TextColor(muted)
		ui.Text(c, p.Name).FontSize(textTitle).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
		icon(c, "down").Size(14, 14).TextColor(muted)
	})
	selectOptions(c, sel, a.launchBase, ids, name)
	if pick := a.launchPick; pick != a.launchBase {
		a.launchPick = a.launchBase
		if pick == addProjectChoice {
			a.editProject("")
			return
		}
		a.selectProject(pick)
		// The person chose where to start, not to leave this screen.
		a.state.ActiveSession = ""
		a.launchPick, a.launchBase = a.state.ActiveProject, a.state.ActiveProject
	}
}

// launchRow starts a terminal ("") or an agent in the project in front:
// its mark, its name, and its shortcut or why it cannot.
func (a *App) launchRow(c *ui.Context, agent, label string, usable bool, trailing string) {
	name := label
	switch {
	case !usable:
		name = label + " · " + trailing
	case agent != "":
		name = Tf("Start %s", label)
	}
	e := ui.ButtonBase(c.Key("launch-"+label)).Label(name).Height(36).FillWidth().Padding(0, 10).Gap(10).Radius(radiusControl).
		Background(fillHover.Alpha(0)).Disabled(!usable)
	switch {
	case !usable:
	case e.Pressed():
		e.Background(fillPressed)
	case e.Hovered():
		e.Background(fillHover)
	}
	e.Transition(fade).Children(func() {
		ui.Box(c).Shrink(0).Opacity(map[bool]float32{true: 1, false: .4}[usable]).Children(func() { agentIcon(c, agent, 22) })
		t := ui.Text(c, label).FontSize(textLabel).SingleLine().Grow(1).MinWidth(0)
		if !usable {
			t.TextColor(faint)
		}
		switch {
		case trailing == "":
		case usable:
			kbd(c, trailing)
		default:
			ui.Text(c, trailing).FontSize(textSmall).TextColor(faint).SingleLine().Shrink(0)
		}
	}).OnClick(func() { a.startHere(agent) })
}
