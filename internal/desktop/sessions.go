package desktop

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"
	"carrel/internal/datadir"
	"carrel/internal/workspace"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// commandFor is the command that starts agent in p with args, one per
// line. program is a custom agent's program, or the command line set for a
// known agent in Settings, "" for its own.
func commandFor(agent, program, args string, p workspace.Project) ([]string, error) {
	return commandWithPrompt(agent, program, args, p, "")
}

// The initial prompt is one argument, including newlines and shell characters.
func commandWithPrompt(agent, program, args string, p workspace.Project, prompt string, core ...bool) ([]string, error) {
	var cmd []string
	d, known := findAgentDef(agent)
	switch {
	case agent == "Shell":
		return nil, nil
	case known:
		cmd = agentproc.SplitArgs(program)
		if len(cmd) == 0 {
			cmd = []string{d.Program}
		}
		for _, dir := range p.Extra {
			if d.AddDir != "" {
				cmd = append(cmd, d.AddDir, dir)
			}
		}
		var configured []bool
		if len(core) > 1 {
			configured = core[1:2]
		}
		cmd = append(cmd, launchBrief(d, cmd, args, p.Extra, len(core) > 0 && core[0], configured...)...)
		if a := agentregistry.Get(agent); a != nil && a.Launch.ExtraDirs != nil {
			cmd = append(cmd, a.Launch.ExtraDirs(p.Extra)...)
		}
	default:
		if strings.TrimSpace(program) == "" {
			return nil, errors.New(T("Enter the program's name or path"))
		}
		cmd = []string{strings.TrimSpace(program)}
	}
	for _, arg := range strings.Split(strings.TrimSpace(args), "\n") {
		if strings.TrimSpace(arg) != "" {
			cmd = append(cmd, strings.TrimSpace(arg))
		}
	}
	if prompt != "" {
		if a := agentregistry.Get(agent); a != nil && a.Launch.Prompt != nil {
			cmd = append(cmd, a.Launch.Prompt(prompt)...)
		} else {
			cmd = append(cmd, "--", prompt)
		}
	}
	path, err := exec.LookPath(cmd[0])
	if err != nil {
		return nil, errors.New(Tf("%s not found. Install the CLI and put it on PATH, or give its full path.", cmd[0]))
	}
	cmd[0] = path
	if prompt != "" && runtime.GOOS == "windows" && (strings.EqualFold(filepath.Ext(path), ".cmd") || strings.EqualFold(filepath.Ext(path), ".bat")) {
		// npm supplies a PowerShell shim beside its batch shim. Passing task
		// text through cmd.exe would reinterpret newlines and metacharacters.
		ps := strings.TrimSuffix(path, filepath.Ext(path)) + ".ps1"
		if info, e := os.Stat(ps); e != nil || info.IsDir() {
			return nil, errors.New(T("For tasks, choose an executable or PowerShell script in the agent command settings"))
		}
		path, cmd[0] = ps, ps
	}
	if runtime.GOOS == "windows" && (strings.EqualFold(filepath.Ext(path), ".cmd") || strings.EqualFold(filepath.Ext(path), ".bat") || strings.EqualFold(filepath.Ext(path), ".ps1")) {
		// PowerShell single quotes preserve metacharacters and spaces in each argument.
		quoted := make([]string, len(cmd))
		for i, s := range cmd {
			quoted[i] = "'" + strings.ReplaceAll(s, "'", "''") + "'"
		}
		cmd = []string{"powershell.exe", "-NoLogo", "-NoProfile", "-Command", "& " + strings.Join(quoted, " ") + "; exit $LASTEXITCODE"}
	}
	return cmd, nil
}

func (a *App) newSessionForm() {
	if a.sessionProject(a.state.ActiveProject) == nil {
		a.openNewChat()
		return
	}
	agent := a.state.LastAgent
	if !slices.Contains(agentNames, agent) {
		agent = "Claude Code"
	}
	a.sessionForm = sessionForm{Open: true, Agent: agentLabel(agent)}
}

func (a *App) createSession() {
	f := a.sessionForm
	if f.ParentID != "" {
		if err := a.startSubagent(f); err != nil {
			a.sessionForm.Error = err.Error()
			return
		}
		a.sessionForm.Open = false
		return
	}
	a.withWorkProject(func(p *workspace.Project) {
		if err := a.startAgentIn(p, agentID(f.Agent), f.Name, f.Program, f.Args); err != nil {
			a.sessionForm.Error = err.Error()
			return
		}
		a.sessionForm.Open = false
	})
}

