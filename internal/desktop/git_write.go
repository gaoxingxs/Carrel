package desktop

import (
	"context"
	"path/filepath"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type commitDraft struct {
	Message, Error       string
	Busy                 bool
	Open, Focus          bool
	Generating           bool
	Revision, Generation uint64
	Cancel               context.CancelFunc
}

func (a *App) gitWriting() bool {
	return a.gitMutation != "" || a.graphUI.sync != "" || a.taskMergeBusy()
}

func (a *App) currentCommitDraft() *commitDraft {
	root := a.gitTop
	if root == "" {
		root = a.root
	}
	if a.commitDrafts == nil {
		a.commitDrafts = map[string]*commitDraft{}
	}
	d := a.commitDrafts[root]
	if d == nil {
		d = &commitDraft{}
		a.commitDrafts[root] = d
	}
	return d
}

func stagedChanges(changes []gitrepo.Change) (count int, conflicts bool) {
	for _, ch := range changes {
		if ch.Staged() {
			count++
		}
		conflicts = conflicts || ch.Conflicted()
	}
	return
}

func (a *App) commitComposer(c *ui.Context) {
	d := a.currentCommitDraft()
	if !d.Open {
		return
	}
	n, conflicts := stagedChanges(a.git.Changes)
	busy := a.gitWriting()
	ui.Column(c.Key("commit-composer")).Shrink(0).FillWidth().Padding(6, 10, 10, 10).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Height(24).Children(func() {
			ui.Text(c, T("Commit")).FontSize(textSmall).TextColor(muted)
			ui.Spacer(c)
			iconButton(c, "commit-collapse", "close", T("Hide commit message")).Size(24, 24).Disabled(d.Busy).OnClick(func() { d.Open = false })
		})
		ui.Box(c.Key("commit-input")).FillWidth().Height(88).Children(func() {
			input := ui.TextArea(c.Key("commit-message"), &d.Message).Label(T("Commit message")).Placeholder(T("Commit message")).Fill().Padding(8, 56, 8, 10).FontSize(textBody).Disabled(d.Busy).OnChange(func() { d.Revision++ })
			input.OnShortcut(0, ui.KeyEscape, func() {
				if !d.Busy {
					d.Open = false
				}
			})
			input.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
				if !busy && !d.Generating && !a.loading && n > 0 && !conflicts {
					a.commitStaged()
				}
			})
			if d.Focus {
				input.Focus()
				d.Focus = false
			}
			a.commitGenerationControls(c, d, n, conflicts)
		})
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			label := Tf("Commit staged (%d)", n)
			if d.Busy {
				label = T("Committing…")
			}
			primaryButton(c, "commit-staged", label).Height(heightSmall).Tooltip(cmdShortcut("Enter")).Disabled(busy || d.Generating || a.loading || n == 0 || conflicts || strings.TrimSpace(d.Message) == "").OnClick(a.commitStaged)
		})
		if conflicts {
			ui.Text(c, T("Resolve conflicts before committing")).FontSize(textSmall).TextColor(red)
		}
		if d.Error != "" {
			ui.Scroll(c.Key("commit-error")).MaxHeight(96).FillWidth().Children(func() {
				ui.Text(c, d.Error).FontSize(textSmall).TextColor(red)
			})
		}
	})
}

func (a *App) stageAllChanges() {
	if a.gitWriting() || a.root == "" {
		return
	}
	root, d := a.root, a.currentCommitDraft()
	d.Error, a.gitMutation = "", "index"
	go func() {
		err := gitrepo.StageAll(a.ctx, root)
		a.post(func() {
			a.gitMutation = ""
			if err != nil {
				d.Error = err.Error()
				d.Open = true
			}
			if workspace.SamePath(root, a.root) {
				a.loadGit()
			}
		})
	}()
}

