package desktop

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// commitView is a commit opened from the graph: its message and the files
// it changed, read from the repository the graph was.
type commitView struct {
	Commit  gitrepo.Commit
	Root    string // the folder the graph read
	Top     string // its repository's root
	Detail  gitrepo.CommitDetail
	Loading bool
	Err     string
	tree    changeRows
	list    listView
}

// openCommit shows a commit in the graph panel, reading its files off the
// UI thread.
func (a *App) openCommit(c gitrepo.Commit) {
	cv := &commitView{Commit: c, Root: a.root, Loading: true}
	a.commit = cv
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		top, err := gitrepo.Toplevel(ctx, cv.Root)
		var d gitrepo.CommitDetail
		if err == nil {
			d, err = gitrepo.ReadCommit(ctx, cv.Root, c)
		}
		a.post(func() {
			cv.Loading, cv.Top, cv.Detail = false, top, d
			if err != nil {
				cv.Err = err.Error()
			}
		})
	}()
}

// openCommitDiff shows what a commit changed in a file, from its first
// parent: both sides as Git has them, to read.
func (a *App) openCommitDiff(cv *commitView, ch gitrepo.Change) {
	c := cv.Commit
	a.previewRequest++
	req := a.previewRequest
	go func() {
		var before, after string
		var beforeErr, afterErr error
		var wg sync.WaitGroup
		if ch.Index != "A" && len(c.Parents) > 0 {
			old := ch.Path
			if ch.Original != "" {
				old = ch.Original
			}
			wg.Add(1)
			go func() { defer wg.Done(); before, beforeErr = gitrepo.Show(a.ctx, cv.Root, c.Parents[0], old) }()
		}
		if ch.Index != "D" {
			after, afterErr = gitrepo.Show(a.ctx, cv.Root, c.Hash, ch.Path)
		}
		wg.Wait()
		err := beforeErr
		for _, e := range []error{afterErr, workspace.TextOnly(before), workspace.TextOnly(after)} {
			if err == nil {
				err = e
			}
		}
		a.post(func() {
			if req != a.previewRequest {
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			d := &document{Path: filepath.Join(cv.Top, filepath.FromSlash(ch.Path)), rev: c.Short, revPath: ch.Path, checked: ^uint64(0)}
			d.state.Buffer = editor.NewBuffer(after)
			d.state.Buffer.SetLanguage(editor.LanguageFor(path.Base(ch.Path)))
			d.state.ReadOnly = true
			d.state.Label = path.Base(ch.Path)
			old := editor.NewBuffer(before)
			old.SetLanguage(d.state.Buffer.Language())
			a.showDocument(&preview{Title: path.Base(ch.Path) + " · " + c.Short, Doc: d, Changes: &editor.DiffState{Old: old, New: d.state.Buffer}})
		})
	}()
}

// commitPanel is a commit's message and who made it when, above the files
// it changed.
func (a *App) commitPanel(cv *commitView) {
	c := ui.Current()
	cm := cv.Commit
	ui.Row().Key("commit-bar").Style(s.Height(30), s.NoShrink(true), s.Padding(0, 10, 0, 2), s.Gap(4)).Children(func() {
		iconButton("commit-back", "back", T("Back to the graph")).Style(s.Width(26), s.Height(26)).OnClick(modelAction(func() { a.commit = nil }))
		a.hashButton(cm.Hash, cm.Short, c.Now())
		ui.Spacer()
		ui.Text(cm.Time.Format("2006-01-02 15:04")).Style(themeStyle(func() s.Attr {
			return s.FontSize(textMicro)
		}), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}), s.SingleLine(true))
	})
	modelSection(func() any { return []any{cv.Loading, cv.Detail, cv.Err, a.state.ChangesTree} }, func() {
		subject, body := cm.Subject, ""
		if msg := cv.Detail.Message; msg != "" {
			subject, body, _ = strings.Cut(msg, "\n")
			body = strings.TrimSpace(body)
		}
		ui.Column().Key("commit-head").Style(s.NoShrink(true), s.Padding(2, 12, 10, 12), s.Gap(6), themeStyle(func() s.Attr {
			return s.BorderColor(border)
		}), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(subject).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}), s.FontWeight(600)).Selectable()
			if body != "" {
				ui.ScrollView().Key("commit-body").Style(s.MaxHeight(150)).Children(func() {
					ui.Text(body).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					})).Selectable()
				})
			}
			ui.Row().Style(s.Gap(8), s.Margin(2, 0, 0, 0)).Children(func() {
				initial := "?"
				if r := []rune(cm.Author); len(r) > 0 {
					initial = strings.ToUpper(string(r[0]))
				}
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), themeStyle(func() s.Attr {
					return s.Background(primary.step(4))
				}), s.NoShrink(true)).Children(func() {
					ui.Text(initial).Style(themeStyle(func() s.Attr {
						return s.FontSize(textMicro)
					}), s.FontWeight(600), themeStyle(func() s.Attr {
						return s.TextColor(accentInk)
					}))
				})
				ui.Text(cm.Author).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(cv.Detail.Email)
				if len(cm.Parents) > 1 {
					ui.Text(T("Merge")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textMicro)
					}), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), s.Padding(0, 5), s.Radius(radiusSmall), s.BorderWidth(1), themeStyle(func() s.Attr {
						return s.BorderColor(border)
					}), s.NoShrink(true))
				}
			})
			if refs := gitrepo.ParseRefs(cm.Refs); len(refs) > 0 {
				ui.Row().Key("refs").Style(s.Wrap(true), s.Gap(4)).Children(func() {
					for k, r := range refs {
						refChip(k, r)
					}
				})
			}
		})
		switch {
		case cv.Loading:
			a.emptyPanel("refresh", T("Reading commits…"))
		case cv.Err != "":
			a.problemPanel("branch", T("Couldn't read this commit"), cv.Err, nil)
		case len(cv.Detail.Files) == 0:
			a.emptyPanel("check", T("No files changed"))
		default:
			files := cv.Detail.Files
			row := func(ch gitrepo.Change, indent float32) {
				ui.Row().Key(ch.Path).Style(s.Height(26), s.Padding(0, 4)).Children(func() {
					a.changeLine(ch, ch.Index, indent).OnClick(modelAction(func() { a.openCommitDiff(cv, ch) }))
				})
			}
			if a.state.ChangesTree {
				a.changeTreeView("commit-tree", "commit:"+cm.Hash, &cv.tree, &cv.list, files, row)
				return
			}
			cv.list.Key = func(i int) any { return files[i].Path }
			indexedList(
				&cv.list, func() int {
					return len(files)
				}, func(i int) {
					ch := files[i]
					ui.Row().Key(ch.Path).Style(s.Height(heightRow), s.Padding(0, 4)).Children(func() {
						a.changeRow(ch, ch.Index).OnClick(modelAction(func() { a.openCommitDiff(cv, ch) }))
					})
				}).Key("commit-files").
				Style(s.Grow(1), s.Padding(4, 0))
		}
	})
}