// startAgent starts an agent in a new terminal of the project in front.
func (a *App) startAgent(agent, name, program, args string) {
	a.withWorkProject(func(p *workspace.Project) {
		if err := a.startAgentIn(p, agent, name, program, args); err != nil {
			a.notify(err.Error())
		}
	})
}

func (a *App) startAgentIn(p *workspace.Project, agent, name, program, args string) error {
	if p == nil {
		return nil
	}
	s, err := a.spawnAgent(*p, agent, name, program, args)
	if err != nil {
		return err
	}
	a.state.ActiveSession = s.ID
	a.newChat.Open = false
	a.overview = false
	a.hideUsage()
	a.tasks.Open = false
	a.preview = nil
	a.previewRequest++
	a.save()
	return nil
}

// spawnAgent starts an agent in a new terminal of project p, leaving in
// front what is: the desktop puts it there, a phone does not.
func (a *App) spawnAgent(p workspace.Project, agent, name, program, args string) (workspace.Session, error) {
	return a.spawnAgentChild(p, agent, name, program, args, "", "")
}

func (a *App) spawnAgentChild(p workspace.Project, agent, name, program, args, parent, prompt string) (workspace.Session, error) {
	if agent != agentCustom {
		program = a.state.AgentCommands[agent]
	}
	if d, ok := findAgentDef(agent); ok {
		args = newSessionArgs(d, a.agentLaunch(agent), args)
	}
	command, err := commandWithPrompt(agent, program, args, p, prompt, a.core != nil && !a.state.LocalTerminals, !a.codexBriefAllowed)
	if err != nil {
		return workspace.Session{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = agentLabel(agent) + " · " + time.Now().Format("15:04")
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, ParentID: parent, Name: name, Agent: agent, Command: command, Cwd: p.Root, Created: time.Now(), Updated: time.Now()}
	if err = a.launch(s, p); err != nil {
		return workspace.Session{}, err
	}
	a.terminals = append(a.terminals, s)
	if parent != "" {
		s.Origin = "herdr"
		a.state.Sessions = append(a.state.Sessions, s)
		a.live[s.ID].SessionID = s.ID
		a.contentRevision++
	}
	a.state.LastAgent = agent
	a.releaseHistories()
	a.save()
	a.syncProcessTargets()
	return s, nil
}

// spawnShell starts a shell in a new terminal of project p, as spawnAgent.
func (a *App) spawnShell(p workspace.Project) (workspace.Session, error) {
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Shell", Name: T("Terminal"), Command: shellCommand(a.state.Shell), Cwd: p.Root, Created: time.Now(), Updated: time.Now()}
	if err := a.launch(s, p); err != nil {
		return workspace.Session{}, err
	}
	a.terminals = append(a.terminals, s)
	a.syncProcessTargets()
	return s, nil
}

// Keep the default Unix login shell in the session record so a later settings
// change cannot alter what restart runs. Windows captures the resolved shell
// from its process command line in the existing background monitor.
func shellCommand(configured []string) []string {
	if len(configured) > 0 || runtime.GOOS == "windows" {
		return slices.Clone(configured)
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
		}
	}
	return []string{shell, "-l"}
}

func (a *App) launch(s workspace.Session, p workspace.Project, prepared ...bool) error {
	if s.ParentID != "" && (a.core == nil || a.state.LocalTerminals) {
		return errors.New(T("Subagents require herdr-core"))
	}
	if a.dataDirectory.Pending != nil && a.dataDirectory.Pending.Mode == datadir.MoveWorktrees {
		return errors.New(T("Restart or cancel the data directory change before starting terminals"))
	}
	if a.worktreeLaunchBlocked() {
		return errors.New(T("Wait for the worktree operation to finish"))
	}
	p = a.checkoutProject(p, s.Cwd)
	checked := len(prepared) > 0 && prepared[0]
	if !checked {
		if err := validateLaunchPaths(s, p); err != nil {
			return err
		}
	}
	if len(a.live) >= 16 {
		a.releaseHistories()
		count := 0
		for _, l := range a.live {
			if l.Running {
				count++
			}
		}
		if count >= 16 {
			return errors.New(T("16 sessions are running. Stop one first."))
		}
	}
	if len(s.Command) == 0 && !checked {
		s.Command = slices.Clone(a.state.Shell)
	}
	id := s.ID
	live := &liveSession{Running: true, Created: time.Now()}
	dir := s.Cwd
	if dir == "" {
		dir = p.Root
	}
	if a.state.Session(id) != nil {
		live.SessionID = id
	}
	if a.core != nil && !a.state.LocalTerminals {
		return a.runCore(id, live, s, p, dir)
	}
	live.shellNames = shellNames(s.Command)
	t, err := a.newTerminal(id, live, terminal.Options{Command: s.Command, Dir: dir, Env: []string{"COLORFGBG=" + colorFgBg(), "CARREL_TERMINAL_ID=" + id, "CARREL_PROJECT_ROOT=" + p.Root, "CARREL_EXTRA_DIRS=" + strings.Join(p.Extra, string(os.PathListSeparator))}})
	if err != nil {
		return err
	}
	live.Term = t
	a.live[id] = live
	a.syncProcessTargets()
	return nil
}

