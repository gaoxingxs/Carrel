package desktop

import (
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type branchCheck struct {
	root string
	at   time.Time
}

// Read only refs, not the working tree. One worker and a 30 s cache bound
// background work even when file notifications arrive continuously.
func (a *App) refreshProjectBranches() {
	if a.branchesLoading {
		return
	}
	if a.branchChecks == nil {
		a.branchChecks = map[string]branchCheck{}
	}
	var projects []workspace.Project
	for _, p := range a.state.Projects {
		check := a.branchChecks[p.ID]
		if check.root != p.Root || time.Since(check.at) > 30*time.Second {
			projects = append(projects, p)
		}
	}
	if len(projects) == 0 {
		return
	}
	a.branchesLoading = true
	started := time.Now()
	go func() {
		branches := make(map[string]string, len(projects))
		for _, p := range projects {
			if a.ctx.Err() != nil {
				break
			}
			out, err := gitrepo.Run(a.ctx, p.Root, "symbolic-ref", "--quiet", "--short", "HEAD")
			if err == nil {
				branches[p.ID] = strings.TrimSpace(out)
			} else if out, err = gitrepo.Run(a.ctx, p.Root, "rev-parse", "--short", "HEAD"); err == nil {
				branches[p.ID] = "HEAD · " + strings.TrimSpace(out)
			}
		}
		a.post(func() {
			a.branchesLoading = false
			if a.mainBranches == nil {
				a.mainBranches = map[string]string{}
			}
			for _, p := range projects {
				current := a.state.Project(p.ID)
				if current == nil || !workspace.SamePath(current.Root, p.Root) {
					continue
				}
				if a.branchChecks[p.ID].at.After(started) {
					continue
				}
				a.mainBranches[p.ID] = branches[p.ID]
				a.branchChecks[p.ID] = branchCheck{p.Root, time.Now()}
			}
			a.checkoutGroups = nil
		})
	}()
}

func (a *App) projectBranch(p workspace.Project) {
	name := a.mainBranches[p.ID]
	if name == "" {
		return
	}
	ui.Row().Key("project-branch").Label(Tf("Branch %s", name)).Style(s.MaxWidth(90), s.Shrink(1), s.MinWidth(0), s.Padding(2, 5), s.Gap(4), s.Radius(radiusSmall), themeStyle(func() s.Attr {
		return s.Background(primary.step(3))
	})).Tooltip(name).Children(func() {
		icon("branch").Style(s.Width(10), s.Height(10), themeStyle(func() s.Attr {
			return s.TextColor(accentInk)
		}))
		ui.Text(name).Style(themeStyle(func() s.Attr {
			return s.FontSize(textMicro)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	})
}
