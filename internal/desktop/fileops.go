package desktop

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The file panel: the project's folders as a tree, in which a file or
// folder is chosen, opened, and made, renamed and moved to the trash.

// fileForm names a file or folder to make, or one to rename.
type fileForm struct {
	Open bool
	// Mode is fileNew, folderNew or entryRename.
	Mode string
	// Root and Dir are where a new one goes; Path is the one renamed.
	Root, Dir, Path string
	Name, Error     string
	Busy            bool
}

const (
	fileNew     = "file"
	folderNew   = "folder"
	entryRename = "rename"
)

// trashItem moves a file or folder to the trash; tests replace it.
var trashItem = func(path string) error { return mygo.Shell.TrashItem(path) }

// trashName is where deleted files go, as the system calls it.
func trashName() string {
	if runtime.GOOS == "windows" {
		return T("the Recycle Bin")
	}
	return T("the Trash")
}

func (a *App) filesView() {
	p := a.currentProject()
	if p == nil {
		return
	}
	modelDynamic(func() string { return a.fileErrors[treeKey(p.Root, "")] }, func(msg string) {
		if msg != "" {
			a.problemPanel("folder", T("Can't open the main folder"), msg, func() {
				button("fix-root", T("Edit project")).OnClick(modelAction(func() { a.editProject(p.ID) }))
			})
			return
		}
		a.fileSearchBox()
		modelShow(func() bool { return a.fsearch.Query != "" }, func() { a.fileSearchResults(*p) }, func() {
			list := foldingList("files", &a.fileList, func() []treeNode { return a.fileRows }, func(n treeNode) any { return treeKey(n.Root, n.Path) }, func(treeNode) float32 { return 24 }, func(n treeNode) {
				a.fileRow(*p, n)
			}).Style(style.Grow(1), style.Padding(0, barRoom, 4, 0))
			// What a key does to the file or folder chosen, while the tree has
			// the focus.
			list.OnShortcut(0, ui.KeyF2, modelAction(func() {
				if n, ok := a.chosenFile(); ok && n.Path != "" {
					a.renameEntry(n)
				}
			}))
			list.OnShortcut(0, ui.KeyDelete, modelAction(func() {
				if n, ok := a.chosenFile(); ok && n.Path != "" {
					a.trashEntry(n)
				}
			}))

		})
	})
}

func (a *App) fileRow(p workspace.Project, n treeNode) {
	k := treeKey(n.Root, n.Path)
	chosen := a.fileSel == k
	e := ui.ButtonBase().Key(k).Label(Tf("File %s", n.Root+"/"+n.Path)).Style(style.Height(24), style.Margin(0, 2), style.Padding(0, 8, 0, 6+float32(n.Depth)*14), style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	switch {
	case chosen:
		e.Style(themeStyle(func() style.Attr {
			return style.Background(fillSelected)
		}))
	default:

		e.Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
	}
	open := n.Dir && a.expanded[k]
	e.Style(fade).Children(func() {
		if n.Dir {
			chev := icon("chevron").Style(style.Width(11), style.Height(11), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
			foldChevron(chev, func() bool { return a.expanded[k] })
			folderGlyph(n.Name, open, 15)
		} else {
			ui.Box().Style(style.Width(11))
			fileGlyph(n.Name, 15)
		}
		label := n.Name
		if n.Path == "" && n.Root == p.Root && p.Worktree != "" {
			label = p.Name
		}
		name := ui.Text(label).Style(style.SingleLine(true), style.Grow(1), themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}))
		if n.Path == "" {
			name.Style(style.FontWeight(600))
			tag := T("Extra")
			if n.Root == p.Root {
				tag = T("Main")
			}
			ui.Text(tag).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.Padding(0, 5), style.Radius(radiusSmall), style.BorderWidth(1), themeStyle(func() style.Attr {
				return style.BorderColor(border)
			}))
		} else if strings.HasPrefix(n.Name, ".") {
			name.Style(themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}
		if a.fileLoading[k] {
			spinner(10)
		}
		modelShow(
			func() bool {
				return a.fileErrors[k] != ""
			}, func() {
				ui.Text("!").Style(themeStyle(func() style.Attr {
					return style.TextColor(red)
				})).Tooltip(modelValue(func() string {
					return a.fileErrors[k]
				}))
			})
	})
	e.Tooltip(filepath.Join(n.Root, n.Path)).OnClick(modelAction(func() {
		a.fileSel = k
		if n.Dir {
			a.toggleDir(n)
		} else {
			a.openFile(n.Root, n.Path)
		}
	}))
	contextMenu(e, func(m *ui.Menu) {
		a.fileSel = k
		a.fileMenu(m, p, n)
	})
}

