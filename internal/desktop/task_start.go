package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type taskStartForm struct {
	Open, Busy                                bool
	ID, ProjectID, Agent, Branch, Base, Error string
}

func (a *App) bindTaskSession(terminal, session string) {
	for i := range a.state.Tasks {
		if a.state.Tasks[i].TerminalID == terminal {
			a.state.Tasks[i].SessionID = session
			a.tasks.ready, a.tasks.trackingReady = false, false
		}
	}
}

func (a *App) taskLaunchFailed(terminal string) {
	for i := range a.state.Tasks {
		t := &a.state.Tasks[i]
		if t.TerminalID != terminal {
			continue
		}
		t.Started = time.Time{}
		t.RecordStatus("failed", T("The agent could not start. Retry in the existing worktree."), time.Now())
		a.tasks.ready, a.tasks.trackingReady = false, false
		if a.taskStart.ID == t.ID {
			a.taskStart.Error = T("The agent could not start. Retry in the existing worktree.")
		}
		a.notify(T("The agent could not start. Retry in the existing worktree."))
	}
}

func taskBranch(t workspace.Task) string {
	var name strings.Builder
	for _, r := range strings.ToLower(t.Title) {
		if name.Len() >= 36 {
			break
		}
		if unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r) && r < 128 {
			name.WriteRune(r)
		} else if name.Len() > 0 && !strings.HasSuffix(name.String(), "-") {
			name.WriteByte('-')
		}
	}
	slug := strings.Trim(name.String(), "-")
	if slug == "" {
		slug = "task"
	}
	return "task/" + slug + "-" + t.ID[:min(8, len(t.ID))]
}

func (a *App) taskPrimary(id string) {
	t := a.state.Task(id)
	if t == nil || t.Done || a.taskStart.Busy || a.taskMergeBusy() {
		return
	}
	if taskMergeAction(*t) {
		a.openTaskMerge(id)
		return
	}
	if !t.Started.IsZero() {
		a.openTaskWorkspace(id)
		return
	}
	a.openTaskStart(id)
}

func (a *App) openTaskStart(id string) {
	t := a.state.Task(id)
	if t == nil || a.taskStart.Busy {
		return
	}
	project := t.ProjectID
	if project == "" {
		project = a.state.ActiveProject
	}
	if project == "" && len(a.state.Projects) == 1 {
		project = a.state.Projects[0].ID
	}
	agent := t.Agent
	if agent == "" {
		agent = a.state.LastAgent
	}
	if !slices.Contains(defaultAgents, agent) {
		agent = "Codex"
	}
	a.taskStart = taskStartForm{Open: true, ID: id, ProjectID: project, Agent: agent, Branch: taskBranch(*t), Base: "HEAD"}
}

func (a *App) openTaskWorkspace(id string) {
	t := a.state.Task(id)
	if t == nil {
		return
	}
	w := a.state.Worktree(t.ProjectID, t.Worktree)
	if a.state.Project(t.ProjectID) == nil || w == nil || w.Missing {
		a.notify(T("This task's workspace is unavailable. Restore its project or worktree first."))
		return
	}
	a.hideUsage()
	a.tasks.Open = false
	a.chooseWorktree(t.ProjectID, t.Worktree)
	if session := a.terminalInfo(t.TerminalID); session != nil && session.ProjectID == t.ProjectID && workspace.SamePath(session.Cwd, t.Worktree) {
		a.selectTab(t.TerminalID)
	} else if session := a.state.Session(t.SessionID); session != nil && session.ProjectID == t.ProjectID && workspace.SamePath(session.Cwd, t.Worktree) {
		a.selectSession(t.SessionID)
	}
}

