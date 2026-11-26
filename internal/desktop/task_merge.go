package desktop

import (
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type taskMergeForm struct {
	Open, Loading, Busy, Valid    bool
	ID, ProjectID, Message, Error string
	Plan                          gitrepo.MergePlan
	files                         ui.ListState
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

func (a *App) taskMergeDialog(c *ui.Context) {
	f := a.taskMerge
	if f == nil {
		return
	}
	if f.Busy {
		f.Open = true
	}
	modal(c, "task-merge", &f.Open, 600, func() {
		dialogTitle(c, T("Review & merge"))
		if f.Loading {
			ui.Text(c, T("Checking branches…")).TextColor(muted)
		}
		if f.Valid {
			p := f.Plan
			ui.Text(c, p.From+" → "+p.Into).FontSize(textTitle).FontWeight(600).MaxLines(2)
			ui.Text(c, Tf("%d commits · %d files", p.Ahead, len(p.Files))).FontSize(textSmall).TextColor(muted)
			if len(p.Files) > 0 {
				ui.List(c.Key("merge-files"), &f.files, len(p.Files), func(i int) { ui.Text(c, p.Files[i]).FontSize(textSmall).SingleLine().Tooltip(p.Files[i]) }).Height(90).FillWidth()
			}
			if len(p.SourceDirty) > 0 {
				ui.Text(c, Tf("Commit or stash task changes first: %s", gitrepo.PathList(p.SourceDirty))).TextColor(red).FontSize(textSmall).MaxLines(3)
			}
			if p.MergeHead == "" && len(p.TargetDirty) > 0 {
				ui.Text(c, Tf("Commit or stash target changes first: %s", gitrepo.PathList(p.TargetDirty))).TextColor(red).FontSize(textSmall).MaxLines(3)
			}
			if len(p.Ignored) > 0 {
				ui.Text(c, Tf("Move ignored files that overlap the merge: %s", gitrepo.PathList(p.Ignored))).TextColor(red).FontSize(textSmall).MaxLines(3)
			}
			if p.MergeHead != "" {
				text := T("Resolve and stage conflicts in the main workspace, then finish the merge.")
				if !a.ownsTaskMerge(f) {
					text = T("Another merge is pending in the main workspace")
				}
				ui.Text(c, text).FontSize(textSmall).TextColor(muted).MaxLines(3)
			}
		}
		ui.TextArea(c.Key("merge-message"), &f.Message).Label(T("Merge commit message")).Placeholder(T("Merge commit message")).Height(70).Disabled(f.Busy)
		if f.Error != "" {
			ui.Scroll(c.Key("merge-error")).MaxHeight(78).FillWidth().Children(func() { ui.Text(c, f.Error).FontSize(textSmall).TextColor(red).Selectable() })
		}
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			button(c, "merge-source", T("Open task workspace")).Disabled(f.Busy).OnClick(func() { f.Open = false; a.openTaskWorkspace(f.ID) })
			button(c, "merge-target", T("Open main workspace")).Disabled(f.Busy).OnClick(func() { f.Open = false; a.tasks.Open = false; a.chooseWorktree(f.ProjectID, "") })
			ui.Box(c).Grow(1)
			iconButton(c, "merge-refresh", "refresh", T("Refresh")).Disabled(f.Busy || f.Loading).OnClick(func() { a.readTaskMerge(f) })
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if a.ownsTaskMerge(f) {
				button(c, "merge-abort", T("Abort merge")).Disabled(f.Busy).OnClick(a.abortTaskMerge)
			}
			ui.Box(c).Grow(1)
			button(c, "merge-close", T("Cancel")).Disabled(f.Busy).OnClick(func() { f.Open = false })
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
			primaryButton(c, "merge-confirm", label).Disabled(blocked).OnClick(a.mergeTask)
		})
	})
	if f.Busy {
		f.Open = true
	}
}