// fileMenu is what can be done with a file or folder of the tree.
func (a *App) fileMenu(m *ui.Menu, p workspace.Project, n treeNode) {
	c := ui.Current()
	full := filepath.Join(n.Root, n.Path)
	files := fileManager()
	if n.Dir {
		m.Item(T("New file…")).Icon(menuIcon("file-plus")).OnClick(modelAction(func() {
			a.newEntry(n.Root, n.Path, false)
		}))
		m.Item(T("New folder…")).Icon(menuIcon("folder-plus")).OnClick(modelAction(func() {
			a.newEntry(n.Root, n.Path, true)
		}))
		m.Separator()
		m.Item(T("Open terminal here")).Icon(menuIcon("terminal")).OnClick(modelAction(func() {
			a.terminalIn(full)
		}))
		m.Item(openLabel(files)).Icon(menuIcon("folder")).OnClick(modelAction(func() {
			a.openWithSystem(full)
		}))
	} else {
		m.Item(T("Open")).Icon(menuIcon("arrow")).OnClick(modelAction(func() {
			a.openFile(n.Root, n.Path)
		}))
		m.Item(T("Open with the system's app")).Icon(menuIcon("app")).OnClick(modelAction(func() {
			a.openWithSystem(full)
		}))
		m.Item(Tf("Show in %s", files.label())).Icon(menuIcon("folder")).OnClick(modelAction(func() {
			mygo.Shell.ShowItemInFolder(full)
		}))
	}
	m.Separator()
	m.Item(T("Copy path")).Icon(menuIcon("copy")).OnClick(modelAction(func() {
		c.WriteClipboard(full)
	}))
	if n.Path != "" {
		m.Item(T("Copy relative path")).Icon(menuIcon("copy")).OnClick(modelAction(func() {
			c.WriteClipboard(filepath.ToSlash(n.Path))
		}))
	}
	m.Separator()
	if n.Path == "" {
		m.Item(T("Edit project folders…")).Icon(menuIcon("settings")).OnClick(modelAction(func() {
			a.editProject(p.ID)
		}))
		return
	}
	m.Item(T("Rename…")).Icon(menuIcon("edit")).Shortcut(0, ui.KeyF2).OnClick(modelAction(func() {
		a.renameEntry(n)
	}))
	m.Item(T("Delete")).Icon(menuIcon("trash")).Shortcut(0, ui.KeyDelete).Danger().OnClick(modelAction(func() {
		a.trashEntry(n)
	}))
}

// chosenFile is the row chosen in the tree, if it still shows.
func (a *App) chosenFile() (treeNode, bool) {
	if a.fileSel == "" {
		return treeNode{}, false
	}
	i := slices.IndexFunc(a.fileRows, func(n treeNode) bool { return treeKey(n.Root, n.Path) == a.fileSel })
	if i < 0 {
		return treeNode{}, false
	}
	return a.fileRows[i], true
}

// newHere makes a file or folder where the person is in the tree: in the
// folder chosen, beside the file chosen, else in the main folder.
func (a *App) newHere(folder bool) {
	p := a.currentProject()
	if p == nil {
		return
	}
	root, dir := p.Root, ""
	if n, ok := a.chosenFile(); ok {
		root, dir = n.Root, n.Path
		if !n.Dir {
			dir = parentDir(n.Path)
		}
	}
	a.newEntry(root, dir, folder)
}

func parentDir(rel string) string {
	if d := filepath.Dir(rel); d != "." {
		return d
	}
	return ""
}

func (a *App) newEntry(root, dir string, folder bool) {
	mode := fileNew
	if folder {
		mode = folderNew
	}
	a.fileForm = fileForm{Open: true, Mode: mode, Root: root, Dir: dir}
}

func (a *App) renameEntry(n treeNode) {
	if n.Path == "" {
		return
	}
	a.fileForm = fileForm{Open: true, Mode: entryRename, Root: n.Root, Dir: parentDir(n.Path), Path: n.Path, Name: n.Name}
}

// submitFileForm makes the file or folder named, or renames one, off the
// UI thread, and then shows it in the tree; a file made opens.
func (a *App) submitFileForm() {
	f := a.fileForm
	p := a.currentProject()
	if p == nil || f.Busy || a.worktrees.Busy || a.taskMergeBusy() {
		return
	}
	project := *p
	a.fileForm.Busy, a.fileForm.Error = true, ""
	fail := func(err error) {
		a.fileForm.Busy = false
		a.fileForm.Error = err.Error()
	}
	done := func(rel, was string) {
		a.fileForm.Busy, a.fileForm.Open = false, false
		if was != "" && a.closeDocsUnder(was) && rel != f.Path {
			a.openFile(f.Root, rel)
		}
		a.revealEntry(f.Root, rel)
		if f.Mode == fileNew {
			a.openFile(f.Root, rel)
		}
	}
	if f.Mode != entryRename {
		go func() {
			rel, err := workspace.CreateFile(project, f.Root, f.Dir, f.Name)
			if f.Mode == folderNew {
				rel, err = workspace.CreateFolder(project, f.Root, f.Dir, f.Name)
			}
			a.post(func() {
				if err != nil {
					fail(err)
					return
				}
				done(rel, "")
			})
		}()
		return
	}
	// A file open with edits unsaved keeps its name: the files open are
	// known by their full paths, which the one renamed is found as first.
	go func() {
		was, err := workspace.Locate(project, f.Root, f.Path)
		a.post(func() {
			if err != nil {
				fail(err)
				return
			}
			if d := a.dirtyDocUnder(was); d != nil {
				fail(errors.New(Tf("Save or close %s first", filepath.Base(d.Path))))
				return
			}
			go func() {
				rel, err := workspace.Rename(project, f.Root, f.Path, f.Name)
				a.post(func() {
					if err != nil {
						fail(err)
						return
					}
					done(rel, was)
				})
			}()
		})
	}()
}

