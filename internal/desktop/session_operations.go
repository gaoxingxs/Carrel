package desktop

import (
	"context"
	"errors"
	"maps"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"carrel/internal/hc"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
)

// operationTerminal resolves stable records and temporary terminal records on
// the UI thread. An operation never resolves an address again after accepting
// its run, so a resumed terminal cannot inherit an old stop.
func (a *App) operationTerminal(id string) (string, *liveSession) {
	if tid, l := a.sessionTerminal(id); l != nil && l.Running && !l.History {
		return tid, l
	}
	if l := a.live[id]; l != nil && l.Running && !l.History {
		return id, l
	}
	return "", nil
}

// stopLocalTerminal uses the same observed stop as remote callers. Navigation
// remains local: a tab close selects another tab, while Stop process shows the
// retained history only if the user has not moved elsewhere during the stop.
func (a *App) stopLocalTerminal(id string, history bool) {
	tid, live := a.operationTerminal(id)
	if live == nil {
		a.closeTerminal(id)
		return
	}
	if a.lifecycle[tid] || live.operation {
		return
	}
	if live.RunID == "" {
		live.RunID = workspace.ID()
	}
	if a.lifecycle == nil {
		a.lifecycle = map[string]bool{}
	}
	a.lifecycle[tid] = true
	sid := live.SessionID
	if sid == "" {
		sid = tid
	}
	op := remote.Operation{Action: "stop", SessionID: sid, RunID: live.RunID}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		_, err := (phoneHost{a}).stopSession(ctx, op, func() bool { return ctx.Err() == nil })
		a.post(func() {
			delete(a.lifecycle, tid)
			if err != nil {
				a.notify(err.Error())
				return
			}
			// A late completion cannot remove a different process or steal a
			// selection the user made while the original process was stopping.
			if current := a.live[tid]; current != nil && current != live && !current.History {
				return
			}
			selected := a.state.ActiveSession == tid || a.state.ActiveSession == sid
			a.closeTerminal(tid)
			if selected {
				if history {
					a.state.ActiveSession = sid
					a.restoreHistory(sid)
				} else if a.state.ActiveSession == sid {
					a.state.ActiveSession = ""
					for _, t := range a.terminals {
						if t.ProjectID == a.state.ActiveProject && a.inCurrentWorktree(t) {
							a.state.ActiveSession = t.ID
							break
						}
					}
				}
			}
			a.releaseHistories()
			a.syncPhone()
			a.save()
		})
	}()
}

func (h phoneHost) Operate(ctx context.Context, op remote.Operation, allowed func() bool) (remote.OperationResult, error) {
	switch op.Action {
	case "stop":
		return h.stopSession(ctx, op, allowed)
	case "create", "resume", "restart":
		return h.startSessionOperation(ctx, op, allowed)
	default:
		return remote.OperationResult{}, errors.New("unsupported_action")
	}
}

type sessionOperationPlan struct {
	stable            string
	create            bool
	prompt            string
	session, original workspace.Session
	project           workspace.Project
	worker            *App // only copied launch configuration, never the live UI state
}

func (a *App) operationProject(op remote.Operation, original workspace.Session) (workspace.Project, error) {
	if op.Action != "create" {
		s := a.state.Session(op.SessionID)
		if s == nil {
			return workspace.Project{}, errors.New("session_gone")
		}
		if s.Cwd != original.Cwd || s.Agent != original.Agent || s.ExternalID != original.ExternalID || s.ProjectID != original.ProjectID || !slices.Equal(s.Command, original.Command) {
			return workspace.Project{}, errors.New("session_changed")
		}
		p := a.sessionProject(s.ProjectID)
		if p == nil {
			return workspace.Project{}, errors.New("project_gone")
		}
		return a.checkoutProject(*p, s.Cwd), nil
	}
	projectID := op.Project
	if projectID == "" {
		projectID = workspace.GeneralProjectID
	}
	p := a.sessionProject(projectID)
	if p == nil {
		return workspace.Project{}, errors.New("project_gone")
	}
	if op.Checkout == "" && workspace.IsGeneralProject(p.ID) || op.Checkout == workspace.CheckoutKey(p.ID, "") {
		return *p, nil
	}
	for _, w := range a.state.Worktrees {
		if w.ProjectID == p.ID && workspace.CheckoutKey(w.ProjectID, w.Path) == op.Checkout && !w.Missing {
			return workspace.InWorktree(*p, w), nil
		}
	}
	return workspace.Project{}, errors.New("checkout_gone")
}