func (a *App) commitStaged() {
	if a.gitWriting() || a.root == "" {
		return
	}
	root, d := a.root, a.currentCommitDraft()
	message := strings.TrimSpace(d.Message)
	if message == "" || d.Generating {
		return
	}
	d.Busy, d.Error, a.gitMutation = true, "", "commit"
	go func() {
		err := gitrepo.CommitStaged(a.ctx, root, message)
		a.post(func() {
			d.Busy, a.gitMutation = false, ""
			if err != nil {
				d.Error = err.Error()
				d.Open = true
			} else {
				d.Message, d.Error = "", ""
				d.Open = false
				a.notify(T("Committed staged changes"))
			}
			if workspace.SamePath(root, a.root) {
				a.loadGit()
			}
		})
	}()
}

type pushForm struct {
	Open, Loading, Busy bool
	Root, Error         string
	Plan                gitrepo.PushPlan
}

func (a *App) openPush() {
	if a.gitWriting() || a.root == "" {
		return
	}
	f := &pushForm{Open: true, Loading: true, Root: a.root}
	a.pushForm = f
	go func() {
		p, err := gitrepo.ReadPushPlan(a.ctx, f.Root)
		a.post(func() {
			f.Loading, f.Plan = false, p
			if err != nil {
				f.Error = err.Error()
			}
		})
	}()
}

func (a *App) pushBranch() {
	f := a.pushForm
	if f == nil || !f.Open || f.Loading || f.Busy || a.gitWriting() || f.Plan.Remote == "" || strings.TrimSpace(f.Plan.Target) == "" {
		return
	}
	p := f.Plan
	p.Target = strings.TrimSpace(p.Target)
	f.Busy, f.Error, a.gitMutation = true, "", "push"
	go func() {
		err := gitrepo.Push(a.ctx, f.Root, p)
		a.post(func() {
			f.Busy, a.gitMutation = false, ""
			if err != nil {
				f.Error = err.Error()
				if !f.Open {
					a.notify(f.Error)
				}
			} else {
				f.Open = false
				a.notify(Tf("Pushed to %s/%s", p.Remote, p.Target))
			}
			if workspace.SamePath(f.Root, a.root) {
				a.loadGit()
			}
		})
	}()
}

func (a *App) pushDialog(c *ui.Context) {
	f := a.pushForm
	if f == nil {
		return
	}
	modal(c, "git-push", &f.Open, 460, func() {
		dialogTitle(c, T("Push current branch"))
		ui.Text(c, filepath.Base(f.Root)+" · "+f.Plan.Branch).FontSize(textBody).TextColor(muted).SingleLine().Tooltip(f.Root)
		if f.Loading {
			ui.Row(c).Gap(8).Children(func() { spinner(c, 14); ui.Text(c, T("Reading remotes…")).FontSize(textBody) })
		} else if len(f.Plan.Remotes) > 0 {
			field(c, T("Remote"), func() {
				dropdown(c, "push-remote", &f.Plan.Remote, f.Plan.Remotes).Label(T("Remote")).FillWidth().Disabled(f.Busy)
			})
			field(c, T("Remote branch"), func() {
				ui.TextInput(c.Key("push-target"), &f.Plan.Target).Label(T("Remote branch")).Height(heightControl).Disabled(f.Busy)
			})
			ui.Checkbox(c.Key("push-upstream"), &f.Plan.SetUpstream, T("Set as upstream")).FontSize(textBody).Disabled(f.Busy)
		}
		if f.Error != "" {
			ui.Scroll(c.Key("push-error")).MaxHeight(160).FillWidth().Children(func() { ui.Text(c, f.Error).FontSize(textSmall).TextColor(red) })
		}
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "push-cancel", T("Cancel")).Disabled(f.Busy).OnClick(func() { f.Open = false })
			label := T("Push branch")
			if f.Busy {
				label = T("Pushing…")
			}
			primaryButton(c, "push-confirm", label).Disabled(f.Loading || a.gitWriting() || f.Plan.Remote == "" || strings.TrimSpace(f.Plan.Target) == "").OnClick(a.pushBranch)
		})
	})
}