func validateLaunchPaths(s workspace.Session, p workspace.Project) error {
	if s.Cwd != "" {
		if info, err := os.Stat(s.Cwd); err != nil || !info.IsDir() {
			return errors.New(T("This session's folder is missing"))
		}
	}
	if info, err := os.Stat(p.Root); err != nil || !info.IsDir() {
		return errors.New(T("The project's main folder is gone. Edit its folders."))
	}
	return nil
}

// newTerminal makes a view of live: its program (Command) or core stream (Conn).
func (a *App) newTerminal(id string, live *liveSession, opts terminal.Options) (*terminal.Terminal, error) {
	previousKey := opts.OnKey
	if live.Conn != nil {
		opts.ResizeByConn = true
	}
	opts.Font = a.terminalFont()
	opts.Theme = terminalTheme()
	opts.Transparent = true
	opts.MinimumContrast = minContrast()
	opts.Scrollback = 2 << 20
	opts.ImageLimit = 8 << 20
	opts.Padding = terminal.Padding{X: 20, Y: 14}
	opts.Cursor = terminal.CursorBar
	live.gen++
	live.titleRestart = false
	gen := live.gen
	opts.OnExit = func(code int) {
		a.post(func() {
			// A replaced view (after a reconnect) reports nothing.
			if a.live[id] != live || live.gen != gen || !live.Running {
				return
			}
			if live.Conn != nil {
				lost, exit := live.Conn.ended()
				if lost {
					live.Lost = true
					return
				}
				code = exit
			}
			a.terminalExited(id, live, code)
		})
	}
	// Typing marks activity; the list reorders when the terminal is left.
	// Bells and desktop notifications mean the program wants the person.
	ring := func(msg string) {
		a.post(func() {
			if a.live[id] == live && live.gen == gen && live.Running {
				a.ring(id, live, msg)
			}
		})
	}
	opts.OnBell = func() { ring("") }
	opts.OnNotify = func(title, body string) {
		if body == "" {
			body = title
		}
		ring(body)
	}
	var titleMu sync.Mutex
	lastTitle := ""
	seenTitle := false
	opts.OnTitle = func(title string) {
		titleMu.Lock()
		repeated := seenTitle && title == lastTitle
		lastTitle, seenTitle = title, true
		titleMu.Unlock()
		// TUI redraws can repeat OSC 0/2 on every keystroke. Unchanged
		// titles must not rebuild the workspace's model and session lists.
		// Spinner repeats still drive CodeBuddy's delayed status detection.
		if repeated && !spinnerTitle(title) {
			return
		}
		a.post(func() {
			if a.live[id] == live && live.gen == gen {
				live.title = title
				a.nameFromTitle(live)
				a.titleStatus(id, live)
			}
		})
	}
	opts.OpenLink = func(link string) bool { return a.openTerminalLink(id, link) }
	opts.OnPaste = func(d transfer.Data) bool {
		if live.Conn != nil {
			live.Conn.claimDesktopSize()
		}
		return a.pasteFiles(live, d)
	}
	opts.OnKey = func(mods ui.Modifiers, key ui.Key) bool {
		if a.terminalKey(mods, key) {
			return true
		}
		live.lastInput = time.Now()
		if key == ui.KeyEnter && mods == 0 {
			live.lastSubmit = live.lastInput
		}
		return previousKey != nil && previousKey(mods, key)
	}
	t, err := terminal.New(opts)
	if err == nil && live.Conn != nil {
		live.Conn.mu.Lock()
		live.Conn.screen = t
		_ = live.Conn.applySize()
		live.Conn.mu.Unlock()
	}
	return t, err
}

