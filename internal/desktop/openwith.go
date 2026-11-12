package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"agentdesk/internal/procjob"
	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// An opener is an app the project opens in from the title bar: a file
// manager, an editor, a terminal.
type opener struct {
	ID, Name, Icon string
	// Argv is the program and the arguments before the folders; nil when
	// the app is not installed.
	Argv []string
	// One takes the main folder alone; editors take every folder.
	One bool
	// Console marks a launcher script, run without a window of its own.
	Console bool
}

// defaultOpeners are those shown before any are chosen.
var defaultOpeners = []string{"files", "vscode"}

// knownOpeners are the openers of this platform, found or not.
func knownOpeners() []opener {
	switch runtime.GOOS {
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		return []opener{
			fileManager(),
			editorOpener("vscode", "VS Code", "code", "Code.exe", filepath.Join(local, "Programs", "Microsoft VS Code")),
			editorOpener("cursor", "Cursor", "cursor", "Cursor.exe", filepath.Join(local, "Programs", "cursor")),
			editorOpener("windsurf", "Windsurf", "windsurf", "Windsurf.exe", filepath.Join(local, "Programs", "Windsurf")),
			found(opener{ID: "terminal", Name: "Windows Terminal", Icon: "terminal", One: true}, "wt.exe", "-d"),
		}
	case "darwin":
		app := func(id, name, icon, bundle string, one bool) opener {
			o := opener{ID: id, Name: name, Icon: icon, One: one}
			if _, err := os.Stat(filepath.Join("/Applications", bundle+".app")); err == nil {
				o.Argv = []string{"open", "-a", bundle}
			}
			return o
		}
		return []opener{
			fileManager(),
			app("vscode", "VS Code", "vscode", "Visual Studio Code", false),
			app("cursor", "Cursor", "cursor", "Cursor", false),
			app("windsurf", "Windsurf", "windsurf", "Windsurf", false),
			{ID: "terminal", Name: "Terminal", Icon: "terminal", Argv: []string{"open", "-a", "Terminal"}, One: true},
		}
	}
	return []opener{
		fileManager(),
		found(opener{ID: "vscode", Name: "VS Code", Icon: "vscode"}, "code"),
		found(opener{ID: "cursor", Name: "Cursor", Icon: "cursor"}, "cursor"),
	}
}

// fileManager is the platform's, under the name the platform gives it,
// which every system has.
func fileManager() opener {
	o := opener{ID: "files", Icon: "folder", One: true}
	switch runtime.GOOS {
	case "windows":
		o.Name, o.Argv = "File Explorer", []string{"explorer.exe"}
	case "darwin":
		o.Name, o.Argv = "Finder", []string{"open"}
	default:
		o.Name, o.Argv = "File Manager", []string{"xdg-open"}
	}
	return o
}

// openLabel is the menu item or tooltip that opens in o. A name in Chinese
// takes no spaces around it.
func openLabel(o opener) string {
	name := T(o.Name)
	label := Tf("Open in %s", name)
	if name[0] >= 0x80 {
		label = strings.Replace(label, " "+name+" ", name, 1)
	}
	return label
}

// found gives o program from PATH, if there.
func found(o opener, program string, args ...string) opener {
	if path, err := exec.LookPath(program); err == nil {
		o.Argv = append([]string{path}, args...)
	}
	return o
}

