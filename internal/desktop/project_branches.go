package desktop

import (
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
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

func (a *App) projectBranch(c *ui.Context, p workspace.Project) {
	name := a.mainBranches[p.ID]
	if name == "" {
		return
	}
	ui.Row(c.Key("project-branch")).Label(Tf("Branch %s", name)).MaxWidth(90).Shrink(1).MinWidth(0).Padding(2, 5).Gap(4).
		Radius(radiusSmall).Background(primary.step(3)).Tooltip(name).Children(func() {
		icon(c, "branch").Size(10, 10).TextColor(accentInk)
		ui.Text(c, name).FontSize(textMicro).TextColor(muted).SingleLine().Shrink(1).MinWidth(0)
	})
}
