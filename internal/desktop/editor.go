package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"agentdesk/internal/gitrepo"
	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// A document is a file open to edit. One with unsaved edits stays while the
// center shows other things, and opening its file again brings it back.
type document struct {
	Path  string
	file  workspace.File // the file as last read or written
	state editor.State
	// stale: the file changed on disk under unsaved edits.
	stale  bool
	saving bool
	// The buffer's version modified was checked at, as Modified compares
	// whole texts.
	checked  uint64
	modified bool
}

func (d *document) dirty() bool {
	if v := d.state.Buffer.Version(); v != d.checked {
		d.checked, d.modified = v, d.state.Buffer.Modified()
	}
	return d.modified
}

// markSaved makes the text of version v the saved one, unless typed past.
func (d *document) markSaved(v uint64) {
	if d.state.Buffer.Version() == v {
		d.state.Buffer.MarkSaved()
	}
	d.checked = ^uint64(0)
}

func (a *App) newDocument(f workspace.File) *document {
	d := &document{Path: f.Path, file: f, checked: ^uint64(0)}
	d.state.Buffer = editor.NewBuffer(f.Text)
	d.state.Buffer.SetLanguage(editor.LanguageFor(filepath.Base(f.Path)))
	d.state.ReadOnly = f.Missing
	d.state.Label = filepath.Base(f.Path)
	return d
}

// openDocument shows a file in the editor, or its changes against old when
// old is given, reading it off the UI thread unless it is open already.
func (a *App) openDocument(path, title string, old func(ctx context.Context) (string, error)) {
	a.previewRequest++
	req := a.previewRequest
	open := a.docs[path]
	go func() {
		var (
			f       workspace.File
			base    string
			err     error
			baseErr error
			wg      sync.WaitGroup
		)
		if old != nil {
			// Git starts slowly on Windows: read the file while it runs.
			wg.Add(1)
			go func() { defer wg.Done(); base, baseErr = old(a.ctx) }()
		}
		if open == nil {
			f, err = workspace.ReadFile(path)
		}
		wg.Wait()
		if err == nil && baseErr != nil {
			err = baseErr
		}
		if err == nil && old != nil {
			err = workspace.TextOnly(base)
		}
		a.post(func() {
			if req != a.previewRequest {
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			d := a.docs[path]
			if d == nil {
				d = a.newDocument(f)
				a.docs[path] = d
				a.watchDocument(path)
			}
			p := &preview{Title: title, Doc: d}
			if old != nil {
				before := editor.NewBuffer(base)
				before.SetLanguage(d.state.Buffer.Language())
				p.Changes = &editor.DiffState{Old: before, New: d.state.Buffer, Editable: !d.file.Missing, HunkActions: !d.file.Missing}
			}
			a.preview = p
		})
	}()
}

// watchDocument has the project's watcher see the file's folder, so that
// writes by an agent reload it.
func (a *App) watchDocument(path string) {
	if w := a.watch; w != nil {
		go func() { _ = w.Add(filepath.Dir(path)) }()
	}
}

// releaseDocuments forgets the documents neither shown nor edited, as the
// center changes.
func (a *App) releaseDocuments() {
	var shown *document
	if a.preview != nil {
		shown = a.preview.Doc
	}
	if shown == a.shownDoc {
		return
	}
	a.shownDoc = shown
	for path, d := range a.docs {
		if d != shown && !d.dirty() && !d.saving {
			delete(a.docs, path)
		}
	}
}

// unsaved counts the documents with edits not yet saved.
func (a *App) unsaved() int {
	n := 0
	for _, d := range a.docs {
		if d.dirty() {
			n++
		}
	}
	return n
}

func (a *App) saveDocument(d *document, force bool) {
	if d == nil || d.saving || d.state.ReadOnly {
		return
	}
	d.saving = true
	snap := d.state.Buffer.Snapshot()
	since := d.file
	go func() {
		f, err := workspace.WriteFile(d.Path, snap, since, force)
		a.post(func() {
			d.saving = false
			if errors.Is(err, workspace.ErrChanged) {
				a.ask(filepath.Base(d.Path)+" 已被其他程序修改。用你的版本覆盖？", func() { a.saveDocument(d, true) })
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			d.file, d.stale = f, false
			d.markSaved(snap.Version())
		})
	}()
}

// checkDocuments reloads documents whose files changed on disk, unless
// they have unsaved edits, which are kept and marked.
func (a *App) checkDocuments() {
	for _, d := range a.docs {
		if d.saving {
			continue
		}
		d, since := d, d.file
		go func() {
			now, err := workspace.Stat(d.Path)
			if err != nil || now.Same(since) {
				return
			}
			f, err := workspace.ReadFile(d.Path)
			a.post(func() {
				if err != nil || !d.file.Same(since) || d.saving {
					return
				}
				if d.dirty() {
					d.stale = true
					return
				}
				d.file = f
				d.state.Buffer.Reset(f.Text)
				d.state.ReadOnly = f.Missing
				d.checked = ^uint64(0)
			})
		}()
	}
}

// closePreview goes back to the terminal, asking first before dropping
// unsaved edits.
func (a *App) closePreview() {
	if p := a.preview; p != nil && p.Doc != nil && p.Doc.dirty() {
		d := p.Doc
		a.ask("放弃 "+filepath.Base(d.Path)+" 未保存的修改？", func() {
			delete(a.docs, d.Path)
			if a.preview == p {
				a.preview = nil
			}
		})
		return
	}
	a.preview = nil
	a.previewRequest++
}

// openDiff shows a file's changes since HEAD, the file editable.
func (a *App) openDiff(ch gitrepo.Change) {
	root := a.root
	go func() {
		top, err := gitrepo.Toplevel(a.ctx, root)
		a.post(func() {
			if err != nil {
				a.notify(err.Error())
				return
			}
			path := filepath.Join(top, filepath.FromSlash(ch.Path))
			name := filepath.Base(ch.Path)
			if ch.Index == "?" {
				a.openDocument(path, name, nil)
				return
			}
			a.openDocument(path, name+" · 变更", baseText(top, "HEAD", ch))
		})
	}()
}

// baseText reads what a change started from: nothing for a file added.
func baseText(root, rev string, ch gitrepo.Change) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if ch.Index == "A" || ch.Index == "?" {
			return "", nil
		}
		path := ch.Path
		if ch.Original != "" {
			path = ch.Original
		}
		return gitrepo.Show(ctx, root, rev, path)
	}
}