func (a *App) terminalExited(id string, l *liveSession, code int) {
	delete(a.coreFinished, l.SessionID)
	l.Running = false
	l.Status = agentStatus{}
	defer a.updateBadge()
	l.Lost = false
	l.ExitCode = code
	a.recordTaskTerminal(id, l)
	a.syncAgentActivities()
	if code == -1 && l.Conn == nil || l.StartErr != "" {
		a.taskLaunchFailed(id)
	}
	a.snapshotTerminal(id, l)
	if l.Conn != nil && l.Address != "" && a.core != nil {
		go a.discard(a.core, l.Address, false)
	}
	if id != a.state.ActiveSession && a.terminalInfo(id) == nil {
		_ = l.Term.Close()
		delete(a.live, id)
	}
	a.save()
	a.syncProcessTargets()
}

func (a *App) selectSession(id string) {
	a.hideUsage()
	a.tasks.Open = false
	s := a.state.Session(id)
	if s == nil {
		return
	}
	if old := a.live[a.state.ActiveSession]; old != nil && !old.History {
		a.snapshotTerminal(a.state.ActiveSession, old)
	}
	a.followWorktree(s.ProjectID, s.Cwd)
	a.state.ActiveSession = id
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.state.ActiveSession = tid
	}
	a.releaseHistories()
	a.newChat.Open = false
	a.overview = false
	a.preview = nil
	a.previewRequest++
	if a.state.ActiveSession == id {
		if t, ok := a.coreFinished[id]; ok && a.core != nil && a.live[id] == nil {
			a.restoreCoreFinished(id, t)
		} else {
			a.restoreHistory(id)
		}
	}
	a.save()
}

// resumeCommand starts a session's agent again: in its conversation, as
// the agent resumes one, when it has one, with the command set in Settings.
func (a *App) resumeCommand(s workspace.Session, p workspace.Project) ([]string, error) {
	p = a.checkoutProject(p, s.Cwd)
	args := ""
	d, known := findAgentDef(s.Agent)
	switch {
	case s.ExternalID != "" && known:
		args = strings.Join(append(slices.Clone(d.Resume), s.ExternalID), "\n")
	case s.ExternalID != "":
		args = s.ExternalID
	case known:
		// No conversation to resume: a new one, named from its start.
		args = newSessionArgs(d, a.agentLaunch(s.Agent), "")
	}
	return commandWithPrompt(s.Agent, a.state.AgentCommands[s.Agent], args, p, "", a.core != nil && !a.state.LocalTerminals, !a.codexBriefAllowed)
}

func (a *App) restartSession(id string) {
	if a.lifecycle[id] {
		a.notify(T("Another operation is in progress"))
		return
	}
	s := a.state.Session(id)
	if s == nil {
		return
	}
	p := a.sessionProject(s.ProjectID)
	if p == nil {
		return
	}
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.followWorktree(s.ProjectID, s.Cwd)
		a.state.ActiveSession = tid
		a.newChat.Open = false
		return
	}
	copy, err := a.resumeSessionProcess(id)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.followWorktree(copy.ProjectID, copy.Cwd)
	a.state.ActiveSession = copy.ID
	a.newChat.Open = false
	a.overview = false
	a.save()
}

// resumeSessionProcess keeps navigation with the caller. Both the local menu
// and a remote operation use the same command and stable-session binding.
func (a *App) resumeSessionProcess(id string, prepared ...workspace.Session) (workspace.Session, error) {
	s := a.state.Session(id)
	if s == nil {
		return workspace.Session{}, errors.New("session_gone")
	}
	p := a.sessionProject(s.ProjectID)
	if p == nil {
		return workspace.Session{}, errors.New("project_gone")
	}
	for tid, l := range a.live {
		if (tid == id || l.SessionID == id) && (l.Running || l.operation) {
			return workspace.Session{}, errors.New("session_busy")
		}
	}
	copy := *s
	if len(prepared) > 0 {
		copy.Command = slices.Clone(prepared[0].Command)
	} else if s.ExternalID != "" || len(s.Command) == 0 && s.Agent != "Shell" {
		command, err := a.resumeCommand(*s, *p)
		if err != nil {
			return workspace.Session{}, err
		}
		copy.Command = command
	}
	if l := a.live[id]; l != nil {
		if l.Running {
			return workspace.Session{}, errors.New("session_busy")
		}
		_ = l.Term.Close()
		delete(a.live, id)
	}
	copy.ID = workspace.ID()
	if err := a.launch(copy, *p, len(prepared) > 0); err != nil {
		return workspace.Session{}, err
	}
	// The terminal goes on as this session, rather than one more found
	// running under the same name.
	a.live[copy.ID].SessionID = id
	a.terminals = append(a.terminals, copy)
	a.syncProcessTargets()
	a.save()
	return copy, nil
}