// editorOpener finds an Electron editor on Windows: its executable beside
// the bin folder of the launcher on PATH, or where the per-user installer
// puts it. The executable opens without the console window the launcher
// script would flash.
func editorOpener(id, name, launcher, exe, home string) opener {
	o := opener{ID: id, Name: name, Icon: id}
	if path, err := exec.LookPath(launcher); err == nil {
		if bin := filepath.Join(filepath.Dir(filepath.Dir(path)), exe); fileExists(bin) {
			o.Argv = []string{bin}
		} else {
			o.Argv, o.Console = []string{path}, true
		}
	} else if bin := filepath.Join(home, exe); fileExists(bin) {
		o.Argv = []string{bin}
	}
	return o
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// findOpeners looks the apps up off the UI thread.
func (a *App) findOpeners() {
	go func() {
		all := knownOpeners()
		found := slices.DeleteFunc(all, func(o opener) bool { return o.Argv == nil })
		a.post(func() { a.openers = found })
	}()
}

// chosenOpeners are the installed openers chosen, in their order.
func (a *App) chosenOpeners() []opener {
	ids := a.state.Openers
	if ids == nil {
		ids = defaultOpeners
	}
	var list []opener
	for _, id := range ids {
		if i := slices.IndexFunc(a.openers, func(o opener) bool { return o.ID == id }); i >= 0 {
			list = append(list, a.openers[i])
		}
	}
	return list
}

// openIn opens the active project in o.
func (a *App) openIn(o opener) {
	if p := a.state.Project(a.state.ActiveProject); p != nil {
		a.openProjectIn(*p, o)
	}
}

func (a *App) openProjectIn(p workspace.Project, o opener) {
	argv := slices.Clone(o.Argv)
	if o.One {
		argv = append(argv, p.Root)
	} else {
		argv = append(argv, p.Roots()...)
	}
	go func() {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = p.Root
		if o.Console {
			hideConsole(cmd)
		}
		// The app stays open after AgentDesk closes.
		procjob.Detach(cmd)
		if err := cmd.Start(); err != nil {
			a.post(func() { a.notify(Tf("Couldn't open %s: %s", T(o.Name), err.Error())) })
			return
		}
		// Explorer reports 1 having opened the folder: only a start counts.
		_ = cmd.Wait()
	}()
}

// openButton opens the project in the first app chosen, and the arrow in
// any of them.
func (a *App) openButton(c *ui.Context, list []opener) {
	first := list[0]
	ui.Row(c.Key("open-in")).Height(28).Radius(6).Children(func() {
		iconButton(c, "open-first", first.Icon, openLabel(first)).Width(26).OnClick(func() { a.openIn(first) })
		more := iconButton(c, "open-more", "down", T("Open with")).Width(16)
		more.PopoverMenuButton(func(m *ui.Menu) {
			for _, o := range list {
				if m.Item(T(o.Name)).Chosen() {
					a.openIn(o)
				}
			}
			m.Separator()
			if m.Item(T("Choose apps…")).Chosen() {
				a.openSettings()
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}

// openerSetting lists the installed apps: those switched on show in the
// title bar's menu, in this order, the first on the button.
func (a *App) openerSetting(c *ui.Context) {
	chosen := a.chosenOpeners()
	rows := slices.Clone(chosen)
	for _, o := range a.openers {
		if !slices.ContainsFunc(chosen, func(x opener) bool { return x.ID == o.ID }) {
			rows = append(rows, o)
		}
	}
	ids := func() []string {
		out := []string{}
		for _, o := range chosen {
			out = append(out, o.ID)
		}
		return out
	}
	ui.Row(c).Gap(12).Padding(10, 0).BorderWidth(0, 0, 1, 0).BorderColor(border).AlignItems(ui.Start).Children(func() {
		ui.Text(c, T("Open with")).Width(settingLabel).FontSize(12).TextColor(muted).Margin(5, 0, 0, 0)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			for i, o := range rows {
				on := i < len(chosen)
				ui.Row(c.Key("opener-" + o.ID)).Height(30).Gap(8).Children(func() {
					icon(c, o.Icon).Size(15, 15).TextColor(muted)
					ui.Text(c, T(o.Name)).FontSize(12).Grow(1)
					if on && len(chosen) > 1 {
						// The ends keep the room of the arrow they lack, so the
						// arrows line up.
						if i == 0 {
							ui.Box(c).Size(24, 24)
						} else {
							iconButton(c, "up", "up", Tf("Move %s up", T(o.Name))).Size(24, 24).OnClick(func() {
								list := ids()
								list[i-1], list[i] = list[i], list[i-1]
								a.state.Openers = list
								a.save()
							})
						}
						if i == len(chosen)-1 {
							ui.Box(c).Size(24, 24)
						} else {
							iconButton(c, "down", "down", Tf("Move %s down", T(o.Name))).Size(24, 24).OnClick(func() {
								list := ids()
								list[i], list[i+1] = list[i+1], list[i]
								a.state.Openers = list
								a.save()
							})
						}
					}
					enabled := on
					ui.Switch(c.Key("on"), &enabled).Label(Tf("Show %s", T(o.Name))).OnChange(func() {
						list := ids()
						if enabled {
							list = append(list, o.ID)
						} else {
							list = slices.DeleteFunc(list, func(id string) bool { return id == o.ID })
						}
						a.state.Openers = list
						a.save()
					})
				})
			}
		})
	})
}

// revealFile shows path in the platform's file manager, selected where the
// file manager can.
func revealFile(path string) {
	if path == "" {
		return
	}
	var argv []string
	switch runtime.GOOS {
	case "windows":
		argv = []string{"explorer.exe", "/select," + path}
	case "darwin":
		argv = []string{"open", "-R", path}
	default:
		argv = []string{"xdg-open", filepath.Dir(path)}
	}
	go func() {
		cmd := exec.Command(argv[0], argv[1:]...)
		procjob.Detach(cmd)
		if cmd.Start() == nil {
			_ = cmd.Wait()
		}
	}()
}
