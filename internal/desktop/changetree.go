package desktop

import (
	"path"
	"slices"
	"strings"

	"carrel/internal/gitrepo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// changeNode is a row of the changes shown as a tree: a folder, or a file
// under it.
type changeNode struct {
	// Name is a file's name, or a folder's path below its parent, folders
	// with one folder alone in them joined as one ("internal/desktop").
	Name  string
	Path  string // the folder's path, or the file's
	Depth int
	Dir   bool
	Files int // the files changed under a folder
	Index int // a file's change in the list
}

// changeTree lays changes out as folders and files, folders first, each
// level by name; the folders folded show no rows under them.
func changeTree(changes []gitrepo.Change, folded func(dir string) bool) []changeNode {
	type folder struct {
		dirs  map[string]*folder
		files []int
		count int
	}
	newFolder := func() *folder { return &folder{dirs: map[string]*folder{}} }
	root := newFolder()
	for i, ch := range changes {
		f := root
		f.count++
		parts := strings.Split(ch.Path, "/")
		for _, part := range parts[:len(parts)-1] {
			next := f.dirs[part]
			if next == nil {
				next = newFolder()
				f.dirs[part] = next
			}
			f = next
			f.count++
		}
		f.files = append(f.files, i)
	}
	var rows []changeNode
	var walk func(f *folder, dir string, depth int)
	walk = func(f *folder, dir string, depth int) {
		names := make([]string, 0, len(f.dirs))
		for name := range f.dirs {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			sub, full := f.dirs[name], path.Join(dir, name)
			for len(sub.files) == 0 && len(sub.dirs) == 1 {
				for only, next := range sub.dirs {
					name, full, sub = name+"/"+only, full+"/"+only, next
				}
			}
			rows = append(rows, changeNode{Name: name, Path: full, Depth: depth, Dir: true, Files: sub.count})
			if !folded(full) {
				walk(sub, full, depth+1)
			}
		}
		files := slices.Clone(f.files)
		slices.SortFunc(files, func(x, y int) int { return strings.Compare(changes[x].Path, changes[y].Path) })
		for _, i := range files {
			rows = append(rows, changeNode{Name: path.Base(changes[i].Path), Path: changes[i].Path, Depth: depth, Index: i})
		}
	}
	walk(root, "", 0)
	return rows
}

// changeRows is the tree of a list of changes, kept while the list and the
// folders folded stay as they were, as the view asks for it every frame.
type changeRows struct {
	of    []gitrepo.Change
	folds int
	rows  []changeNode
}

func (a *App) changeRowsOf(cache *changeRows, scope string, changes []gitrepo.Change) []changeNode {
	same := len(cache.of) == len(changes) && (len(changes) == 0 || &cache.of[0] == &changes[0])
	if !same || cache.folds != a.foldsChanged || cache.rows == nil {
		cache.of, cache.folds = changes, a.foldsChanged
		cache.rows = changeTree(changes, func(dir string) bool { return a.changeFolds[scope+"\x00"+dir] })
	}
	return cache.rows
}

// changeTreeView lists changes as a tree; row draws a file's row.
func (a *App) changeTreeView(key, scope string, cache *changeRows, state *listView, changes []gitrepo.Change, row func(ch gitrepo.Change, indent float32)) {
	rows := a.changeRowsOf(cache, scope, changes)
	keyOf := func(n changeNode) any {
		if n.Dir {
			return "d:" + n.Path
		}
		return "f:" + n.Path
	}
	// Keep a file's value with the animated row: an old index can refer to
	// another file (or past the end) while a refreshed row is disappearing.
	type entry struct {
		changeNode
		change gitrepo.Change
	}
	entries := make([]entry, len(rows))
	for i, n := range rows {
		entries[i].changeNode = n
		if !n.Dir {
			entries[i].change = changes[n.Index]
		}
	}
	foldingList(key, state, func() []entry { return entries }, func(e entry) any { return keyOf(e.changeNode) }, func(e entry) float32 {
		if e.Dir {
			return 24
		}
		return 26
	}, func(n entry) {
		indent := 6 + float32(n.Depth)*14
		if !n.Dir {
			row(n.change, indent)
			return
		}
		fold := scope + "\x00" + n.Path
		e := ui.ButtonBase().Key("dir").Label(Tf("Folder %s", n.Path)).Style(s.Height(24), s.Margin(0, 2), s.Padding(0, 8, 0, indent), s.Gap(6), s.Radius(radiusControl), themeStyle(func() s.Attr {
			return s.Background(fillHover.Alpha(0))
		}))
		e.Style(themeStyle(func() s.Attr {
			return s.Hover(s.
				Background(fillHover))
		}))

		e.Style(fade).Children(func() {
			chev := icon("chevron").Style(s.Width(11), s.Height(11), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
			foldChevron(chev, func() bool { return !a.changeFolds[fold] })
			folderGlyph(n.Name, !a.changeFolds[fold], 15)
			ui.Text(n.Name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
			ui.Textf("%d", n.Files).Style(themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}), s.NoShrink(true))
		}).Tooltip(n.Path).OnClick(modelAction(func() {
			a.changeFolds[fold] = !a.changeFolds[fold]
			a.foldsChanged++
		}))
	}).Style(s.Grow(1), s.Padding(0, barRoom, 4, 0))
}
