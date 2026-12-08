package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type changeFileMatch string

const (
	changesConflict = iota
	changesStaged
	changesUnstaged
	changesUntracked
)

var changeGroupNames = [4]string{"Conflicts", "Staged changes", "Unstaged changes", "Untracked files"}

type changePanelRow struct {
	group  int
	header bool
	node   changeNode
	change gitrepo.Change
}

type changesPanel struct {
	root, query, cachedQuery string
	of                       []gitrepo.Change
	tree                     bool
	folds                    int
	closed                   [4]bool
	groups                   [4][]gitrepo.Change
	rows                     []changePanelRow
	list                     listView
}

func (a *App) changesToolbar() {
	p := &a.changePanel
	if p.root != a.root {
		*p = changesPanel{root: a.root}
	}
	d := a.currentCommitDraft()
	ui.Row().Key("changes-toolbar").Style(s.Width(s.Fill), s.Height(heightControl), s.NoShrink(true), s.Margin(2, 6, 6, 6), s.Gap(4)).Children(func() {
		field := panelSearchField().Style(s.Grow(1), s.MinWidth(0))
		field.Children(func() {
			icon("search").Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
			ui.TextInputBase(bindField(&p.query)).Placeholder(T("Filter files")).Key("query").Label(T("Filter changed files")).Style(s.Grow(1), s.MinWidth(0), themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			})).
				OnShortcut(0, ui.KeyEscape, func() { p.query = "" })
			modelShow(func() bool { return p.query != "" }, func() {
				toneButton("clear", T("Clear filter"), faint, func() { icon("close").Style(s.Width(12), s.Height(12)) }).Style(s.Width(22), s.Height(22)).OnClick(modelAction(func() { p.query = "" }))
			})
		})
		label := modelValue(func() string {
			label := T("Commit…")
			if d.Message != "" {
				label = T("Continue commit…")
			}
			if d.Busy {
				label = T("Committing…")
			} else if d.Generating {
				label = T("Generating…")
			} else if d.Error != "" {
				label = T("Review commit…")
			}
			return label
		})
		button("open-commit", label).Style(s.Height(heightSmall), themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		})).Disabled(modelValue(func() bool {
			return d.Busy
		})).OnClick(modelAction(func() {
			d.Open, d.Focus = true, true
		}))
		iconButton("changes-more", "more", T("Change actions")).Style(s.Width(26), s.Height(26)).PopoverMenuButton(func(m *ui.Menu) {
			_, conflicts := stagedChanges(a.git.Changes)
			m.Item(T("Stage all changes")).Disabled(a.gitWriting() || a.loading || len(a.git.Changes) == 0 || conflicts).OnClick(modelAction(func() {
				a.stageAllChanges()
			}))
			var staged []gitrepo.Change
			for _, ch := range a.git.Changes {
				if ch.Staged() {
					staged = append(staged, ch)
				}
			}
			m.Item(T("Unstage all changes")).Disabled(a.gitWriting() || a.loading || len(staged) == 0).OnClick(modelAction(func() {
				a.changeIndexFiles(staged, false)
			}))
			m.Separator()
			m.Item(T("Push…")).Disabled(a.gitWriting()).OnClick(modelAction(func() {
				a.openPush()
			}))
			m.Item(T("Graph")).OnClick(modelAction(func() {
				a.panel = panelGraph
			}))
		}, menuLook(ui.PopoverMenuButtonOptions{}))
	})
}

