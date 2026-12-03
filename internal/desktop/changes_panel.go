package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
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
	list                     ui.ListState
}

func (a *App) changesToolbar(c *ui.Context) {
	p := &a.changePanel
	if p.root != a.root {
		*p = changesPanel{root: a.root}
	}
	d := a.currentCommitDraft()
	ui.Row(c.Key("changes-toolbar")).FillWidth().Height(heightControl).Shrink(0).Margin(2, 6, 6, 6).Gap(4).Children(func() {
		field := panelSearchField(c.Key("filter")).Grow(1).MinWidth(0)
		field.Children(func() {
			icon(c, "search").Size(14, 14).TextColor(faint)
			ui.TextInputBase(c.Key("query"), &p.query).Placeholder(T("Filter files")).Label(T("Filter changed files")).Grow(1).MinWidth(0).FontSize(textBody).
				OnShortcut(0, ui.KeyEscape, func() { p.query = "" })
			if p.query != "" {
				toneButton(c, "clear", T("Clear filter"), faint, func() { icon(c, "close").Size(12, 12) }).Size(22, 22).OnClick(func() { p.query = "" })
			}
		})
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
		button(c, "open-commit", label).Height(heightSmall).FontSize(textSmall).Disabled(d.Busy).OnClick(func() {
			d.Open, d.Focus = true, true
		})
		iconButton(c, "changes-more", "more", T("Change actions")).Size(26, 26).PopoverMenuButton(func(m *ui.Menu) {
			_, conflicts := stagedChanges(a.git.Changes)
			if m.Item(T("Stage all changes")).Disabled(a.gitWriting() || a.loading || len(a.git.Changes) == 0 || conflicts).Chosen() {
				a.stageAllChanges()
			}
			var staged []gitrepo.Change
			for _, ch := range a.git.Changes {
				if ch.Staged() {
					staged = append(staged, ch)
				}
			}
			if m.Item(T("Unstage all changes")).Disabled(a.gitWriting() || a.loading || len(staged) == 0).Chosen() {
				a.changeIndexFiles(staged, false)
			}
			m.Separator()
			if m.Item(T("Push…")).Disabled(a.gitWriting()).Chosen() {
				a.openPush()
			}
			if m.Item(T("Graph")).Chosen() {
				a.panel = panelGraph
			}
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

func (a *App) groupedChanges(c *ui.Context) {
	p := &a.changePanel
	rows := a.groupedChangeRows()
	if len(rows) == 0 {
		a.emptyPanel(c, "search", T("No matching files"))
		return
	}
	foldingList(c, "change-groups", &p.list, rows, func(r changePanelRow) any {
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
			a.changeGroupHeader(c, r.group)
			return
		}
		if r.node.Dir {
			a.changeFolder(c, r)
			return
		}
		ch := r.change
		status := ch.Worktree
		if r.group == changesStaged {
			status = ch.Index
		} else if r.group == changesConflict {
			status = "!"
		}
		row := ui.Row(c.Key("file")).Height(heightRow).FillWidth().MinWidth(0).Padding(0, 2).Gap(2)
		if p.tree {
			row.Height(26)
		}
		rowMotion := ui.ElementTransition{
			Position:     true,
			Duration:     220 * time.Millisecond,
			Ease:         ui.EaseInOut,
			ExitDuration: 140 * time.Millisecond,
			ExitEase:     ui.EaseInOut,
			Match:        changeFileMatch(fmt.Sprintf("%d:%s", r.group, ch.Path)),
			Enter:        &ui.Motion{},
			Exit:         &ui.Motion{},
		}
		if c.Preferences().ReduceMotion {
			rowMotion = ui.ElementTransition{
				Duration:     150 * time.Millisecond,
				ExitDuration: 150 * time.Millisecond,
				Enter:        &ui.Motion{},
				Exit:         &ui.Motion{},
			}
		}
		row.Transition(rowMotion).Children(func() {
			var e ui.Element
			if p.tree {
				e = a.changeLine(c, ch, status, 6+float32(r.node.Depth)*14)
			} else {
				e = a.changeRow(c, ch, status)
			}
			if r.group == changesStaged {
				e.Label(Tf("Staged diff %s", ch.Path))
			}
			e.OnClick(func() { a.openChangeDiff(ch, r.group == changesStaged) })
			contextMenu(e, func(m *ui.Menu) { a.changeFileMenu(c, m, ch, r.group) })
			{
				glyph, label, stage := "plus", Tf("Stage %s", ch.Path), true
				if r.group == changesStaged {
					glyph, label, stage = "minus", Tf("Unstage %s", ch.Path), false
				} else if r.group == changesConflict {
					glyph, label = "check", Tf("Mark %s as resolved", ch.Path)
				}
				b := iconButton(c, "index", glyph, label).Size(24, 24).Disabled(a.gitWriting())
				if !row.Hovered() && !b.Focused() {
					b.Opacity(0)
				}
				b.OnClick(func() { a.changeIndex(ch, stage) })
			}
		})
	}).Grow(1).MinHeight(0).Padding(0, barRoom, 4, 0)
}

func (a *App) changeGroupHeader(c *ui.Context, g int) {
	p := &a.changePanel
	ui.Row(c).FillWidth().Height(30).PaddingX(4).Children(func() {
		ui.ButtonBase(c.Key("group")).Label(T(changeGroupNames[g])).Grow(1).MinWidth(0).Height(28).Gap(6).PaddingX(4).Children(func() {
			chev := icon(c, "chevron").Size(11, 11).TextColor(faint)
			if !p.closed[g] {
				chev.Rotate(90)
			}
			col := muted
			if g == changesConflict {
				col = red
			}
			ui.Text(c, T(changeGroupNames[g])).SingleLine().FontSize(textSmall).FontWeight(600).TextColor(col).Grow(1).MinWidth(0)
			ui.Textf(c, "%d", len(p.groups[g])).FontSize(textMicro).TextColor(faint)
		}).OnClick(func() { p.closed[g] = !p.closed[g]; p.rows = nil })
		if g != changesConflict {
			glyph, label := "plus", T("Stage group")
			if g == changesStaged {
				glyph, label = "minus", T("Unstage group")
			}
			iconButton(c, "index-group", glyph, label).Size(24, 24).Disabled(a.gitWriting()).OnClick(func() { a.changeIndexFiles(p.groups[g], g != changesStaged) })
		}
	})
}

func (a *App) changeFolder(c *ui.Context, r changePanelRow) {
	p, n := &a.changePanel, r.node
	fold := p.root + "\x00" + changeGroupNames[r.group] + "\x00" + n.Path
	e := ui.ButtonBase(c.Key("folder")).Label(Tf("Folder %s", n.Path)).Height(24).FillWidth().Padding(0, 8, 0, 6+float32(n.Depth)*14).Gap(6)
	e.Children(func() {
		chev := icon(c, "chevron").Size(11, 11).TextColor(faint)
		if !a.changeFolds[fold] || strings.TrimSpace(p.query) != "" {
			chev.Rotate(90)
		}
		folderGlyph(c, n.Name, !a.changeFolds[fold], 15)
		ui.Text(c, n.Name).SingleLine().Grow(1).MinWidth(0).FontSize(textBody).TextColor(muted)
		ui.Textf(c, "%d", n.Files).FontSize(textMicro).TextColor(faint)
	}).OnClick(func() { a.changeFolds[fold] = !a.changeFolds[fold]; a.foldsChanged++ })
	contextMenu(e, func(m *ui.Menu) {
		if r.group == changesConflict {
			return
		}
		label := T("Stage folder")
		if r.group == changesStaged {
			label = T("Unstage folder")
		}
		if m.Item(label).Disabled(a.gitWriting()).Chosen() {
			var files []gitrepo.Change
			for _, ch := range p.groups[r.group] {
				if strings.HasPrefix(ch.Path, n.Path+"/") {
					files = append(files, ch)
				}
			}
			a.changeIndexFiles(files, r.group != changesStaged)
		}
	})
}

func (a *App) changeFileMenu(c *ui.Context, m *ui.Menu, ch gitrepo.Change, group int) {
	{
		label := Tf("Stage %s", ch.Path)
		if group == changesStaged {
			label = Tf("Unstage %s", ch.Path)
		} else if group == changesConflict {
			label = Tf("Mark %s as resolved", ch.Path)
		}
		if m.Item(label).Disabled(a.gitWriting()).Chosen() {
			a.changeIndex(ch, group != changesStaged)
		}
	}
	if m.Item(T("Open file")).Disabled(ch.Worktree == "D" || ch.Index == "D" && ch.Worktree == " ").Chosen() {
		top := a.gitTop
		if top == "" {
			top = a.root
		}
		a.openDocument(filepath.Join(top, filepath.FromSlash(ch.Path)), filepath.Base(ch.Path), nil)
	}
	if m.Item(T("Copy relative path")).Chosen() {
		c.WriteClipboard(ch.Path)
	}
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