// prepareTaskWorktree runs entirely off the UI thread. Deterministic allocation
// also recovers a checkout created immediately before the app was interrupted.
func prepareTaskWorktree(ctx context.Context, data string, p workspace.Project, t workspace.Task, f taskStartForm) (workspace.Worktree, error) {
	if !terminalID.MatchString(t.ID) {
		return workspace.Worktree{}, errors.New(T("Invalid task ID"))
	}
	top, err := gitrepo.Run(ctx, p.Root, "rev-parse", "--show-toplevel")
	if err != nil {
		return workspace.Worktree{}, err
	}
	if !workspace.SamePath(strings.TrimSpace(top), p.Root) {
		return workspace.Worktree{}, errors.New(T("Choose the repository root as the project's main folder"))
	}
	_, common, err := gitrepo.GitDirs(ctx, p.Root)
	if err != nil {
		return workspace.Worktree{}, err
	}
	parent, err := prepareWorktreeParent(data, p.Root)
	if err != nil {
		return workspace.Worktree{}, err
	}
	path := filepath.Join(parent, t.ID)
	if t.Worktree != "" {
		path = t.Worktree
		parent = filepath.Dir(path)
	}
	trees, err := gitrepo.Worktrees(ctx, p.Root)
	if err != nil {
		return workspace.Worktree{}, err
	}
	for _, w := range trees {
		if workspace.SamePath(w.Path, path) && !w.Prunable && !w.Bare {
			// A recorded checkout may have been renamed to another branch by its user.
			if t.Worktree == "" && w.Branch != f.Branch {
				return workspace.Worktree{}, errors.New(T("The worktree path changed; refresh worktrees"))
			}
			return workspace.Worktree{ProjectID: p.ID, Source: p.Root, Common: common, Path: path, Branch: w.Branch, Managed: true, ManagedParent: parent}, nil
		}
	}
	if t.Worktree != "" {
		return workspace.Worktree{}, errors.New(T("This task's workspace is unavailable. Restore its project or worktree first."))
	}
	base, err := gitrepo.AddWorktree(ctx, p.Root, path, f.Branch, f.Base, false)
	return workspace.Worktree{ProjectID: p.ID, Source: p.Root, Common: common, Path: path, Branch: f.Branch, CreatedBranch: f.Branch, Base: base, Managed: true, ManagedParent: parent}, err
}

func (a *App) startTask() {
	f := a.taskStart
	if a.worktreeLaunchBlocked() {
		return
	}
	t := a.state.Task(f.ID)
	p := a.state.Project(f.ProjectID)
	if t == nil || t.Done {
		return
	}
	if p == nil {
		a.taskStart.Error = T("Choose a project")
		return
	}
	if !t.Started.IsZero() {
		a.taskStart.Open = false
		a.openTaskWorkspace(t.ID)
		return
	}
	if !slices.Contains(defaultAgents, f.Agent) {
		a.taskStart.Error = T("Choose an agent")
		return
	}
	if t.Worktree != "" && t.ProjectID != p.ID {
		a.taskStart.Error = T("This task already belongs to another project")
		return
	}
	active := 0
	for _, l := range a.live {
		if l.Running {
			active++
		}
	}
	if active >= 16 {
		a.taskStart.Error = T("16 sessions are running. Stop one first.")
		return
	}
	copyTask, project, data := *t, *p, a.store.Dir
	project.Extra = slices.Clone(project.Extra)
	program := a.state.AgentCommands[f.Agent]
	args := ""
	if d, ok := findAgentDef(f.Agent); ok {
		args = newSessionArgs(d, a.agentLaunch(f.Agent), "")
	}
	prompt := copyTask.Title
	if copyTask.Notes != "" {
		prompt += "\n\n" + copyTask.Notes
	}
	a.taskStart.Busy, a.taskStart.Error = true, ""
	core := a.core != nil && !a.state.LocalTerminals
	go func() {
		// Fail missing executables before allocating a checkout.
		_, err := commandWithPrompt(f.Agent, program, args, project, prompt, core)
		var w workspace.Worktree
		var command []string
		allocated := false
		if err == nil {
			w, err = prepareTaskWorktree(a.ctx, data, project, copyTask, f)
			allocated = err == nil
		}
		if err == nil {
			command, err = commandWithPrompt(f.Agent, program, args, workspace.InWorktree(project, w), prompt, core)
		}
		a.post(func() {
			a.taskStart.Busy = false
			// Persist a successfully allocated tree even if the second executable
			// lookup fails. Retrying must use the same checkout.
			current := a.state.Task(f.ID)
			owner := a.state.Project(project.ID)
			if current == nil || owner == nil || !workspace.SamePath(owner.Root, project.Root) {
				a.taskStart.Error = T("The task or project changed. Its worktree files are kept.")
				return
			}
			if allocated {
				if old := a.state.Worktree(project.ID, w.Path); old != nil {
					w.Base = old.Base
					*old = w
				} else {
					a.state.Worktrees = append(a.state.Worktrees, w)
				}
				current.ProjectID, current.Worktree, current.Agent = project.ID, w.Path, f.Agent
				a.worktreeContexts, a.checkoutGroups = nil, nil
				a.tasksChanged()
			}
			if err != nil {
				a.taskStart.Error = err.Error()
				current.RecordStatus("failed", taskStatusMessage(err.Error()), time.Now())
				a.tasksChanged()
				return
			}
			id := workspace.ID()
			if old := a.live[current.TerminalID]; old != nil && !old.Running {
				a.closeTerminal(current.TerminalID)
			}
			session := workspace.Session{ID: id, ProjectID: project.ID, Name: copyTask.Title, Agent: f.Agent, Command: command, Cwd: w.Path, Created: time.Now(), Updated: time.Now()}
			if err = a.launch(session, workspace.InWorktree(project, w)); err != nil {
				a.taskStart.Error = err.Error()
				current.RecordStatus("failed", taskStatusMessage(err.Error()), time.Now())
				a.tasksChanged()
				return
			}
			a.terminals = append(a.terminals, session)
			current.TerminalID, current.Started = id, time.Now()
			current.RecordStatus("active", "", time.Now())
			a.state.LastAgent = f.Agent
			a.taskStart.Open = false
			a.tasksChanged()
			a.openTaskWorkspace(f.ID)
			a.syncProcessTargets()
		})
	}()
}