// codeTheme colors code as the window: the terminal's ground, the
// palette's changes.
func (a *App) codeTheme() *editor.Theme {
	if a.code == nil || a.codeFor != a.theme {
		t := editor.DefaultTheme(a.theme)
		t.Background = bgCenter
		t.Cursor = accent
		t.Added, t.Deleted, t.Modified = green, red, yellow
		a.code, a.codeFor = t, a.theme
	}
	return a.code
}

func (a *App) documentView(c *ui.Context, p *preview) {
	d := p.Doc
	font := ui.Font{Family: a.monoFont(), Size: max(12, a.state.FontSize-1)}
	ui.Row(c).Height(36).Shrink(0).Padding(0, 8, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		icon(c, "file").Size(14, 14).TextColor(fileColor(d.Path))
		ui.Text(c, p.Title).FontSize(12).SingleLine().Shrink(1).Tooltip(d.Path)
		if d.dirty() {
			ui.Box(c).Size(7, 7).Radius(4).Background(muted).Tooltip("未保存")
		}
		if d.stale {
			ui.Text(c, "磁盘上已更改").FontSize(11).TextColor(yellow)
		}
		ui.Box(c).Grow(1)
		if p.Changes != nil {
			if added, deleted := p.Changes.Stats(); added+deleted > 0 {
				ui.Textf(c, "+%d", added).FontSize(11).TextColor(green).Font(a.monoFont())
				ui.Textf(c, "-%d", deleted).FontSize(11).TextColor(red).Font(a.monoFont())
			}
			iconButton(c, "diff-layout", "split", "并排 / 合并").OnClick(func() {
				if p.Changes.Layout == editor.DiffSplit {
					p.Changes.Layout = editor.DiffUnified
				} else {
					p.Changes.Layout = editor.DiffSplit
				}
			})
		}
		if d.state.ReadOnly {
			ui.Text(c, "已删除").FontSize(11).TextColor(faint)
		} else if d.dirty() {
			button(c, "save", "保存").Height(26).Tooltip(cmdShortcut("S")).OnClick(func() { a.saveDocument(d, false) })
		}
		iconButton(c, "preview-close", "close", "返回终端").OnClick(a.closePreview)
	})
	if p.Changes != nil {
		p.Changes.Font, p.Changes.Theme = font, a.codeTheme()
		editor.DiffView(c, p.Changes).Grow(1).FillWidth().MinHeight(0)
		return
	}
	d.state.Font, d.state.Theme = font, a.codeTheme()
	editor.View(c, &d.state).Grow(1).FillWidth().MinHeight(0)
}
