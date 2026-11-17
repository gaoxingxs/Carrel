package desktop

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/fsnotify/fsnotify"
)

// Watch roots, expanded folders and Git metadata, without recursive scanning
// or idle polling of dependency trees.
func (a *App) resetWatch(p workspace.Project) {
	a.watchReady = false
	if a.watchCancel != nil {
		a.watchCancel()
	}
	if a.watch != nil {
		_ = a.watch.Close()
		a.watch = nil
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		a.notify(T("Watching files is unavailable; refresh by hand"))
		return
	}
	a.watch = w
	ctx, cancel := context.WithCancel(a.ctx)
	a.watchCancel = cancel
	go func() {
		seen := map[string]bool{}
		add := func(path string) {
			if !seen[path] {
				seen[path] = true
				_ = w.Add(path)
			}
		}
		// Only Git ref directories are recursive, never source/dependency
		// trees. Bound subscriptions even in a repository with many refs.
		var refs []string
		refDirs := 0
		addRefs := func(root string) {
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil || refDirs >= 256 {
					return fs.SkipAll
				}
				if err == nil && d.IsDir() && !seen[path] {
					add(path)
					refDirs++
				}
				return nil
			})
		}
		for _, root := range p.Roots() {
			if ctx.Err() != nil {
				return
			}
			add(root)
			local, common, err := gitrepo.GitDirs(ctx, root)
			if err == nil {
				add(local)
				add(common)
				ref := filepath.Join(common, "refs")
				refs = append(refs, ref)
				addRefs(ref)
				add(filepath.Join(common, "worktrees"))
			}
		}
		// Events settle for 450 ms, but continuous writes, such as an agent
		// at work, still refresh at least every 2 s.
		a.post(func() {
			if a.watch == w {
				a.watchReady = true
			}
		})
		const settle, maxWait = 450 * time.Millisecond, 2 * time.Second
		var timer *time.Timer
		var tick <-chan time.Time
		var first time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case event, ok := <-w.Events:
				if !ok {
					return
				}
				if event.Op == fsnotify.Chmod || strings.HasSuffix(event.Name, ".lock") {
					continue
				}
				if event.Op&fsnotify.Create != 0 {
					for _, ref := range refs {
						if workspace.Within(ref, event.Name) {
							if st, err := os.Stat(event.Name); err == nil && st.IsDir() {
								addRefs(event.Name)
							}
						}
					}
				}
				if tick == nil {
					first = time.Now()
				}
				wait := min(settle, max(0, maxWait-time.Since(first)))
				if timer == nil {
					timer = time.NewTimer(wait)
				} else {
					timer.Stop()
					timer.Reset(wait)
				}
				tick = timer.C
			case <-tick:
				tick = nil
				a.post(func() {
					if a.watch == w {
						a.refresh()
					}
				})
			case _, ok := <-w.Errors:
				if !ok {
					return
				}
				a.post(func() {
					if a.watch == w {
						a.notify(T("Some file changes were missed; refresh"))
					}
				})
			case <-ctx.Done():
				return
			}
		}
	}()
}