func (h phoneHost) prepareSessionOperation(ctx context.Context, op remote.Operation, allowed func() bool) (*sessionOperationPlan, error) {
	a := h.a
	type planned struct {
		plan *sessionOperationPlan
		err  error
	}
	deadline := time.Now().Add(4 * time.Second)
	r, ok := onMain(a, func() planned {
		if ctx.Err() != nil || time.Now().After(deadline) || !allowed() {
			return planned{err: remote.ErrAccessDenied}
		}
		plan := &sessionOperationPlan{stable: op.SessionID, create: op.Action == "create", prompt: strings.TrimSpace(op.Prompt)}
		if plan.create {
			if op.Agent != "Shell" && !slices.Contains(a.phoneLaunchable(), op.Agent) {
				return planned{err: errors.New("agent_unavailable")}
			}
			projectID := op.Project
			if projectID == "" {
				projectID = workspace.GeneralProjectID
			}
			plan.stable = workspace.ID()
			plan.session = workspace.Session{ID: plan.stable, ProjectID: projectID, Agent: op.Agent, Name: agentLabel(op.Agent) + " · " + time.Now().Format("15:04"), Created: time.Now(), Updated: time.Now()}
		} else {
			if a.lifecycle[plan.stable] {
				return planned{err: errors.New("session_busy")}
			}
			s := a.state.Session(plan.stable)
			if s == nil {
				return planned{err: errors.New("session_gone")}
			}
			if _, l := a.operationTerminal(plan.stable); l != nil {
				return planned{err: errors.New("session_busy")}
			}
			if op.Action == "resume" && s.ExternalID == "" || op.Action == "restart" && s.ExternalID != "" {
				return planned{err: errors.New("resume_mode_changed")}
			}
			plan.original, plan.session = *s, *s
			plan.original.Command = slices.Clone(s.Command)
			plan.session.Command = slices.Clone(s.Command)
		}
		p, err := a.operationProject(op, plan.original)
		if err != nil {
			return planned{err: err}
		}
		plan.project = p
		plan.project.Extra = slices.Clone(p.Extra)
		if plan.create {
			plan.session.Cwd = p.Root
		}
		plan.worker = &App{state: workspace.State{AgentCommands: maps.Clone(a.state.AgentCommands), Shell: slices.Clone(a.state.Shell), LocalTerminals: a.state.LocalTerminals}, core: a.core, codexBriefAllowed: a.codexBriefAllowed}
		if a.lifecycle == nil {
			a.lifecycle = map[string]bool{}
		}
		a.lifecycle[plan.stable] = true
		return planned{plan: plan}
	})
	if !ok {
		return nil, errors.New("host_busy")
	}
	return r.plan, r.err
}

// Executable lookup and directory validation run on the operation worker. A
// second UI-thread check below rejects a removed/changed checkout before launch.
func (p *sessionOperationPlan) prepare() error {
	if err := validateLaunchPaths(p.session, p.project); err != nil {
		return err
	}
	var err error
	if p.create && p.session.Agent != "Shell" {
		args := ""
		if d, ok := findAgentDef(p.session.Agent); ok {
			args = newSessionArgs(d, p.worker.agentLaunch(p.session.Agent), "")
		}
		p.session.Command, err = commandWithPrompt(p.session.Agent, p.worker.state.AgentCommands[p.session.Agent], args, p.project, p.prompt, p.worker.core != nil && !p.worker.state.LocalTerminals, !p.worker.codexBriefAllowed)
	} else if !p.create && (p.session.ExternalID != "" || len(p.session.Command) == 0 && p.session.Agent != "Shell") {
		p.session.Command, err = p.worker.resumeCommand(p.session, p.project)
	} else {
		if len(p.session.Command) == 0 {
			p.session.Command = shellCommand(p.worker.state.Shell)
		}
		if len(p.session.Command) > 0 {
			p.session.Command[0], err = exec.LookPath(p.session.Command[0])
		}
	}
	return err
}

