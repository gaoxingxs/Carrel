package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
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
	// autoSaved is the version auto save last waited on.
	autoSaved     uint64
	autoSaveTimer *time.Timer
	// rev is the commit a file is shown as, to read: not the file on disk;
	// revPath its path in the repository.
	rev, revPath string
	// A Markdown file shows as it reads, from text taken from the buffer
	// as it changes, unless source.
	source  bool
	md      *markdown.Options
	mdText  string
	mdTaken uint64
	// pic: an image file, shown rather than edited.
	pic *picture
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
	d.state.Indent = editor.IndentDetect
	d.state.ReadOnly = f.Missing
	d.state.Label = filepath.Base(f.Path)
	d.source = a.state.MarkdownSource
	return d
}

func isMarkdown(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

// markdownView shows d as it reads.
func (a *App) markdownView(c *ui.Context, d *document) {
	if d.md == nil {
		d.md = &markdown.Options{LoadImage: markdown.FileImages(filepath.Dir(d.Path)), OnLink: func(url string) { a.followLink(d, url) }}
		d.md.EnableFrontmatter()
		d.mdTaken = ^uint64(0)
	}
	if d.md.Theme == nil {
		d.md.Theme = &markdown.Theme{}
	}
	d.md.Theme.CodeFont = a.monoFont()
	if v := d.state.Buffer.Version(); v != d.mdTaken {
		d.mdText, d.mdTaken = d.state.Buffer.String(), v
	}
	ui.Scroll(c.Key("markdown")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).Padding(16, 32, 40, 32).MaxWidth(880).Children(func() {
			markdown.View(c, d.mdText, d.md)
		})
	})
}

// followLink opens a link of a Markdown file: a heading of it, a page in
// the browser, or a file beside it here.
func (a *App) followLink(d *document, url string) {
	if strings.HasPrefix(url, "#") {
		d.md.Anchor = url
		d.md.AnchorVersion++
		return
	}
	raw, frag, _ := strings.Cut(url, "#")
	name, ok := linkName(raw)
	if !ok {
		go func() { _ = mygo.Shell.OpenExternal(url) }()
		return
	}
	name, line, col := splitPlace(name)
	if line == 0 && frag != "" {
		line, col = parseFragmentPlace(frag)
	}
	bases := []string{filepath.Dir(d.Path)}
	if p := a.state.Project(a.state.ActiveProject); p != nil {
		bases = append(bases, p.Root)
		bases = append(bases, p.Extra...)
	}
	go func() {
		path := resolveDirect(name, bases)
		if path == "" {
			a.post(func() { a.notify(Tf("Couldn't find %s", name)) })
			return
		}
		t := targetOf(path, line, col)
		a.post(func() { a.openTarget(t) })
	}()
}

// openDocument shows a file in the editor, or its changes against old when
// old is given, reading it off the UI thread unless it is open already.
func (a *App) openDocument(path, title string, old func(ctx context.Context) (string, error)) {
	a.openDocumentAt(path, title, old, nil)
}

// openDocumentAt is openDocument with the caret put at a place, when given.
func (a *App) openDocumentAt(path, title string, old func(ctx context.Context) (string, error), at *editor.Pos) {
	a.openDocumentRange(path, title, old, at, 0)
}

