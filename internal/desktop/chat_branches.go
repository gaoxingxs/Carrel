package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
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

func (a *App) chatBranchDialog(id string, v *chatView) {
	f := &v.branches
	modal("chat-branches-"+id, &f.open, 420, func() {
		dialogTitle(T("Choose branch"))
		ui.TextInput(bindField(&f.query)).Placeholder(T("Filter branches")).Key("branch-filter").Label(T("Filter branches")).Style(style.Width(style.Fill), style.Height(heightControl)).Disabled(modelValue(func() bool {
			return f.busy
		}))
		busy := func() bool { return f.loading || f.busy || a.chatBranchBusy(f.root) }
		modelShow(func() bool { return f.loading }, func() { spinner(16) })
		ui.ScrollView().Key("branch-list").Style(style.Width(style.Fill), style.MaxHeight(280)).Children(func() {
			modelItems(func() []string {
				var branches []string
				for _, branch := range f.local {
					if strings.Contains(strings.ToLower(branch), strings.ToLower(f.query)) {
						branches = append(branches, branch)
					}
				}
				return branches
			}, func(branch string) string { return branch }, func(branch string) {
				ui.ButtonBase().Key(branch).Label(Tf("Switch to branch %s", branch)).Style(style.Width(style.Fill), style.Height(34), style.Padding(0, 10, 0, 10), style.Gap(8), style.Radius(radiusControl)).Disabled(modelValue(func() bool {
					return busy() || branch == f.current
				})).Children(func() {
					icon("branch").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					ui.Text(branch).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					if branch == f.current {
						icon("check").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
							return style.TextColor(accentInk)
						}))
					}
				}).OnClick(modelAction(func() { a.switchChatBranch(id, v, branch) }))
			})
		})
		modelShow(
			func() bool {
				return !f.loading && f.err == "" && len(f.local) == 0
			}, func() {
				ui.Text(T("No local branches")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
			})
		modelShow(
			func() bool {
				return busy() && !f.loading && !f.busy
			}, func() {
				ui.Text(T("Wait for the agent or Git operation to finish")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
			})
		modelShow(
			func() bool {
				return f.err != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.err
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), style.Width(style.Fill)).Selectable()
			})
		ui.Row().Style(style.Justify(style.End)).Children(func() {
			button("branch-close", T("Close")).Disabled(modelValue(func() bool {
				return f.busy
			})).OnClick(modelAction(func() { f.open = false }))
		})
	})
}
