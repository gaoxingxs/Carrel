package desktop

import (
	"context"
	"path/filepath"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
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

func (a *App) commitComposer() {
	modelSection(func() any { return []any{a.currentCommitDraft(), a.currentCommitDraft().Open} }, func() {
		d := a.currentCommitDraft()
		if !d.Open {
			return
		}
		ui.Column().Key("commit-composer").Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(6, 10, 10, 10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(24)).Children(func() {
				ui.Text(T("Commit")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
				ui.Spacer()
				iconButton("commit-collapse", "close", T("Hide commit message")).Style(s.Width(24), s.Height(24)).Disabled(modelValue(func() bool {
					return d.Busy
				})).OnClick(modelAction(func() { d.Open = false }))
			})
			ui.Box().Key("commit-input").Style(s.Width(s.Fill), s.Height(88)).Children(func() {
				input := ui.TextArea(bindField(&d.Message)).Placeholder(T("Commit message")).Key("commit-message").Label(T("Commit message")).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 56, 8, 10), themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				})).Disabled(modelValue(func() bool {
					return d.Busy
				})).OnChange(modelAction(func() { d.Revision++ }))
				input.OnShortcut(0, ui.KeyEscape, modelAction(func() {
					if !d.Busy {
						d.Open = false
					}
				}))
				input.OnShortcut(ui.Cmd, ui.KeyEnter, modelAction(func() {
					n, conflicts := stagedChanges(a.git.Changes)
					if !a.gitWriting() && !d.Generating && !a.loading && n > 0 && !conflicts {
						a.commitStaged()
					}
				}))
				if d.Focus {
					input.Focus()
					d.Focus = false
				}
				a.commitGenerationControls(d)
			})
			modelSection(func() any { n, conflicts := stagedChanges(a.git.Changes); return []any{n, conflicts, d.Busy} }, func() {
				n, conflicts := stagedChanges(a.git.Changes)
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Spacer()
					label := Tf("Commit staged (%d)", n)
					if d.Busy {
						label = T("Committing…")
					}
					primaryButton("commit-staged", label).Style(s.Height(heightSmall)).Tooltip(cmdShortcut("Enter")).Disabled(modelValue(func() bool {
						return a.gitWriting() || d.Generating || a.loading || n == 0 || conflicts || strings.TrimSpace(d.Message) == ""
					})).OnClick(modelAction(a.commitStaged))
				})
				if conflicts {
					ui.Text(T("Resolve conflicts before committing")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {

						return s.TextColor(red)
					}))
				}
			})
			modelShow(func() bool {
				return d.Error != ""
			}, func() {
				ui.ScrollView().Key("commit-error").Style(s.MaxHeight(96), s.Width(s.Fill)).Children(func() {
					ui.Text(modelValue(func() string {
						return d.Error
					})).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(red)
					}))
				})
			})
		})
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

func (a *App) pushDialog() {
	modelSection(func() any { return a.pushForm }, func() {
		f := a.pushForm
		if f == nil {
			return
		}
		modal("git-push", &f.Open, 460, func() {
			dialogTitle(T("Push current branch"))
			ui.Text(modelValue(func() string {
				return filepath.Base(f.Root) + " · " + f.Plan.Branch
			})).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.SingleLine(true)).Tooltip(modelValue(func() string {
				return f.Root
			}))

			modelSection(func() any { return []any{f.Loading, append([]string(nil), f.Plan.Remotes...)} }, func() {
				if f.Loading {
					ui.Row().Style(s.Gap(8)).Children(func() {
						spinner(14)
						ui.Text(T("Reading remotes…")).Style(themeStyle(func() s.Attr {
							return s.FontSize(textBody)
						}))
					})
				} else if len(f.Plan.Remotes) > 0 {
					field(T("Remote"), func() {
						dropdown("push-remote", &f.Plan.Remote, f.Plan.Remotes).Label(T("Remote")).Style(s.Width(s.Fill)).Disabled(modelValue(func() bool {
							return f.Busy
						}))
					})
					field(T("Remote branch"), func() {
						ui.TextInput(bindField(&f.Plan.Target)).Key("push-target").Label(T("Remote branch")).Style(s.Height(heightControl)).Disabled(modelValue(func() bool {
							return f.Busy
						}))
					})
					ui.Checkbox(bindField(&f.Plan.SetUpstream), T("Set as upstream")).Key("push-upstream").Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					})).Disabled(modelValue(func() bool {

						return f.Busy
					}))
				}
			})
			modelShow(func() bool {
				return f.Error != ""
			}, func() {
				ui.ScrollView().Key("push-error").Style(s.MaxHeight(160), s.Width(s.Fill)).Children(func() {
					ui.Text(modelValue(func() string {
						return f.Error
					})).Style(themeStyle(func() s.Attr {
						return s.FontSize(textSmall)
					}), themeStyle(func() s.Attr {
						return s.TextColor(red)
					}))
				})
			})
			ui.Row().Style(s.Justify(s.End), s.Gap(10)).Children(func() {
				button("push-cancel", T("Cancel")).Disabled(modelValue(func() bool {
					return f.Busy
				})).OnClick(modelAction(func() { f.Open = false }))
				label := T("Push branch")
				if f.Busy {
					label = T("Pushing…")
				}
				primaryButton("push-confirm", label).Disabled(modelValue(func() bool {
					return f.Loading || a.gitWriting() || f.Plan.Remote == "" || strings.TrimSpace(f.Plan.Target) == ""
				})).OnClick(modelAction(a.pushBranch))
			})
		})
	})
}
