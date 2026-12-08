package desktop

import (
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type taskMergeForm struct {
	Open, Loading, Busy, Valid    bool
	ID, ProjectID, Message, Error string
	Plan                          gitrepo.MergePlan
	files                         listView
}

func (a *App) taskMergeBusy() bool { return a.taskMerge != nil && a.taskMerge.Busy }
func (a *App) taskBusy(id string) bool {
	return a.taskStart.Busy && a.taskStart.ID == id || a.taskMergeBusy() && a.taskMerge.ID == id
}
func taskMergeAction(t workspace.Task) bool {
	return t.Worktree != "" && !t.Done && (t.Status == "review" || strings.HasPrefix(t.Status, "merge"))
}

func (a *App) openTaskMerge(id string) {
	t := a.state.Task(id)
	if t == nil || t.Done || t.Worktree == "" || a.taskMergeBusy() {
		return
	}
	p := a.state.Project(t.ProjectID)
	w := a.state.Worktree(t.ProjectID, t.Worktree)
	if p == nil || w == nil || w.Missing {
		a.notify(T("This task's workspace is unavailable. Restore its project or worktree first."))
		return
	}
	f := &taskMergeForm{Open: true, ID: id, ProjectID: p.ID, Message: Tf("Merge task: %s", t.Title), Plan: gitrepo.MergePlan{Root: p.Root, Source: t.Worktree, Common: w.Common}}
	a.taskEdit.Open = false
	a.taskMerge = f
	a.readTaskMerge(f)
}

func (a *App) readTaskMerge(f *taskMergeForm) {
	if f.Busy || f.Loading {
		return
	}
	f.Loading, f.Valid, f.Error = true, false, ""
	before := f.Plan
	go func() {
		plan, err := gitrepo.ReadMergePlan(a.ctx, before.Root, before.Source)
		a.post(func() {
			if a.taskMerge != f {
				return
			}
			f.Loading = false
			if err != nil {
				f.Error = err.Error()
				return
			}
			if before.Common != "" && !workspace.SamePath(before.Common, plan.Common) {
				f.Error = T("The repository changed; refresh worktrees")
				return
			}
			f.Plan, f.Valid = plan, true
		})
	}()
}

func (a *App) ownsTaskMerge(f *taskMergeForm) bool {
	t := a.state.Task(f.ID)
	return t != nil && t.Merge != nil && f.Plan.MergeHead == t.Merge.SourceHead && f.Plan.TargetHead == t.Merge.TargetHead && f.Plan.Into == t.Merge.TargetBranch
}

func (a *App) taskMergeGuard(f *taskMergeForm) string {
	if a.gitWriting() || a.worktreeLaunchBlocked() || a.fileForm.Busy || a.coreStarting > 0 || len(a.coreRetiring) > 0 || a.coreRunning && a.core == nil {
		return T("Wait for the current workspace operation to finish")
	}
	for _, term := range a.ending {
		select {
		case <-term.Done():
		default:
			return T("Wait for the current workspace operation to finish")
		}
	}
	for _, d := range a.docs {
		if (workspace.Within(f.Plan.Root, d.Path) || workspace.Within(f.Plan.Source, d.Path)) && (d.dirty() || d.saving) {
			return T("Save edits in both workspaces before merging")
		}
	}
	for _, s := range a.terminals {
		l := a.live[s.ID]
		if l == nil || !l.Running && !l.Lost {
			continue
		}
		inside := func(path string) bool {
			return workspace.Within(f.Plan.Root, path) || workspace.Within(f.Plan.Source, path)
		}
		if !inside(s.Cwd) && !inside(l.ShellCwd) && !inside(l.Detected.Cwd) {
			continue
		}
		settled := l.Status.State == "done" || l.Status.State == "idle"
		if !settled && l.Status.State == "" {
			if task := a.state.Task(f.ID); task != nil && (s.ID == task.TerminalID || task.SessionID != "" && task.SessionID == l.SessionID) {
				settled = a.taskActivityStatus(s.ID, l, *task) == "review"
			}
		}
		if l.Lost || l.Status.State == "working" || l.Status.State == "blocked" || (l.Detected.Name != "" || s.Agent != "Shell") && !settled {
			return T("Wait for agents in both workspaces to finish before merging")
		}
	}
	return ""
}

func (a *App) mergeTask() {
	f := a.taskMerge
	if f == nil || !f.Open || f.Loading || f.Busy || !f.Valid {
		return
	}
	t := a.state.Task(f.ID)
	p := a.state.Project(f.ProjectID)
	if t == nil || t.Done || p == nil || t.ProjectID != p.ID || !workspace.SamePath(p.Root, f.Plan.Root) || !workspace.SamePath(t.Worktree, f.Plan.Source) {
		return
	}
	if why := a.taskMergeGuard(f); why != "" {
		f.Error = why
		return
	}
	owned := a.ownsTaskMerge(f)
	if f.Plan.MergeHead != "" && !owned {
		f.Error = T("Another merge is pending in the main workspace")
		return
	}
	plan := f.Plan
	if owned {
		plan.SourceHead = t.Merge.SourceHead
		plan.TargetHead = t.Merge.TargetHead
	}
	message := strings.TrimSpace(f.Message)
	if message == "" {
		f.Error = T("Enter a commit message")
		return
	}
	f.Busy, f.Error = true, ""
	t.Merge = &workspace.TaskMerge{SourceHead: plan.SourceHead, TargetHead: plan.TargetHead, TargetBranch: plan.Into}
	t.RecordStatus("merging", "", time.Now())
	a.tasksChanged()
	go func() {
		var head string
		var err error
		if owned {
			head, err = gitrepo.FinishTaskMerge(a.ctx, plan, message)
		} else {
			head, err = gitrepo.MergeWorktree(a.ctx, plan, message)
		}
		after, readErr := gitrepo.ReadMergePlan(a.ctx, plan.Root, plan.Source)
		a.post(func() {
			f.Busy = false
			current := a.state.Task(f.ID)
			if current == nil {
				return
			}
			if readErr == nil {
				f.Plan, f.Valid = after, true
			} else {
				f.Valid = false
			}
			if err != nil {
				f.Error = err.Error()
				status := "merge_failed"
				if len(after.Conflicts) > 0 {
					status = "merge_conflict"
					f.Error = T("Resolve and stage conflicts in the main workspace, then finish the merge.") + "\n" + gitrepo.PathList(after.Conflicts)
				}
				if readErr == nil && after.MergeHead == "" {
					current.Merge = nil
				}
				current.RecordStatus(status, taskStatusMessage(f.Error), time.Now())
			} else if readErr != nil || after.Ahead != 0 || len(after.SourceDirty) > 0 || after.SourceHead != plan.SourceHead || after.Into != plan.Into {
				current.Merge = nil
				f.Error = T("The reviewed commits were merged, but the task changed. Review it again before completing.")
				current.RecordStatus("merge_changed", f.Error, time.Now())
			} else {
				current.Merge, current.Done = nil, true
				current.RecordStatus("merged", Tf("Merged into %s · %s", plan.Into, head[:min(8, len(head))]), time.Now())
				f.Open = false
				a.notify(Tf("Merged into %s", plan.Into))
			}
			a.tasksChanged()
			a.loadGit()
			a.rediscoverWorktrees(f.ProjectID)
		})
	}()
}

func (a *App) abortTaskMerge() {
	f := a.taskMerge
	if f == nil || f.Busy || !f.Valid || !a.ownsTaskMerge(f) {
		return
	}
	if why := a.taskMergeGuard(f); why != "" {
		f.Error = why
		return
	}
	f.Open = false
	a.askWarning(T("Abort this task's merge?"), T("Uncommitted merge resolutions in the main workspace will be discarded. The task worktree stays."), T("Abort merge"), func() {
		if why := a.taskMergeGuard(f); why != "" {
			f.Open, f.Error = true, why
			return
		}
		f.Busy, f.Open = true, true
		plan := f.Plan
		if t := a.state.Task(f.ID); t != nil && t.Merge != nil {
			plan.SourceHead = t.Merge.SourceHead
			plan.TargetHead = t.Merge.TargetHead
		}
		go func() {
			err := gitrepo.AbortTaskMerge(a.ctx, plan)
			a.post(func() {
				f.Busy = false
				if err != nil {
					f.Error = err.Error()
					return
				}
				if t := a.state.Task(f.ID); t != nil {
					t.Merge = nil
					t.RecordStatus("review", T("Merge aborted"), time.Now())
					a.tasksChanged()
				}
				a.loadGit()
				a.readTaskMerge(f)
			})
		}()
	})
}

func (a *App) taskMergeDialog() {
	modelDynamic(func() *taskMergeForm { return a.taskMerge }, func(f *taskMergeForm) {
		if f == nil {
			return
		}
		if f.Busy {
			f.Open = true
		}
		modal("task-merge", &f.Open, 600, func() {
			dialogTitle(T("Review & merge"))
			modelShow(
				func() bool {
					return f.Loading
				}, func() {
					ui.Text(T("Checking branches…")).Style(themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
				})
			modelShow(
				func() bool {
					return f.Valid
				}, func() {
					p := f.Plan
					ui.Text(modelValue(func() string {
						return p.From + " → " + p.Into
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textTitle)
					}), style.FontWeight(600), style.MaxLines(2))
					ui.Text(modelValue(func() string {
						return Tf("%d commits · %d files", p.Ahead, len(p.Files))
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					if len(p.Files) > 0 {
						indexedList(
							&f.files, func() int {
								return len(p.Files)
							}, func(i int) {
								ui.Text(modelValue(func() string {
									return p.Files[i]
								})).Style(themeStyle(func() style.Attr {
									return style.FontSize(textSmall)
								}), style.SingleLine(true)).Tooltip(modelValue(func() string {
									return p.Files[i]
								}))
							}).Key("merge-files").Style(style.Height(90), style.Width(style.Fill))
					}
					modelShow(func() bool {
						return len(p.SourceDirty) > 0
					}, func() {
						ui.Text(modelValue(func() string {
							return Tf("Commit or stash task changes first: %s", gitrepo.PathList(p.SourceDirty))
						})).Style(themeStyle(func() style.Attr {
							return style.TextColor(red)
						}), themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.MaxLines(3))
					})
					modelShow(func() bool {
						return p.MergeHead == "" && len(p.TargetDirty) > 0
					}, func() {
						ui.Text(modelValue(func() string {
							return Tf("Commit or stash target changes first: %s", gitrepo.PathList(p.TargetDirty))
						})).Style(themeStyle(func() style.Attr {
							return style.TextColor(red)
						}), themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.MaxLines(3))
					})
					modelShow(func() bool {
						return len(p.Ignored) > 0
					}, func() {
						ui.Text(modelValue(func() string {
							return Tf("Move ignored files that overlap the merge: %s", gitrepo.PathList(p.Ignored))
						})).Style(themeStyle(func() style.Attr {
							return style.TextColor(red)
						}), themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.MaxLines(3))
					})
					modelShow(func() bool {
						return p.MergeHead != ""
					}, func() {
						text := T("Resolve and stage conflicts in the main workspace, then finish the merge.")
						if !a.ownsTaskMerge(f) {
							text = T("Another merge is pending in the main workspace")
						}
						ui.Text(text).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(muted)
						}), style.MaxLines(3))
					})
				})
			ui.TextArea(bindField(&f.Message)).Placeholder(T("Merge commit message")).Key("merge-message").Label(T("Merge commit message")).Style(style.Height(70)).Disabled(modelValue(
				func() bool {
					return f.Busy
				}))
			modelShow(func() bool {
				return f.Error != ""
			}, func() {
				ui.ScrollView().Key("merge-error").Style(style.MaxHeight(78), style.Width(style.Fill)).Children(func() {
					ui.Text(modelValue(func() string {
						return f.Error
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(red)
					})).Selectable()
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				button("merge-source", T("Open task workspace")).Disabled(modelValue(func() bool {
					return f.Busy
				})).OnClick(modelAction(func() { f.Open = false; a.openTaskWorkspace(f.ID) }))
				button("merge-target", T("Open main workspace")).Disabled(modelValue(func() bool {
					return f.Busy
				})).OnClick(modelAction(func() { f.Open = false; a.tasks.Open = false; a.chooseWorktree(f.ProjectID, "") }))
				ui.Box().Style(style.Grow(1))
				iconButton("merge-refresh", "refresh", T("Refresh")).Disabled(modelValue(func() bool {
					return f.Busy || f.Loading
				})).OnClick(modelAction(func() { a.readTaskMerge(f) }))
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				modelShow(func() bool {
					return a.ownsTaskMerge(f)
				}, func() {
					button("merge-abort", T("Abort merge")).Disabled(modelValue(func() bool {
						return f.Busy
					})).OnClick(modelAction(a.abortTaskMerge))
				})
				ui.Box().Style(style.Grow(1))
				button("merge-close", T("Cancel")).Disabled(modelValue(func() bool {
					return f.Busy
				})).OnClick(modelAction(func() { f.Open = false }))
				modelSection(func() any { return []any{f.Valid, f.Loading, f.Busy, strings.TrimSpace(f.Message) == "", f.Plan} }, func() {
					label := T("Merge & complete")
					blocked := !f.Valid || f.Loading || f.Busy || strings.TrimSpace(f.Message) == ""
					if a.ownsTaskMerge(f) {
						label = T("Finish merge")
						blocked = blocked || len(f.Plan.Conflicts) > 0
					} else {
						blocked = blocked || f.Plan.MergeHead != "" || len(f.Plan.SourceDirty) > 0 || len(f.Plan.TargetDirty) > 0 || len(f.Plan.Ignored) > 0
					}
					if f.Valid && f.Plan.Ahead == 0 && f.Plan.MergeHead == "" {
						label = T("Complete merged task")
					}
					if f.Busy {
						label = T("Merging…")
					}
					primaryButton("merge-confirm", label).Disabled(blocked).OnClick(modelAction(a.mergeTask))
				})
			})
		})
		if f.Busy {
			f.Open = true
		}
	})
}