func (a *App) taskStartDialog() {
	f := &a.taskStart
	if f.Busy {
		f.Open = true
	}
	modal("task-start", &f.Open, 560, func() {
		dialogTitle(T("Start task"))
		t := a.state.Task(f.ID)
		if t == nil {
			return
		}
		ui.Text(t.Title).Style(themeStyle(func() s.Attr {
			return s.FontSize(textTitle)
		}), s.FontWeight(600), s.MaxLines(3))
		field(T("Project"), func() {
			a.taskProjectPicker("task-project", T("Task project"), &f.ProjectID, true).Style(s.Width(s.Fill)).Disabled(modelValue(func() bool {
				return f.Busy || t.Worktree != ""
			}))
		})
		modelShow(func() bool {
			return len(a.state.Projects) == 0
		}, func() {
			button("add-project-for-task", T("Add project")).OnClick(modelAction(func() { f.Open = false; a.editProject(""); a.projectForm.TaskID = t.ID }))
		})
		field("Agent", func() {
			dropdown("task-agent", &f.Agent, defaultAgents).Label(T("Task agent")).Disabled(modelValue(func() bool {
				return f.Busy
			}))
		})

		if t.Worktree == "" {
			field(T("Branch"), func() {
				ui.TextInput(bindField(&f.Branch)).Key("task-branch").Label(T("Task branch")).Style(s.Height(heightControl)).Disabled(modelValue(func() bool {
					return f.Busy
				}))
			})
			field(T("Start from"), func() {
				ui.TextInput(bindField(&f.Base)).Key("task-base").Label(T("Start from")).Style(s.Height(heightControl)).Disabled(modelValue(func() bool {
					return f.Busy
				}))
			})
			ui.Text(T("Starts from a commit; uncommitted changes are not copied.")).Style(themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}))
		} else {
			ui.Text(T("Retry uses the task's existing worktree.")).Style(themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}))
		}
		modelShow(func() bool { p := a.state.Project(f.ProjectID); return p != nil && len(p.Extra) > 0 }, func() {
			ui.Text(T("Extra folders outside this repository stay shared.")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
		})
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() s.Attr {
					return s.TextColor(red)
				}), themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				}), s.MaxLines(5)).Selectable()
			})
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			button("cancel", T("Cancel")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(func() { f.Open = false }))
			label := T("Create worktree & start")
			if t.Worktree != "" {
				label = T("Start agent")
			}
			if f.Busy {
				label = T("Starting…")
			}
			primaryButton("start-task", label).Disabled(modelValue(func() bool {
				return a.worktreeLaunchBlocked() || f.ProjectID == "" || strings.TrimSpace(f.Branch) == ""
			})).OnClick(modelAction(a.startTask))
		})
	})
	if f.Busy {
		f.Open = true
	}
}
