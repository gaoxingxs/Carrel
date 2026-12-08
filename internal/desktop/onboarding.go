package desktop

import (
	"bytes"
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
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
func (a *App) coreSetup() {
	modelSection(func() any { return []any{a.install, a.core != nil, a.coreVersion, a.coreRunning, a.coreErr} }, func() {
		switch {
		case a.install.Running:
			spinner(12)
			ui.Text(modelValue(func() string {
				return T(a.install.Task)
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		case a.core != nil:
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), themeStyle(func() style.Attr {
				return style.Background(green)
			}))
			ui.Text(modelValue(func() string {
				return "herdr-core " + a.coreVersion
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}))
		case a.coreRunning && a.coreErr != "":
			ui.Text(T("herdr-core not connected")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(yellow)
			})).Tooltip(modelValue(func() string {
				return a.coreErr
			}))
		case a.coreRunning:
			ui.Text(T("Connecting to herdr-core…")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		default:
			ui.Text(T("Local terminals")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}))
			label := T("Install herdr-core")
			if a.install.Failed {
				ui.Text(modelValue(func() string {
					return T(a.install.Fail)
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}))
				button("install-output", T("Show output")).OnClick(modelAction(a.showInstallOutput))
				label = T("Retry")
			}
			button("install-core", label).OnClick(modelAction(a.installCore))
		}
	})
}

// coreSettings are where new terminals run, and herdr-core: its version,
// server and place, and updating or restarting it; else installing it,
// with the command for this system.
func (a *App) coreSettings() {
	modelSection(func() any { return []any{a.coreServer, a.core != nil, a.install.Running, a.install.Failed} }, a.coreSettingsContent)
}

func (a *App) coreSettingsContent() {
	f := &a.settings
	srv := a.coreServer
	if srv.Path == "" && a.core == nil {
		a.settingRow(T("Terminal backend"), func() { a.coreSetup() })
		a.settingBlock(T("Install command"), 20, func() {
			argv := coreInstaller()
			ui.Text(argv[len(argv)-1]).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.Grow(1), style.MinWidth(0)).Selectable()
		})
		return
	}
	a.settingRow(T("Terminal backend"), func() {
		segmented(&f.backend, "herdr-core", T("This app")).Label(T("Where new terminals run")).OnChange(modelAction(func() {
			a.state.LocalTerminals = f.backend == 1
			a.save()
		}))
	})
	a.settingBlock("herdr-core", 20, func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Height(20), style.Gap(8)).Children(func() {
				switch {
				case a.install.Running:
					spinner(12)
					ui.Text(modelValue(func() string {
						return T(a.install.Task)
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
				case srv.PID != 0:
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), themeStyle(func() style.Attr {
						return style.Background(green)
					}))
					ui.Text(srv.Version).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}))
					ui.Text(Tf("%d terminals", srv.Live)+" · "+Tf("up %s", humanDuration(time.Duration(srv.UptimeMs)*time.Millisecond))+" · PID "+strconv.Itoa(srv.PID)).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true))
				default:
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), themeStyle(func() style.Attr {
						return style.Background(faint)
					}))
					ui.Text(T("Not running")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					})).Tooltip(srv.Err)
				}
				modelShow(
					func() bool {
						return a.install.Failed
					}, func() {
						ui.Text(modelValue(func() string {
							return T(a.install.Fail)
						})).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), themeStyle(func() style.Attr {
							return style.TextColor(red)
						}))
					})
			})
			ui.Text(srv.Path).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.SingleLine(true)).Tooltip(srv.Path).Selectable()
			ui.Row().Style(style.Gap(8)).Children(func() {
				running := a.install.Running
				button("core-update", T("Update")).Disabled(running).OnClick(modelAction(a.updateCore))
				button("core-restart", T("Restart server")).Disabled(running).OnClick(modelAction(a.restartCore))
				button("core-reveal", T("Show in folder")).OnClick(modelAction(func() { revealFile(srv.Path) }))
				modelShow(func() bool {
					return a.install.Failed
				}, func() {
					button("install-output", T("Show output")).OnClick(modelAction(a.showInstallOutput))
				})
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
func (a *App) launcher() {
	modelSection(func() any {
		return []any{a.state.ActiveProject, slices.Clone(a.state.Projects), maps.Clone(a.agentsFound), a.core != nil}
	}, func() {
		p := a.state.Project(a.state.ActiveProject)
		ui.Column().Key("launcher").Style(style.Width(style.Fill), style.MaxWidth(440), style.Padding(6), style.Gap(2), style.Radius(radiusDialog), themeStyle(func() style.Attr {
			return style.Background(bgSide)
		}), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(border)
		})).Children(func() {
			if p == nil {
				ui.Column().Style(style.Width(style.Fill), style.Padding(18, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					primaryButton("add-first-project", T("Add your first project")).OnClick(modelAction(func() { a.editProject("") }))
				})
			} else {
				a.launchProject(p)
				ui.Box().Style(style.Height(1), style.Width(style.Fill), themeStyle(func() style.Attr {
					return style.Background(border)
				}), style.Margin(4, 6))
				a.launchRow("", T("New terminal"), true, shortcut("T"))
				var missing []string
				for _, name := range defaultAgents {
					if found, known := a.agentsFound[name]; known && !found {
						missing = append(missing, name)
						continue
					}
					a.launchRow(name, name, true, "")
				}
				for _, name := range missing {
					a.launchRow(name, name, false, T("Not installed"))
				}
			}
			modelShow(
				func() bool {
					return a.core == nil
				}, func() {
					ui.Row().Key("core").Style(style.Width(style.Fill), style.Height(44), style.Padding(0, 10), style.Gap(8), style.Margin(4, 0, 0, 0), themeStyle(func() style.Attr {
						return style.BorderColor(border)
					}), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						a.coreSetup()
					})
				})
		})
	})
}