func (h phoneHost) startSessionOperation(ctx context.Context, op remote.Operation, allowed func() bool) (remote.OperationResult, error) {
	a := h.a
	plan, err := h.prepareSessionOperation(ctx, op, allowed)
	if err != nil {
		return remote.OperationResult{}, err
	}
	defer onMain(a, func() bool { delete(a.lifecycle, plan.stable); return true })
	if err := plan.prepare(); err != nil {
		return remote.OperationResult{}, err
	}
	type started struct {
		id, stable string
		live       *liveSession
		err        error
	}
	deadline := time.Now().Add(4 * time.Second)
	r, ok := onMain(a, func() started {
		if ctx.Err() != nil || time.Now().After(deadline) || !allowed() {
			return started{err: remote.ErrAccessDenied}
		}
		p, err := a.operationProject(op, plan.original)
		if err != nil {
			return started{err: err}
		}
		if p.Root != plan.project.Root || !slices.Equal(p.Extra, plan.project.Extra) {
			return started{err: errors.New("checkout_changed")}
		}
		var s workspace.Session
		if op.Action == "create" {
			s = plan.session
			err = a.launch(s, p, true)
			if err == nil {
				a.terminals = append(a.terminals, s)
				if s.Agent != "Shell" {
					a.state.LastAgent = s.Agent
				}
				a.releaseHistories()
				a.syncProcessTargets()
				a.save()
			}
		} else {
			s, err = a.resumeSessionProcess(plan.stable, plan.session)
		}
		if err != nil {
			return started{err: err}
		}
		live := a.live[s.ID]
		if live.RunID == "" {
			live.RunID = workspace.ID()
		}
		a.syncPhone()
		return started{id: s.ID, stable: plan.stable, live: live}
	})
	if !ok {
		return remote.OperationResult{}, remote.ErrOutcomeUnknown
	}
	if r.err != nil {
		return remote.OperationResult{}, r.err
	}
	// Allocating a terminal is only acceptance. Core starts asynchronously;
	// MyGo starts a hidden local PTY after its initial layout delay. Wait for
	// the backend or the process monitor to observe the actual instance.
	type observed struct {
		result  remote.OperationResult
		ready   bool
		err     error
		core    *hc.Client
		address string
	}
	var coreReadyAt time.Time
	for {
		state, ran := onMain(a, func() observed {
			result := remote.OperationResult{SessionID: r.stable, RunID: r.live.RunID}
			if r.live.SessionID != "" {
				result.SessionID = r.live.SessionID
			}
			if r.live.StartErr != "" {
				return observed{result: result, err: errors.New(r.live.StartErr)}
			}
			if !r.live.Running {
				if r.live.ExitCode != 0 {
					return observed{result: result, err: errors.New("process_start_failed")}
				}
				return observed{result: result, ready: true}
			}
			if a.live[r.id] != r.live || r.live.Lost {
				return observed{result: result, err: remote.ErrOutcomeUnknown}
			}
			ready := r.live.Conn != nil && r.live.Address != "" || r.live.Conn == nil && r.live.localProcess.PID > 0
			return observed{result: result, ready: ready, core: a.core, address: r.live.Address}
		})
		if !ran {
			return remote.OperationResult{}, remote.ErrOutcomeUnknown
		}
		if state.err != nil || state.ready {
			// Attaching the first paint can race a CLI rejecting its resume
			// arguments. Ask the backend for the observed process state before
			// reporting success; a mere allocated address is not a live process.
			if state.err == nil && state.ready && state.address != "" && state.core != nil {
				tm, err := state.core.Get(ctx, state.address)
				if err != nil {
					return state.result, errors.Join(remote.ErrOutcomeUnknown, err)
				}
				if tm.State == "finished" && (tm.ExitCode == nil || *tm.ExitCode != 0) {
					return state.result, errors.New("process_start_failed")
				}
				if tm.State != "live" && tm.State != "finished" {
					return state.result, remote.ErrOutcomeUnknown
				}
				if tm.State == "live" && (tm.PID == nil || *tm.PID <= 0) {
					select {
					case <-ctx.Done():
						return state.result, errors.Join(remote.ErrOutcomeUnknown, ctx.Err())
					case <-time.After(50 * time.Millisecond):
					}
					continue
				}
				if tm.State == "live" {
					if tm.Status != nil && tm.Status.State == "error" {
						return state.result, errors.New("process_start_failed")
					}
					// A process handle exists before the CLI parses resume flags.
					// Observe immediate exits during a short startup window. Later
					// exits are lifecycle events, not proof the process never started.
					if coreReadyAt.IsZero() {
						coreReadyAt = time.Now()
					}
					if time.Since(coreReadyAt) < time.Second {
						select {
						case <-ctx.Done():
							return state.result, errors.Join(remote.ErrOutcomeUnknown, ctx.Err())
						case <-time.After(50 * time.Millisecond):
						}
						continue
					}
				}
			}
			return state.result, state.err
		}
		select {
		case <-ctx.Done():
			return state.result, errors.Join(remote.ErrOutcomeUnknown, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (h phoneHost) StopPreview(ctx context.Context, id, run string) ([]remote.RunTarget, error) {
	type result struct {
		scope     []remote.RunTarget
		err       error
		core      *hc.Client
		addresses map[string]string
	}
	r, ok := onMain(h.a, func() result {
		if ctx.Err() != nil {
			return result{err: ctx.Err()}
		}
		_, l := h.a.operationTerminal(id)
		if l == nil || run == "" || l.RunID != run {
			return result{err: errors.New("stale_session_run")}
		}
		entries := h.a.phoneDirectory()
		included := map[string]bool{id: true}
		for changed := true; changed; {
			changed = false
			for _, e := range entries {
				if e.Kind == "session" && e.RunID != "" && included[e.Parent] && !included[e.ID] {
					included[e.ID], changed = true, true
				}
			}
		}
		var scope []remote.RunTarget
		addresses := map[string]string{}
		for _, e := range entries {
			if e.Kind == "session" && included[e.ID] && e.RunID != "" {
				scope = append(scope, remote.RunTarget{SessionID: e.ID, RunID: e.RunID, Name: e.Name})
				_, live := h.a.operationTerminal(e.ID)
				if live != nil {
					addresses[e.ID] = live.Address
				}
			}
		}
		slices.SortFunc(scope, func(a, b remote.RunTarget) int {
			if a.SessionID < b.SessionID {
				return -1
			}
			if a.SessionID > b.SessionID {
				return 1
			}
			return 0
		})
		return result{scope: scope, core: h.a.core, addresses: addresses}
	})
	if !ok {
		return nil, errors.New("host_busy")
	}
	if r.err == nil && r.core != nil {
		terms, err := r.core.List(ctx, nil, true)
		if err != nil {
			return nil, err
		}
		byAddress := map[string]hc.Terminal{}
		for _, t := range terms {
			byAddress[t.Address] = t
		}
		for i := range r.scope {
			if r.scope[i].SessionID == id {
				continue
			}
			address := r.addresses[r.scope[i].SessionID]
			visited := map[string]bool{}
			for address != "" && address != r.addresses[id] && !visited[address] {
				visited[address] = true
				t, exists := byAddress[address]
				if !exists {
					break
				}
				if !t.DieWithParent {
					r.scope[i].OutliveParent = true
					break
				}
				address = t.Parent
			}
		}
	}
	return r.scope, r.err
}

// stopSession is shared process work, independent of local tab navigation. A
// core kill owns the whole parent lifecycle at execution time. The preview is
// deliberately not used as a whitelist of descendants to kill individually.
func (h phoneHost) stopSession(ctx context.Context, op remote.Operation, allowed func() bool) (remote.OperationResult, error) {
	return h.stopSessionObserved(ctx, op, allowed, observeProcessExit)
}

type exitObserver func(int, time.Time) (func(context.Context) error, func(), error)

func (h phoneHost) stopSessionObserved(ctx context.Context, op remote.Operation, allowed func() bool, observe exitObserver) (remote.OperationResult, error) {
	a := h.a
	type target struct {
		id, sid, address string
		live             *liveSession
		term             *terminal.Terminal
		coreMode         bool
		core             *hc.Client
		pid              int
		started          time.Time
		err              error
	}
	deadline := time.Now().Add(4 * time.Second)
	r, ok := onMain(a, func() target {
		if ctx.Err() != nil || time.Now().After(deadline) || !allowed() {
			return target{err: remote.ErrAccessDenied}
		}
		tid, l := a.operationTerminal(op.SessionID)
		if l == nil || op.RunID == "" || l.RunID != op.RunID {
			return target{err: errors.New("stale_session_run")}
		}
		if l.operation {
			return target{err: errors.New("session_busy")}
		}
		if l.Conn != nil && (l.Address == "" || a.core == nil || l.Lost) {
			return target{err: errors.New("backend_unavailable")}
		}
		if l.Term == nil {
			return target{err: ended()}
		}
		l.operation = true
		sid := l.SessionID
		if sid == "" {
			sid = tid
		}
		return target{id: tid, sid: sid, address: l.Address, live: l, term: l.Term, coreMode: l.Conn != nil, core: a.core, pid: l.localProcess.PID, started: l.localProcess.Started}
	})
	if !ok {
		return remote.OperationResult{}, errors.New("host_busy")
	}
	if r.err != nil {
		return remote.OperationResult{}, r.err
	}
	result := remote.OperationResult{SessionID: r.sid, RunID: op.RunID}
	closedLocal, confirmedExit := false, false
	defer func() {
		onMain(a, func() bool {
			r.live.operation = false
			if closedLocal && !confirmedExit && r.live.Running {
				r.live.Lost = true
			}
			return true
		})
	}()
	var wait func(context.Context) error
	var release func()
	releaseHere := true
	if !r.coreMode {
		// A newly opened local PTY can be closed before the background process
		// monitor identifies its shell. Wait for that exact process identity
		// before asking Windows to observe exit; never report a requested kill
		// as completed just because the initial PID was not available yet.
		for r.pid <= 0 || runtime.GOOS == "windows" && r.started.IsZero() {
			if ctx.Err() != nil || time.Now().After(deadline) {
				return result, errors.New("process_not_identified")
			}
			observed, ran := onMain(a, func() target {
				if ctx.Err() != nil || !allowed() {
					return target{err: remote.ErrAccessDenied}
				}
				if a.live[r.id] != r.live || r.live.RunID != op.RunID || !r.live.Running {
					return target{err: ended()}
				}
				return target{pid: r.live.localProcess.PID, started: r.live.localProcess.Started}
			})
			if !ran {
				return result, errors.New("host_busy")
			}
			if observed.err != nil {
				return result, observed.err
			}
			r.pid, r.started = observed.pid, observed.started
			if r.pid <= 0 || runtime.GOOS == "windows" && r.started.IsZero() {
				select {
				case <-ctx.Done():
					return result, ctx.Err()
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
		// Done can signal a closed PTY before its process exits. Capture an OS
		// process handle before closing so success proves the actual exit.
		var err error
		wait, release, err = observe(r.pid, r.started)
		if err != nil {
			return result, err
		}
		defer func() {
			if releaseHere {
				release()
			}
		}()
	}
	err, checked := onMain(a, func() error {
		_, live := a.operationTerminal(op.SessionID)
		if ctx.Err() != nil || !allowed() {
			return remote.ErrAccessDenied
		}
		if live != r.live || live.RunID != op.RunID {
			return errors.New("stale_session_run")
		}
		a.snapshotTerminal(r.id, live, true)
		if !r.coreMode {
			live.gen++ // its close callback must not erase the retained snapshot
		}
		return nil
	})
	if !checked {
		return result, errors.New("host_busy")
	}
	if err != nil {
		return result, err
	}
	exitCode := -1
	if r.coreMode {
		// Kill is sent to this captured, unique core address. Core alone applies
		// parent/child and outlive-parent rules, including newly created children.
		if ctx.Err() != nil || !allowed() {
			return result, remote.ErrAccessDenied
		}
		tm, err := r.core.KillObserved(ctx, r.address)
		if err != nil {
			return result, errors.Join(remote.ErrOutcomeUnknown, err)
		}
		for {
			if err == nil && tm.State == "finished" {
				if tm.ExitCode != nil {
					exitCode = *tm.ExitCode
				}
				break
			}
			confirmed, ran := onMain(a, func() bool { return !r.live.Running && !r.live.Lost && r.live.StartErr == "" })
			if ran && confirmed {
				break
			}
			if err != nil {
				return result, errors.Join(remote.ErrOutcomeUnknown, err)
			}
			select {
			case <-ctx.Done():
				return result, errors.Join(remote.ErrOutcomeUnknown, ctx.Err())
			case <-time.After(50 * time.Millisecond):
			}
			tm, err = r.core.Get(ctx, r.address)
		}
		if err := waitCoreDescendants(ctx, r.core, r.address); err != nil {
			return result, errors.Join(remote.ErrOutcomeUnknown, err)
		}
		select {
		case <-r.term.Done(): // drain the final output before retaining history
		case <-ctx.Done():
			return result, errors.Join(remote.ErrOutcomeUnknown, ctx.Err())
		}
	} else {
		closedLocal = true
		closeErr := r.term.Close()
		if err := wait(ctx); err != nil {
			// The receipt stays unknown on timeout. Continue observing the
			// already-requested exit so the directory can eventually become
			// truthful without ever replaying the stop or starting a process.
			releaseHere = false
			go func() {
				defer release()
				if wait(a.ctx) == nil {
					a.post(func() { a.localStopFinished(r.id, r.sid, r.live) })
				}
			}()
			return result, errors.Join(remote.ErrOutcomeUnknown, closeErr, err)
		}
	}
	confirmedExit = true
	_, updated := onMain(a, func() bool {
		if a.live[r.id] != r.live {
			return false
		}
		if r.coreMode {
			if r.live.Running {
				a.terminalExited(r.id, r.live, exitCode)
			}
		} else {
			a.localStopFinished(r.id, r.sid, r.live)
		}
		a.syncPhone()
		a.save()
		return true
	})
	if !updated {
		return result, remote.ErrOutcomeUnknown
	}
	return result, nil
}

func (a *App) localStopFinished(id, sid string, live *liveSession) {
	if a.live[id] != live {
		return
	}
	live.Running, live.Lost = false, false
	live.gen++
	delete(a.live, id)
	if a.state.ActiveSession == id {
		a.state.ActiveSession = sid
		a.restoreHistory(sid)
	}
	a.syncProcessTargets()
	a.updateBadge()
	a.syncPhone()
	a.save()
}

// The backend's parent flag describes its actual lifecycle exception. Read
// after Kill, so descendants created after preview are included as well. An
// outliving child and its own subtree remain independent of this stop.
func waitCoreDescendants(ctx context.Context, c *hc.Client, parent string) error {
	for {
		terms, err := c.List(ctx, nil, true)
		if err != nil {
			return err
		}
		affected := map[string]bool{parent: true}
		for changed := true; changed; {
			changed = false
			for _, t := range terms {
				if t.DieWithParent && affected[t.Parent] && !affected[t.Address] {
					affected[t.Address], changed = true, true
				}
			}
		}
		pending := false
		for _, t := range terms {
			if t.Address != parent && affected[t.Address] && t.State != "finished" {
				pending = true
				break
			}
		}
		if !pending {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
