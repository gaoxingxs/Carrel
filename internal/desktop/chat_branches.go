package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type chatBranches struct {
	open, loading, busy       bool
	root, current, query, err string
	local                     []string
}

func (a *App) openChatBranches(id string, v *chatView) {
	if v.branches.busy || v.branches.loading {
		return
	}
	v.branches = chatBranches{open: true, loading: true}
	cwd := v.cwd
	go func() {
		root, err := gitrepo.Toplevel(a.ctx, cwd)
		var local []string
		current := ""
		if err == nil {
			local, _, err = gitrepo.Branches(a.ctx, root)
			current, _ = gitrepo.Run(a.ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
		}
		a.post(func() {
			if a.chats[id] != v || v.cwd != cwd {
				return
			}
			f := &v.branches
			f.loading, f.root, f.local, f.current = false, root, local, strings.TrimSpace(current)
			if err != nil {
				f.err = err.Error()
			}
		})
	}()
}

func (a *App) chatBranchBusy(root string) bool {
	if a.gitWriting() {
		return true
	}
	for id, l := range a.live {
		s := a.chatSource(id)
		if s == nil || !workspace.Within(root, s.Cwd) {
			continue
		}
		if l.Running && (l.Status.State == "working" || l.Status.State == "blocked" || l.Lost) {
			return true
		}
		if v := a.chats[id]; v != nil && (v.sending || len(v.outbox) > 0 || v.question != nil || v.commandWaiting) {
			return true
		}
	}
	return false
}

func (a *App) switchChatBranch(id string, v *chatView, branch string) {
	f := &v.branches
	if a.chats[id] != v || !f.open || f.loading || f.busy || f.root == "" || !slices.Contains(f.local, branch) || a.chatBranchBusy(f.root) {
		return
	}
	f.busy, f.err, a.gitMutation = true, "", "branch"
	root, expected := f.root, f.current
	go func() {
		err := gitrepo.SwitchBranch(a.ctx, root, expected, branch)
		a.post(func() {
			a.gitMutation, f.busy = "", false
			if err != nil {
				f.err = err.Error()
				return
			}
			f.current, f.open = branch, false
			for _, p := range a.state.Projects {
				if workspace.SamePath(p.Root, root) {
					if a.mainBranches == nil {
						a.mainBranches = map[string]string{}
					}
					if a.branchChecks == nil {
						a.branchChecks = map[string]branchCheck{}
					}
					a.mainBranches[p.ID], a.branchChecks[p.ID] = branch, branchCheck{root, time.Now()}
				}
			}
			for i := range a.state.Worktrees {
				if w := &a.state.Worktrees[i]; workspace.SamePath(w.Path, root) {
					w.Branch = branch
				}
			}
			for _, other := range a.chats {
				if workspace.SamePath(other.branches.root, root) {
					other.branches.current = branch
				}
			}
			a.checkoutGroups = nil
			a.save()
			a.loadGit()
		})
	}()
}

func (a *App) chatBranchDialog(c *ui.Context, id string, v *chatView) {
	f := &v.branches
	if !f.open {
		return
	}
	keep := f.busy && f.open
	modal(c, "chat-branches-"+id, &f.open, 420, func() {
		dialogTitle(c, T("Choose branch"))
		ui.TextInput(c.Key("branch-filter"), &f.query).Label(T("Filter branches")).Placeholder(T("Filter branches")).FillWidth().Height(heightControl).Disabled(f.busy)
		busy := f.loading || f.busy || a.chatBranchBusy(f.root)
		if f.loading {
			spinner(c, 16)
		}
		ui.Scroll(c.Key("branch-list")).FillWidth().MaxHeight(280).Children(func() {
			for _, branch := range f.local {
				if !strings.Contains(strings.ToLower(branch), strings.ToLower(f.query)) {
					continue
				}
				ui.ButtonBase(c.Key(branch)).Label(Tf("Switch to branch %s", branch)).FillWidth().Height(34).PaddingX(10).Gap(8).Radius(radiusControl).Disabled(busy || branch == f.current).Children(func() {
					icon(c, "branch").Size(14, 14).TextColor(muted)
					ui.Text(c, branch).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
					if branch == f.current {
						icon(c, "check").Size(14, 14).TextColor(accentInk)
					}
				}).OnClick(func() { a.switchChatBranch(id, v, branch) })
			}
		})
		if !f.loading && f.err == "" && len(f.local) == 0 {
			ui.Text(c, T("No local branches")).FontSize(textSmall).TextColor(muted)
		}
		if busy && !f.loading && !f.busy {
			ui.Text(c, T("Wait for the agent or Git operation to finish")).FontSize(textSmall).TextColor(muted)
		}
		if f.err != "" {
			ui.Text(c, f.err).FontSize(textSmall).TextColor(red).FillWidth().Selectable()
		}
		ui.Row(c).Justify(ui.End).Children(func() { button(c, "branch-close", T("Close")).Disabled(f.busy).OnClick(func() { f.open = false }) })
	})
	if keep {
		f.open = true
	}
}