// openDocumentRange is openDocumentAt that also selects n bytes from the
// place, as a search result shows its match.
func (a *App) openDocumentRange(path, title string, old func(ctx context.Context) (string, error), at *editor.Pos, n int) {
	if old == nil && isPicture(path) {
		a.openPicture(path, title)
		return
	}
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
			a.showDocument(p)
			if at != nil {
				d.state.GoTo(*at)
				if n > 0 {
					from := d.state.Cursor()
					d.state.Select(from, from+n)
				}
			}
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

// docsShown is what shows documents, which releaseDocuments looks at
// again when it changes.
type docsShown struct {
	front, popup *preview
	tabs         int
}

// releaseDocuments forgets the documents neither shown nor edited, as what
// shows them changes.
func (a *App) releaseDocuments() {
	now := docsShown{a.preview, a.popup, len(a.fileTabs)}
	if now == a.shown {
		return
	}
	a.shown = now
	for path, d := range a.docs {
		if !d.dirty() && !d.saving && !a.docShown(d) {
			delete(a.docs, path)
		}
	}
}

// docShown: a tab, the popup or the center shows d.
func (a *App) docShown(d *document) bool {
	return a.preview != nil && a.preview.Doc == d || a.popup != nil && a.popup.Doc == d || a.docInTab(d)
}

// autoSaveDelay is how long typing pauses before auto save writes.
const autoSaveDelay = time.Second

// autoSave saves each document as typing pauses, with auto save on. It
// skips one changed on disk under the edits, which then waits for the
// person, as without auto save.
func (a *App) autoSave() {
	if !a.state.AutoSave || a.sessionEnding {
		return
	}
	for _, d := range a.docs {
		v := d.state.Buffer.Version()
		if v == d.autoSaved || d.saving || d.stale || d.state.ReadOnly || !d.dirty() {
			continue
		}
		d.autoSaved = v
		if d.autoSaveTimer != nil {
			d.autoSaveTimer.Reset(autoSaveDelay)
			continue
		}
		doc := d
		doc.autoSaveTimer = time.AfterFunc(autoSaveDelay, func() {
			a.post(func() {
				if a.state.AutoSave && a.docs[doc.Path] == doc && doc.state.Buffer.Version() == doc.autoSaved && !doc.stale {
					a.writeDocument(doc, false, true)
				}
			})
		})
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

func (a *App) saveDocument(d *document, force bool) { a.writeDocument(d, force, false) }

// writeDocument saves d, over what changed on disk with force. Auto save
// does not ask over a change on disk: the edits wait, marked.
func (a *App) writeDocument(d *document, force, auto bool) {
	if d == nil || d.saving || d.state.ReadOnly || a.worktrees.Busy || a.taskMergeBusy() || a.sessionEnding {
		return
	}
	d.saving = true
	snap := d.state.Buffer.Snapshot()
	since := d.file
	go func() {
		f, err := workspace.WriteFile(d.Path, snap, since, force)
		a.post(func() {
			d.saving = false
			if errors.Is(err, workspace.ErrChanged) && auto {
				d.stale = true
				return
			}
			if errors.Is(err, workspace.ErrChanged) {
				a.ask(Tf("%s was changed by another program. Overwrite it with yours?", filepath.Base(d.Path)), func() { a.saveDocument(d, true) })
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
			if d.pic != nil {
				// An image an agent wrote again shows as it is now.
				pic, err := readPictureFile(d.Path)
				a.post(func() {
					if err == nil && d.file.Same(since) {
						pic.zoom = d.pic.zoom
						d.file, d.pic = now, pic
					}
				})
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

// closePreview goes back to the terminal from text shown to read.
func (a *App) closePreview() {
	a.preview = nil
	a.previewRequest++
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
	if d.pic != nil {
		a.pictureView(c, p)
		return
	}
	font := ui.Font{Family: a.monoFont(), Size: max(12, a.state.FontSize-1)}
	popup := p == a.popup
	header := ui.Row(c).Height(34).Shrink(0).Padding(0, 4, 0, 12).Gap(8)
	// Keep the header above the editor, but build the diff before reading
	// Stats: DiffView registers the window that receives its background
	// comparison. Stats on an unseen buffer would compare synchronously.
	if p.Changes != nil {
		p.Changes.Font, p.Changes.Theme, p.Changes.Wrap = font, a.codeTheme(), a.state.WordWrap
		editor.DiffView(c, p.Changes).Grow(1).FillWidth().MinHeight(0)
	} else if isMarkdown(d.Path) && !d.source {
		a.markdownView(c, d)
	} else {
		d.state.Font, d.state.Theme, d.state.SoftWrap = font, a.codeTheme(), a.state.WordWrap
		editor.View(c, &d.state).Grow(1).FillWidth().MinHeight(0)
	}
	header.Children(func() {
		if popup {
			fileGlyph(c, d.Path, 14)
			ui.Text(c, p.Title).FontSize(textBody).FontWeight(600).SingleLine().Shrink(0)
		}
		shown := a.shortPath(d.Path)
		if d.revPath != "" {
			shown = d.revPath
		}
		ui.Text(c, shown).Font(a.monoFont()).FontSize(textSmall).TextColor(faint).SingleLine().Shrink(1).MinWidth(0).Tooltip(d.Path)
		if d.dirty() {
			ui.Box(c).Size(7, 7).Radius(4).Background(muted).Shrink(0).Tooltip(T("Unsaved"))
		}
		if d.stale {
			ui.Text(c, T("Changed on disk")).FontSize(textSmall).TextColor(yellow).Shrink(0)
		}
		ui.Box(c).Grow(1)
		if p.Changes != nil {
			if added, deleted := p.Changes.Stats(); added+deleted > 0 {
				ui.Textf(c, "+%d", added).FontSize(textSmall).TextColor(green).Font(a.monoFont())
				ui.Textf(c, "-%d", deleted).FontSize(textSmall).TextColor(red).Font(a.monoFont())
			}
			iconButton(c, "diff-layout", "split", T("Side by side or inline")).Size(26, 26).OnClick(func() {
				if p.Changes.Layout == editor.DiffSplit {
					p.Changes.Layout = editor.DiffUnified
				} else {
					p.Changes.Layout = editor.DiffSplit
				}
			})
		}
		if p.Changes == nil && isMarkdown(d.Path) {
			ic, label := "code", T("Show source")
			if d.source {
				ic, label = "eye", T("Show preview")
			}
			iconButton(c, "markdown-mode", ic, label).Size(26, 26).OnClick(func() {
				d.source = !d.source
				a.state.MarkdownSource = d.source
				a.save()
			})
		}
		if d.rev != "" {
			label, hint := d.rev, T("The commit's version, read-only")
			if d.rev == "index" {
				label, hint = T("Staged changes"), T("Staged version, read-only")
			}
			ui.Text(c, label).Font(a.monoFont()).FontSize(textSmall).TextColor(accentInk).Tooltip(hint)
		} else if d.state.ReadOnly {
			ui.Text(c, T("Deleted")).FontSize(textSmall).TextColor(faint)
		} else if d.dirty() && (!a.state.AutoSave || d.stale) {
			button(c, "save", T("Save")).Height(heightSmall).Tooltip(cmdShortcut("S")).OnClick(func() { a.saveDocument(d, false) })
		}
		if popup {
			a.openDocumentButton(c, d)
			iconButton(c, "popup-close", "close", Tf("Close %s", p.Title)).Size(26, 26).OnClick(a.closePopup)
		}
	})
}

// Open the saved file through the OS association. A commit snapshot has no
// matching file on disk, so it must not silently open the working copy.
func (a *App) openDocumentButton(c *ui.Context, d *document) {
	if d.rev != "" {
		return
	}
	b := iconButton(c, "open-default", "external", T("Open with default app")).Size(26, 26).
		Disabled(d.file.Missing || d.Path == "").OnClick(func() {
		a.openTarget(linkTarget{Path: d.Path, System: true})
	})
	if d.dirty() {
		b.Tooltip(T("Open the saved file with the default app"))
	}
}

// shortPath is a file's path within the project, or its full path when it
// lies outside.
func (a *App) shortPath(path string) string {
	if p := a.currentProject(); p != nil {
		for _, root := range p.Roots() {
			if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
				if root != p.Root {
					rel = filepath.Join(filepath.Base(root), rel)
				}
				return filepath.ToSlash(rel)
			}
		}
	}
	return path
}