func resumeLabel(s workspace.Session) string {
	if s.ExternalID != "" {
		return T("Resume")
	}
	return T("Restart")
}
func (a *App) closeSession(id string) {
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.stopLocalTerminal(tid, true)
		return
	}
	if l := a.live[id]; l != nil {
		if !l.History {
			a.snapshot(id, l.Term)
		}
		_ = l.Term.Close()
		delete(a.live, id)
	}
	a.save()
	if a.state.ActiveSession == id {
		a.restoreHistory(id)
	}
}
func (a *App) releaseHistories() {
	for id, l := range a.live {
		if !l.Running && id != a.state.ActiveSession && (l.History || !slices.ContainsFunc(a.terminals, func(t workspace.Session) bool { return t.ID == id })) {
			if !l.History {
				a.snapshotTerminal(id, l)
			}
			_ = l.Term.Close()
			delete(a.live, id)
		}
	}
}

// A restored terminal only displays its persisted screen; it cannot run commands.
type historyConn struct {
	done chan struct{}
	once sync.Once
}

func (h *historyConn) Read([]byte) (int, error)    { <-h.done; return 0, io.EOF }
func (h *historyConn) Write(p []byte) (int, error) { return len(p), nil }
func (h *historyConn) Close() error                { h.once.Do(func() { close(h.done) }); return nil }

func (a *App) restoreHistory(id string) {
	if a.live[id] != nil {
		return
	}
	if a.state.Session(id) == nil {
		return
	}
	a.releaseHistories()
	if b, ok := a.historyPending[id]; ok {
		a.restoreSnapshot(id, b)
		return
	}
	go func() {
		b, err := a.store.History(id)
		a.post(func() {
			if err != nil || a.state.ActiveSession != id || a.live[id] != nil {
				return
			}
			a.restoreSnapshot(id, b)
		})
	}()
}

func (a *App) restoreSnapshot(id string, b []byte) {
	s := a.state.Session(id)
	if s == nil {
		return
	}
	t, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminalTheme(), Transparent: true, MinimumContrast: minContrast(), Font: a.terminalFont(), Scrollback: 2 << 20, Padding: terminal.Padding{X: 20, Y: 14}, NoBlink: true, OnKey: a.terminalKey,
		OpenLink: func(link string) bool { return a.openTerminalLink(id, link) }})
	if err != nil {
		a.notify(err.Error())
		return
	}
	t.Resize(max(80, s.Cols), max(24, s.Rows))
	t.Feed(b)
	a.live[id] = &liveSession{Term: t, History: true}
}

// askRemoveSession takes a session off the list once the person agrees;
// a running one is stopped.
func (a *App) askRemoveSession(id string) {
	text := T("Remove this session from the list? Its agent keeps its own transcript.")
	if _, l := a.sessionTerminal(id); l != nil && l.Running {
		text = T("Stop this session and remove it from the list? Its agent keeps its own transcript.")
	}
	a.ask(text, func() { a.removeSession(id) })
}

// removeSession takes a session off the list: its terminal ends and its
// snapshot is deleted. An agent's conversation stays away until the agent
// writes to it again, as when it is resumed elsewhere.
func (a *App) removeSession(id string) {
	a.contentRevision++
	s := a.state.Session(id)
	if s == nil {
		return
	}
	// Capture the record before closing: terminal cleanup can update state.
	copy := *s
	if tid, l := a.sessionTerminal(id); l != nil && !l.History {
		a.closeTerminal(tid)
	}
	if l := a.live[id]; l != nil {
		_ = l.Term.Close()
		delete(a.live, id)
	}
	if copy.ExternalID != "" || copy.Origin == "herdr" {
		if a.state.Removed == nil {
			a.state.Removed = map[string]time.Time{}
		}
		a.state.Removed[id] = copy.Updated
	}
	if t, ok := a.coreFinished[id]; ok {
		if a.core != nil {
			a.retireCore(a.core, t.Address, false)
		}
		delete(a.coreFinished, id)
	}
	a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(x workspace.Session) bool { return x.ID == id })
	a.forget(id)
	if a.state.ActiveSession == id {
		a.state.ActiveSession = ""
		for _, t := range a.terminals {
			if t.ProjectID == a.state.ActiveProject && a.inCurrentWorktree(t) {
				a.state.ActiveSession = t.ID
				break
			}
		}
	}
	a.updateBadge()
	a.save()
}