func (a *App) groupedChangeRows() []changePanelRow {
	p := &a.changePanel
	changes := a.git.Changes
	same := len(changes) == len(p.of) && (len(changes) == 0 || &changes[0] == &p.of[0])
	if same && p.cachedQuery == p.query && p.tree == a.state.ChangesTree && p.folds == a.foldsChanged && p.rows != nil {
		return p.rows
	}
	p.of, p.cachedQuery, p.tree, p.folds = changes, p.query, a.state.ChangesTree, a.foldsChanged
	p.rows, p.groups = []changePanelRow{}, [4][]gitrepo.Change{}
	query := strings.ToLower(strings.TrimSpace(p.query))
	for _, ch := range changes {
		if !strings.Contains(strings.ToLower(ch.Path), query) && !strings.Contains(strings.ToLower(ch.Original), query) {
			continue
		}
		switch {
		case ch.Conflicted():
			p.groups[changesConflict] = append(p.groups[changesConflict], ch)
		case ch.Index == "?":
			p.groups[changesUntracked] = append(p.groups[changesUntracked], ch)
		default:
			if ch.Staged() {
				p.groups[changesStaged] = append(p.groups[changesStaged], ch)
			}
			if ch.Worktree != " " && ch.Worktree != "" {
				p.groups[changesUnstaged] = append(p.groups[changesUnstaged], ch)
			}
		}
	}
	for g, files := range p.groups {
		if len(files) == 0 {
			continue
		}
		p.rows = append(p.rows, changePanelRow{group: g, header: true})
		if p.closed[g] {
			continue
		}
		if !p.tree {
			for _, ch := range files {
				p.rows = append(p.rows, changePanelRow{group: g, change: ch})
			}
			continue
		}
		scope := p.root + "\x00" + changeGroupNames[g] + "\x00"
		for _, n := range changeTree(files, func(dir string) bool { return query == "" && a.changeFolds[scope+dir] }) {
			r := changePanelRow{group: g, node: n}
			if !n.Dir {
				r.change = files[n.Index]
			}
			p.rows = append(p.rows, r)
		}
	}
	return p.rows
}

func (a *App) groupedChanges() {
	c := ui.Current()
	p := &a.changePanel

	foldingList("change-groups", &p.list, a.groupedChangeRows, func(r changePanelRow) any {
		if r.header {
			return changeGroupNames[r.group]
		}
		return changeGroupNames[r.group] + "\x00" + r.node.Path + "\x00" + r.change.Path
	}, func(r changePanelRow) float32 {
		if r.header {
			return 30
		}
		if p.tree {
			return 26
		}
		return heightRow
	}, func(r changePanelRow) {
		if r.header {
			a.changeGroupHeader(r.group)
			return
		}
		if r.node.Dir {
			a.changeFolder(r)
			return
		}
		ch := r.change
		status := ch.Worktree
		if r.group == changesStaged {
			status = ch.Index
		} else if r.group == changesConflict {
			status = "!"
		}
		row := ui.Row().Key("file").Style(s.Height(heightRow), s.Width(s.Fill), s.MinWidth(0), s.Padding(0, 2), s.Gap(2))
		if p.tree {
			row.Style(s.Height(26))
		}
		rowMotion := s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Position: true,

			ExitDuration: 140 * time.Millisecond,
			ExitEase:     ui.EaseInOut,
			Match:        changeFileMatch(fmt.Sprintf("%d:%s", r.group, ch.Path)), Animation: ui.Animation{Duration: 220 * time.Millisecond,
				Ease: ui.EaseInOut}, Opacity: true, Pose: true}))

		if c.Preferences().ReduceMotion {
			rowMotion = s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{ExitDuration: 150 * time.Millisecond, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}))

		}
		row.Style(rowMotion).Children(func() {
			var e ui.Element
			if p.tree {
				e = a.changeLine(ch, status, 6+float32(r.node.Depth)*14)
			} else {
				e = a.changeRow(ch, status)
			}
			if r.group == changesStaged {
				e.Label(Tf("Staged diff %s", ch.Path))
			}
			e.OnClick(modelAction(func() { a.openChangeDiff(ch, r.group == changesStaged) }))
			contextMenu(e, func(m *ui.Menu) { a.changeFileMenu(m, ch, r.group) })
			{
				glyph, label, stage := "plus", Tf("Stage %s", ch.Path), true
				if r.group == changesStaged {
					glyph, label, stage = "minus", Tf("Unstage %s", ch.Path), false
				} else if r.group == changesConflict {
					glyph, label = "check", Tf("Mark %s as resolved", ch.Path)
				}
				b := iconButton("index", glyph, label).Style(s.Width(24), s.Height(24)).Disabled(modelValue(func() bool {
					return a.gitWriting()
				}))
				row.Group()
				b.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.Focused(s.Opacity(1)))
				b.OnClick(modelAction(func() { a.changeIndex(ch, stage) }))
			}
		})
	}).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, barRoom, 4, 0))
}

