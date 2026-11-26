package desktop

import (
	"context"
	"path/filepath"
	"sync"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui/editor"
)

// Staged files compare HEAD to the index; unstaged files compare the index
// to the editable working copy. Never show later edits as part of a commit.
func (a *App) openChangeDiff(ch gitrepo.Change, staged bool) {
	root := a.root
	a.previewRequest++
	request := a.previewRequest
	go func() {
		top, err := gitrepo.Toplevel(a.ctx, root)
		if !staged {
			a.post(func() {
				if request != a.previewRequest || root != a.root {
					return
				}
				if err != nil {
					a.notify(err.Error())
					return
				}
				path := filepath.Join(top, filepath.FromSlash(ch.Path))
				if ch.Conflicted() {
					a.openDocument(path, filepath.Base(ch.Path), nil)
					return
				}
				base := func(ctx context.Context) (string, error) {
					if ch.Index == "?" || ch.Index == "D" {
						return "", nil
					}
					path := ch.Path
					if ch.Worktree == "R" && ch.Original != "" {
						path = ch.Original
					}
					return gitrepo.Show(ctx, top, "", path)
				}
				a.openDocument(path, filepath.Base(ch.Path)+" · "+T("Unstaged changes"), base)
			})
			return
		}
		var before, after string
		if err == nil {
			var oldErr, newErr error
			var wg sync.WaitGroup
			wg.Add(1)
			go func() { defer wg.Done(); before, oldErr = baseText(top, "HEAD", ch)(a.ctx) }()
			if ch.Index != "D" {
				after, newErr = gitrepo.Show(a.ctx, top, "", ch.Path)
			}
			wg.Wait()
			for _, e := range []error{oldErr, newErr, workspace.TextOnly(before), workspace.TextOnly(after)} {
				if err == nil {
					err = e
				}
			}
		}
		a.post(func() {
			if request != a.previewRequest || root != a.root {
				return
			}
			if err != nil {
				a.notify(err.Error())
				return
			}
			d := a.newDocument(workspace.File{Path: filepath.Join(top, filepath.FromSlash(ch.Path)), Text: after})
			d.rev, d.revPath = "index", ch.Path
			d.state.ReadOnly = true
			old := editor.NewBuffer(before)
			old.SetLanguage(d.state.Buffer.Language())
			a.showDocument(&preview{Title: filepath.Base(ch.Path) + " · " + T("Staged changes"), Doc: d, Changes: &editor.DiffState{Old: old, New: d.state.Buffer}})
		})
	}()
}