// revealEntry unfolds the folders down to rel and chooses it, once the
// tree is read again.
func (a *App) revealEntry(root, rel string) {
	a.expanded[treeKey(root, "")] = true
	for dir := parentDir(rel); dir != ""; dir = parentDir(dir) {
		a.expanded[treeKey(root, dir)] = true
	}
	a.fileSel = treeKey(root, rel)
	a.refresh()
}

// trashEntry moves a file or folder to the trash once the person agrees;
// the files open from it close.
func (a *App) trashEntry(n treeNode) {
	p := a.currentProject()
	if p == nil || n.Path == "" {
		return
	}
	project := *p
	text := Tf("Move %s to %s?", n.Name, trashName())
	if n.Dir {
		text = Tf("Move the folder %s and everything in it to %s?", n.Name, trashName())
	}
	a.ask(text, func() {
		go func() {
			full, err := workspace.Locate(project, n.Root, n.Path)
			if err == nil {
				err = trashItem(full)
			}
			a.post(func() {
				if err != nil {
					a.notify(Tf("Couldn't delete %s: %v", n.Name, err))
					return
				}
				a.closeDocsUnder(full)
				if a.fileSel == treeKey(n.Root, n.Path) {
					a.fileSel = ""
				}
				a.refresh()
			})
		}()
	})
}

// within reports whether path is dir or lies in it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// dirtyDocUnder is a file open with unsaved edits at path or in it.
func (a *App) dirtyDocUnder(path string) *document {
	for _, d := range a.docs {
		if d.rev == "" && within(d.Path, path) && d.dirty() {
			return d
		}
	}
	return nil
}

// closeDocsUnder closes the files open at path or in it, their edits
// dropped, and reports whether one was in a tab.
func (a *App) closeDocsUnder(path string) bool {
	tabbed := false
	for key, d := range a.docs {
		if d.rev != "" || !within(d.Path, path) {
			continue
		}
		delete(a.docs, key)
		for _, t := range slices.Clone(a.fileTabs) {
			if t.Doc == d {
				tabbed = true
				a.dropFileTab(t)
			}
		}
		if a.popup != nil && a.popup.Doc == d {
			a.popup, a.popupOpen = nil, false
		}
	}
	return tabbed
}

// terminalIn opens a terminal of the project in front in dir.
func (a *App) terminalIn(dir string) {
	p := a.currentProject()
	if p == nil {
		return
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Shell", Name: T("Terminal"), Cwd: dir, Created: time.Now(), Updated: time.Now()}
	if err := a.launch(s, *p); err != nil {
		a.notify(err.Error())
		return
	}
	a.terminals = append(a.terminals, s)
	a.state.ActiveSession = s.ID
	a.overview = false
	a.preview = nil
	a.previewRequest++
	a.syncProcessTargets()
}

// openWithSystem opens a file or folder with the system's application.
func (a *App) openWithSystem(path string) {
	go func() {
		if err := openSystem(path); err != nil {
			a.post(func() { a.notify(err.Error()) })
		}
	}()
}

// fileDialog names a file or folder to make, or a new name for one.
func (a *App) fileDialog() {
	modal("file-dialog", &a.fileForm.Open, 440, func() {
		f := &a.fileForm
		title, action, hint := T("New file"), T("Create"), T("A name, or a path such as src/app.go")
		switch f.Mode {
		case folderNew:
			title, hint = T("New folder"), T("A name, or a path such as docs/notes")
		case entryRename:
			title, action, hint = T("Rename"), T("Save name"), ""
		}
		dialogTitle(title)
		where := f.Dir
		if f.Mode == entryRename {
			where = parentDir(f.Path)
		}
		ui.Row().Style(style.Gap(6)).Children(func() {
			folderGlyph(filepath.Base(f.Root), false, 13)
			ui.Text(modelValue(func() string {
				return filepath.ToSlash(filepath.Join(filepath.Base(f.Root), where))
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		submit := func() {
			if strings.TrimSpace(f.Name) != "" {
				a.submitFileForm()
			}
		}
		ui.TextInput(bindField(&f.Name)).Placeholder(hint).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			a.post(submit)
			return true
		}).Key("file-name").Label(T("Name")).Style(style.Height(heightControl)).AutoFocus()
		modelShow(

			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}))
			})
		ui.Row().Style(style.Justify(style.End), style.Gap(10), style.Margin(4, 0, 0, 0)).Children(func() {
			button("cancel", T("Cancel")).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("file-submit", action).Disabled(modelValue(func() bool {
				return strings.TrimSpace(f.Name) == "" || f.Busy
			})).OnClick(modelAction(submit))
		})
	})
}
