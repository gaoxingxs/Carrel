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
	list    ui.ListState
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
func (a *App) commitPanel(c *ui.Context, cv *commitView) {
	cm := cv.Commit
	ui.Row(c.Key("commit-bar")).Height(30).Shrink(0).Padding(0, 10, 0, 2).Gap(4).Children(func() {
		iconButton(c, "commit-back", "back", T("Back to the graph")).Size(26, 26).OnClick(func() { a.commit = nil })
		a.hashButton(c, cm.Hash, cm.Short, c.Now())
		ui.Spacer(c)
		ui.Text(c, cm.Time.Format("2006-01-02 15:04")).FontSize(textMicro).TextColor(faint).SingleLine()
	})
	subject, body := cm.Subject, ""
	if msg := cv.Detail.Message; msg != "" {
		subject, body, _ = strings.Cut(msg, "\n")
		body = strings.TrimSpace(body)
	}
	ui.Column(c.Key("commit-head")).Shrink(0).Padding(2, 12, 10, 12).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(border).Children(func() {
		ui.Text(c, subject).FontSize(textLabel).FontWeight(600).Selectable()
		if body != "" {
			ui.Scroll(c.Key("commit-body")).MaxHeight(150).Children(func() {
				ui.Text(c, body).FontSize(textSmall).TextColor(muted).Selectable()
			})
		}
		ui.Row(c).Gap(8).Margin(2, 0, 0, 0).Children(func() {
			initial := "?"
			if r := []rune(cm.Author); len(r) > 0 {
				initial = strings.ToUpper(string(r[0]))
			}
			ui.Box(c).Size(18, 18).Radius(9).Center().Background(primary.step(4)).Shrink(0).Children(func() {
				ui.Text(c, initial).FontSize(textMicro).FontWeight(600).TextColor(accentInk)
			})
			ui.Text(c, cm.Author).FontSize(textSmall).SingleLine().Shrink(1).MinWidth(0).Tooltip(cv.Detail.Email)
			if len(cm.Parents) > 1 {
				ui.Text(c, T("Merge")).FontSize(textMicro).TextColor(faint).Padding(0, 5).Radius(radiusSmall).Border(1, border).Shrink(0)
			}
		})
		if refs := gitrepo.ParseRefs(cm.Refs); len(refs) > 0 {
			ui.Row(c.Key("refs")).Wrap().Gap(4).Children(func() {
				for k, r := range refs {
					refChip(c, k, r)
				}
			})
		}
	})
	switch {
	case cv.Loading:
		a.emptyPanel(c, "refresh", T("Reading commits…"))
	case cv.Err != "":
		a.problemPanel(c, "branch", T("Couldn't read this commit"), cv.Err, nil)
	case len(cv.Detail.Files) == 0:
		a.emptyPanel(c, "check", T("No files changed"))
	default:
		files := cv.Detail.Files
		row := func(ch gitrepo.Change, indent float32) {
			ui.Row(c.Key(ch.Path)).Height(26).Padding(0, 4).Children(func() {
				a.changeLine(c, ch, ch.Index, indent).OnClick(func() { a.openCommitDiff(cv, ch) })
			})
		}
		if a.state.ChangesTree {
			a.changeTreeView(c, "commit-tree", "commit:"+cm.Hash, &cv.tree, &cv.list, files, row)
			return
		}
		cv.list.Key = func(i int) any { return files[i].Path }
		ui.List(c.Key("commit-files"), &cv.list, len(files), func(i int) {
			ch := files[i]
			ui.Row(c.Key(ch.Path)).Height(heightRow).Padding(0, 4).Children(func() {
				a.changeRow(c, ch, ch.Index).OnClick(func() { a.openCommitDiff(cv, ch) })
			})
		}).Grow(1).Padding(4, 0)
	}
}