// launchProject picks the project the launcher starts in: its name, large,
// over the projects to choose from and adding one. Choosing keeps the
// first screen, now in that project.
func (a *App) launchProject(p *workspace.Project) {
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
	sel := ui.SelectBase(bindField(&a.launchPick))
	sel.Trigger.Key("launch-project")
	trigger := sel.Trigger.Label(T("Project")).Style(style.Height(44)).Style(style.Width(style.Fill)).Style(style.Padding(0, 10)).Style(style.Gap(10)).Style(style.Radius(radiusControl)).Style(themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	})).Style(themeStyle(func() style.Attr {
		return style.TextColor(fg)
	}))
	switch {
	case sel.Open():
		trigger.Style(themeStyle(func() style.Attr {
			return style.Background(fillPressed)
		}))
	default:

		trigger.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}
	trigger.Style(fade).Children(func() {
		icon("folder").Style(style.Width(16), style.Height(16), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Text(modelValue(func() string {
			return p.Name
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textTitle)
		}), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		icon("down").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	selectOptions(sel, a.launchBase, ids, name)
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
func (a *App) launchRow(agent, label string, usable bool, trailing string) {
	name := label
	switch {
	case !usable:
		name = label + " · " + trailing
	case agent != "":
		name = Tf("Start %s", label)
	}
	e := ui.ButtonBase().Key("launch-"+label).Label(name).Style(style.Height(36), style.Width(style.Fill), style.Padding(0, 10), style.Gap(10), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	})).Disabled(!usable)
	switch {
	case !usable:
	default:

		e.Style(themeStyle(func() style.Attr {
			return style.Pressed(style.Background(fillPressed))
		}))

		e.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}
	e.Style(fade).Children(func() {
		ui.Box().Style(style.NoShrink(true), style.Opacity(map[bool]float32{true: 1, false: .4}[usable])).Children(func() { agentIcon(agent, 22) })
		t := ui.Text(label).Style(themeStyle(func() style.Attr {
			return style.FontSize(textLabel)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if !usable {
			t.Style(themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
		}
		switch {
		case trailing == "":
		case usable:
			kbd(trailing)
		default:
			ui.Text(trailing).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.SingleLine(true), style.NoShrink(true))
		}
	}).OnClick(modelAction(func() { a.startHere(agent) }))
}