func (a *App) changeGroupHeader(g int) {
	p := &a.changePanel
	ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 4, 0, 4)).Children(func() {
		ui.ButtonBase().Key("group").Label(T(changeGroupNames[g])).Style(s.Grow(1), s.MinWidth(0), s.Height(28), s.Gap(6), s.Padding(0, 4, 0, 4)).Children(func() {
			chev := icon("chevron").Style(s.Width(11), s.Height(11), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
			foldChevron(chev, func() bool { return !p.closed[g] })
			col := muted
			if g == changesConflict {
				col = red
			}
			ui.Text(T(changeGroupNames[g])).Style(s.SingleLine(true), themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), s.FontWeight(600), s.TextColor(col), s.Grow(1), s.MinWidth(0))
			ui.Text(modelValue(func() string { return fmt.Sprint(len(p.groups[g])) })).Style(themeStyle(func() s.Attr {
				return s.FontSize(textMicro)
			}), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))
		}).OnClick(modelAction(func() { p.closed[g] = !p.closed[g]; p.rows = nil }))
		if g != changesConflict {
			glyph, label := "plus", T("Stage group")
			if g == changesStaged {
				glyph, label = "minus", T("Unstage group")
			}
			iconButton("index-group", glyph, label).Style(s.Width(24), s.Height(24)).Disabled(modelValue(func() bool {
				return a.gitWriting()
			})).OnClick(modelAction(func() { a.changeIndexFiles(p.groups[g], g != changesStaged) }))
		}
	})
}

func (a *App) changeFolder(r changePanelRow) {
	p, n := &a.changePanel, r.node
	fold := p.root + "\x00" + changeGroupNames[r.group] + "\x00" + n.Path
	e := ui.ButtonBase().Key("folder").Label(Tf("Folder %s", n.Path)).Style(s.Height(24), s.Width(s.Fill), s.Padding(0, 8, 0, 6+float32(n.Depth)*14), s.Gap(6))
	e.Children(func() {
		chev := icon("chevron").Style(s.Width(11), s.Height(11), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}))
		if !a.changeFolds[fold] || strings.TrimSpace(p.query) != "" {
			chev.Style(s.Rotate(90))
		}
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
		}))
	}).OnClick(modelAction(func() { a.changeFolds[fold] = !a.changeFolds[fold]; a.foldsChanged++ }))
	contextMenu(e, func(m *ui.Menu) {
		if r.group == changesConflict {
			return
		}
		label := T("Stage folder")
		if r.group == changesStaged {
			label = T("Unstage folder")
		}
		m.Item(label).Disabled(a.gitWriting()).OnClick(modelAction(func() {
			var files []gitrepo.Change
			for _, ch := range p.groups[r.group] {
				if strings.HasPrefix(ch.Path, n.Path+"/") {
					files = append(files, ch)
				}
			}
			a.changeIndexFiles(files, r.group != changesStaged)
		}))
	})
}

func (a *App) changeFileMenu(m *ui.Menu, ch gitrepo.Change, group int) {
	c := ui.Current()
	{
		label := Tf("Stage %s", ch.Path)
		if group == changesStaged {
			label = Tf("Unstage %s", ch.Path)
		} else if group == changesConflict {
			label = Tf("Mark %s as resolved", ch.Path)
		}
		m.Item(label).Disabled(a.gitWriting()).OnClick(modelAction(func() {
			a.changeIndex(ch, group != changesStaged)
		}))
	}
	m.Item(T("Open file")).Disabled(ch.Worktree == "D" || ch.Index == "D" && ch.Worktree == " ").OnClick(modelAction(func() {
		top := a.gitTop
		if top == "" {
			top = a.root
		}
		a.openDocument(filepath.Join(top, filepath.FromSlash(ch.Path)), filepath.Base(ch.Path), nil)
	}))
	m.Item(T("Copy relative path")).OnClick(modelAction(func() {
		c.WriteClipboard(ch.Path)
	}))
}

func (a *App) changeIndexFiles(files []gitrepo.Change, stage bool) {
	if a.gitWriting() || a.root == "" || len(files) == 0 {
		return
	}
	root := a.root
	a.gitMutation = "index"
	go func() {
		err := gitrepo.ChangeIndex(a.ctx, root, files, stage)
		a.post(func() {
			a.gitMutation = ""
			if err != nil {
				a.notify(err.Error())
			}
			if workspace.SamePath(root, a.root) {
				a.loadGit()
			}
		})
	}()
}
