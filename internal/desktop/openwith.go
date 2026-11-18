package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"carrel/internal/agentproc"
	"carrel/internal/procjob"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// An opener is an app the project opens in from the title bar: a file
// manager, an editor, a terminal.
type opener struct {
	ID, Name, Icon string
	// Image is a file whose picture shows when Icon is empty: the program.
	Image string
	// Argv is the program and the arguments before the folders; nil when
	// the app is not installed.
	Argv []string
	// Tool: an app the person added.
	Tool bool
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
			wincOpener(local),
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
	name := o.label()
	label := Tf("Open in %s", name)
	if name[0] >= 0x80 {
		label = strings.Replace(label, " "+name+" ", name, 1)
	}
	return label
}

// label is o's name as shown: an added app's as the person wrote it.
func (o opener) label() string {
	if o.Tool {
		return o.Name
	}
	return T(o.Name)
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
func editorOpener(id, name, launcher, exe, home string, args ...string) opener {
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
	if o.Argv != nil {
		o.Argv = append(o.Argv, args...)
	}
	return o
}

// wincOpener is Winc, which shows its program's icon. --launcher hands the
// folders to a running Winc, as its winc command does.
func wincOpener(local string) opener {
	o := editorOpener("winc", "Winc", "winc", "winc.exe", filepath.Join(local, "Programs", "winc"), "--launcher")
	o.Icon = ""
	if o.Argv != nil {
		o.Image = o.Argv[0]
	}
	return o
}

// toolOpener is an app the person added, its program found on PATH or at
// its path; one not found keeps its place, to edit.
func toolOpener(t workspace.Tool) opener {
	o := opener{ID: t.ID, Name: t.Name, One: t.One, Tool: true}
	if path, err := exec.LookPath(t.Command); err == nil {
		o.Argv, o.Image = append([]string{path}, t.Args...), path
		ext := strings.ToLower(filepath.Ext(path))
		o.Console = ext == ".cmd" || ext == ".bat"
	}
	return o
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// findOpeners looks the apps up off the UI thread: those of the platform
// installed, and those added.
func (a *App) findOpeners() {
	tools := slices.Clone(a.state.Tools)
	go func() {
		all := knownOpeners()
		found := slices.DeleteFunc(all, func(o opener) bool { return o.Argv == nil })
		for _, t := range tools {
			found = append(found, toolOpener(t))
		}
		a.post(func() { a.openers = found })
	}()
}

// chosenIDs are the openers chosen, in their order, found or not.
func (a *App) chosenIDs() []string {
	if a.state.Openers == nil {
		return slices.Clone(defaultOpeners)
	}
	return slices.Clone(a.state.Openers)
}

// chosenOpeners are the installed openers chosen, in their order.
func (a *App) chosenOpeners() []opener {
	var list []opener
	for _, id := range a.chosenIDs() {
		if i := slices.IndexFunc(a.openers, func(o opener) bool { return o.ID == id }); i >= 0 && a.openers[i].Argv != nil {
			list = append(list, a.openers[i])
		}
	}
	return list
}

// fileIcon is the picture the platform shows for a file, as PNG.
var fileIcon = mygo.Shell.FileIcon

// openerIcon shows o's picture: the one chosen for it, else its own icon,
// else its program's.
func (a *App) openerIcon(c *ui.Context, o opener, size float32) ui.Element {
	path := a.state.OpenerIcons[o.ID]
	if path == "" && o.Icon == "" {
		path = o.Image
	}
	if path != "" {
		if src := a.picture(path); src != nil {
			return ui.Image(c, src).Size(size, size).Shrink(0)
		}
	}
	name := o.Icon
	if name == "" {
		name = "app"
	}
	return icon(c, name).Size(size, size)
}

// picture is the picture at path once read, which the first ask starts.
func (a *App) picture(path string) ui.ImageSource {
	if src, ok := a.pictures[path]; ok {
		return src
	}
	a.pictures[path] = nil
	go func() {
		src, _ := readPicture(path)
		a.post(func() { a.pictures[path] = src })
	}()
	return nil
}

// readPicture reads an image, or the icon of any other file: an .ico, a
// program, a shortcut.
func readPicture(path string) (ui.ImageSource, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".svg", ".png", ".jpg", ".jpeg", ".gif":
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ui.DecodeImage(data)
	}
	data, err := fileIcon(path, 64)
	if err != nil {
		return nil, err
	}
	return ui.DecodeBitmap(data)
}

// openIn opens the active project in o.
func (a *App) openIn(o opener) {
	if p := a.currentProject(); p != nil {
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
		// The app stays open after Carrel closes.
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
func openerMenuIcon(o opener) *mygo.MenuIcon {
	if icons[o.Icon] != nil {
		return menuIcon(o.Icon)
	}
	return menuIcon("app")
}

func (a *App) openButton(c *ui.Context, list []opener) {
	first := list[0]
	ui.Row(c.Key("open-in")).Height(28).Radius(radiusControl).Children(func() {
		iconButtonWith(c, "open-first", openLabel(first), func() { a.openerIcon(c, first, 16) }).Width(26).OnClick(func() { a.openIn(first) })
		more := iconButton(c, "open-more", "down", T("Open with")).Width(16)
		more.PopoverMenuButton(func(m *ui.Menu) {
			for _, o := range list {
				if m.Item(o.label()).Icon(openerMenuIcon(o)).Chosen() {
					a.openIn(o)
				}
			}
			m.Separator()
			if m.Item(T("Choose apps…")).Icon(menuIcon("settings")).Chosen() {
				a.openSettings()
			}
		}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}

// openerSetting lists the apps: those switched on show in the title bar's
// menu, in this order, the first on the button. Each takes a picture of
// the person's; those added are edited here.
func (a *App) openerSetting(c *ui.Context) {
	chosen := a.chosenIDs()
	var rows []opener
	for _, id := range chosen {
		if i := slices.IndexFunc(a.openers, func(o opener) bool { return o.ID == id }); i >= 0 {
			rows = append(rows, a.openers[i])
		}
	}
	on := len(rows)
	for _, o := range a.openers {
		if !slices.Contains(chosen, o.ID) {
			rows = append(rows, o)
		}
	}
	// A move swaps with the neighbour shown, past those chosen not found.
	swap := func(x, y string) {
		list := a.chosenIDs()
		i, j := slices.Index(list, x), slices.Index(list, y)
		list[i], list[j] = list[j], list[i]
		a.state.Openers = list
		a.save()
	}
	ui.Row(c).Gap(12).Padding(10, 0).BorderWidth(0, 0, 1, 0).BorderColor(border).AlignItems(ui.Start).Children(func() {
		ui.Text(c, T("Open with")).Width(settingLabel).FontSize(textBody).TextColor(muted).Margin(5, 0, 0, 0)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			for i, o := range rows {
				shown := i < on
				name := o.label()
				ui.Row(c.Key("opener-" + o.ID)).Height(30).Gap(8).Children(func() {
					iconButtonWith(c, "icon", Tf("Choose an icon for %s", name), func() { a.openerIcon(c, o, 15) }).Size(24, 24).Margin(0, -4, 0, -4).OnClick(func() { a.pickOpenerIcon(o.ID) })
					ui.Text(c, name).FontSize(textBody).Grow(1).SingleLine()
					if o.Argv == nil {
						ui.Text(c, T("Not installed")).FontSize(textSmall).TextColor(faint)
					}
					if shown && on > 1 {
						// The ends keep the room of the arrow they lack, so the
						// arrows line up.
						if i == 0 {
							ui.Box(c).Size(24, 24)
						} else {
							iconButton(c, "up", "up", Tf("Move %s up", name)).Size(24, 24).OnClick(func() { swap(o.ID, rows[i-1].ID) })
						}
						if i == on-1 {
							ui.Box(c).Size(24, 24)
						} else {
							iconButton(c, "down", "down", Tf("Move %s down", name)).Size(24, 24).OnClick(func() { swap(o.ID, rows[i+1].ID) })
						}
					}
					more := iconButton(c, "more", "more", Tf("More for %s", name)).Size(24, 24)
					more.PopoverMenuButton(func(m *ui.Menu) {
						if m.Item(T("Choose icon…")).Icon(menuIcon("image")).Chosen() {
							a.pickOpenerIcon(o.ID)
						}
						if a.state.OpenerIcons[o.ID] != "" && m.Item(T("Default icon")).Icon(menuIcon("refresh")).Chosen() {
							a.setOpenerIcon(o.ID, "")
						}
						if o.Tool {
							m.Separator()
							if m.Item(T("Edit…")).Icon(menuIcon("edit")).Chosen() {
								a.editTool(o.ID)
							}
							if m.Item(T("Remove")).Icon(menuIcon("trash")).Chosen() {
								a.removeTool(o.ID)
							}
						}
					}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
					enabled := shown
					ui.Switch(c.Key("on"), &enabled).Label(Tf("Show %s", name)).OnChange(func() {
						list := slices.DeleteFunc(a.chosenIDs(), func(id string) bool { return id == o.ID })
						if enabled {
							list = append(list, o.ID)
						}
						a.state.Openers = list
						a.save()
					})
				})
			}
			button(c, "add-tool", T("Add app…")).Height(heightSmall).Margin(4, 0, 0, 0).AlignSelf(ui.Start).OnClick(func() { a.editTool("") })
		})
	})
}

// pickOpenerIcon asks for a picture for the opener id: an image, an .ico,
// or a program or shortcut, whose icon shows.
func (a *App) pickOpenerIcon(id string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Choose an icon"), Filters: []mygo.FileFilter{
			{Name: T("Icons and programs"), Extensions: []string{"png", "svg", "ico", "jpg", "jpeg", "gif", "exe", "lnk"}},
			{Name: T("All files"), Extensions: []string{"*"}},
		}})
		if err != nil || len(paths) == 0 {
			return
		}
		a.post(func() { a.setOpenerIcon(id, paths[0]) })
	}()
}

func (a *App) setOpenerIcon(id, path string) {
	if path == "" {
		delete(a.state.OpenerIcons, id)
	} else {
		if a.state.OpenerIcons == nil {
			a.state.OpenerIcons = map[string]string{}
		}
		a.state.OpenerIcons[id] = path
		delete(a.pictures, path) // read again: the file may have changed
	}
	a.save()
}

// toolForm adds an app to open the project in, or edits one added.
type toolForm struct {
	Open                    bool
	ID, Name, Command, Args string
	One                     bool
	Error                   string
}

func (a *App) editTool(id string) {
	f := toolForm{Open: true, ID: id}
	if i := slices.IndexFunc(a.state.Tools, func(t workspace.Tool) bool { return t.ID == id }); i >= 0 {
		t := a.state.Tools[i]
		f.Name, f.Command, f.Args, f.One = t.Name, t.Command, joinArgs(t.Args), t.One
	}
	a.toolForm = f
}

func (a *App) saveTool() {
	f := &a.toolForm
	t := workspace.Tool{ID: f.ID, Name: strings.TrimSpace(f.Name), Command: strings.Trim(strings.TrimSpace(f.Command), `"`), Args: agentproc.SplitArgs(f.Args), One: f.One}
	if t.Command == "" {
		f.Error = T("Enter the program's name or path")
		return
	}
	if t.Name == "" {
		t.Name = strings.TrimSuffix(filepath.Base(t.Command), filepath.Ext(t.Command))
	}
	if i := slices.IndexFunc(a.state.Tools, func(x workspace.Tool) bool { return x.ID == t.ID }); t.ID != "" && i >= 0 {
		a.state.Tools[i] = t
	} else {
		t.ID = workspace.ID()
		a.state.Tools = append(a.state.Tools, t)
		// An app added shows in the title bar.
		a.state.Openers = append(a.chosenIDs(), t.ID)
	}
	f.Open = false
	a.save()
	a.findOpeners()
}

func (a *App) removeTool(id string) {
	a.state.Tools = slices.DeleteFunc(a.state.Tools, func(t workspace.Tool) bool { return t.ID == id })
	if a.state.Openers != nil {
		a.state.Openers = slices.DeleteFunc(a.state.Openers, func(x string) bool { return x == id })
	}
	delete(a.state.OpenerIcons, id)
	a.openers = slices.DeleteFunc(a.openers, func(o opener) bool { return o.ID == id })
	a.save()
}

// joinArgs writes args back as a command line, quoting those with spaces.
func joinArgs(args []string) string {
	out := make([]string, len(args))
	for i, arg := range args {
		if arg == "" || strings.ContainsAny(arg, " \t") {
			arg = `"` + arg + `"`
		}
		out[i] = arg
	}
	return strings.Join(out, " ")
}

func (a *App) toolDialog(c *ui.Context) {
	modal(c, "tool-dialog", &a.toolForm.Open, 500, func() {
		f := &a.toolForm
		title := T("Add app")
		if f.ID != "" {
			title = T("Edit app")
		}
		dialogTitle(c, title)
		field(c, T("Name"), func() {
			ui.TextInput(c.Key("tool-name"), &f.Name).Label(T("Name")).Height(heightControl).AutoFocus()
		})
		field(c, T("Program"), func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("tool-command"), &f.Command).Label(T("Program")).Placeholder("winc").Height(heightControl).Grow(1)
				button(c, "choose-program", T("Choose…")).OnClick(a.pickToolProgram)
			})
		})
		field(c, T("Arguments"), func() {
			ui.TextInput(c.Key("tool-args"), &f.Args).Label(T("Arguments")).Height(heightControl).Font(a.monoFont()).FontSize(textBody)
		})
		ui.Checkbox(c.Key("tool-one"), &f.One, T("Main folder only")).FontSize(textBody)
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(textBody)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "tool-cancel", T("Cancel")).OnClick(func() { f.Open = false })
			primaryButton(c, "tool-save", T("Save")).OnClick(a.saveTool)
		})
	})
}

func (a *App) pickToolProgram() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Choose a program")})
		if err != nil || len(paths) == 0 {
			return
		}
		a.post(func() {
			f := &a.toolForm
			f.Command = paths[0]
			if f.Name == "" {
				f.Name = strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
			}
		})
	}()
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
