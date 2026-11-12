package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentdesk/internal/workspace"
	"github.com/fsnotify/fsnotify"
)

// Watch roots, expanded folders and Git metadata, without recursive scanning
// or idle polling of dependency trees.
func (a *App) resetWatch(p workspace.Project) {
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
	go func() {
		for _, root := range p.Roots() {
			_ = w.Add(root)
			gitDir := filepath.Join(root, ".git")
			if info, err := os.Stat(gitDir); err == nil && !info.IsDir() {
				if b, err := os.ReadFile(gitDir); err == nil && strings.HasPrefix(string(b), "gitdir: ") {
					gitDir = strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir: "))
					if !filepath.IsAbs(gitDir) {
						gitDir = filepath.Join(root, gitDir)
					}
				}
			}
			_ = w.Add(gitDir)
			_ = w.Add(filepath.Join(gitDir, "refs", "heads"))
		}
		// Events settle for 450 ms, but continuous writes, such as an agent
		// at work, still refresh at least every 2 s.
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
			case <-a.ctx.Done():
				return
			}
		}
	}()
}
