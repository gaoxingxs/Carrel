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

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

var agentNames = []string{"Shell", "Claude Code", "Codex", "Pi", "Gemini CLI", "OpenCode", "自定义"}

func commandFor(agent, program, args string, p workspace.Project) ([]string, error) {
	var cmd []string
	switch agent {
	case "Shell":
		return nil, nil
	case "Claude Code":
		cmd = []string{"claude"}
		for _, dir := range p.Extra {
			cmd = append(cmd, "--add-dir", dir)
		}
	case "Codex":
		cmd = []string{"codex"}
		for _, dir := range p.Extra {
			cmd = append(cmd, "--add-dir", dir)
		}
	case "Gemini CLI":
		cmd = []string{"gemini"}
		if len(p.Extra) > 0 {
			cmd = append(cmd, "--include-directories", strings.Join(p.Extra, ","))
		}
	case "OpenCode":
		cmd = []string{"opencode"}
	case "Pi":
		cmd = []string{"pi"}
	default:
		if strings.TrimSpace(program) == "" {
			return nil, errors.New("请输入可执行文件路径")
		}
		cmd = []string{strings.TrimSpace(program)}
	}
	for _, arg := range strings.Split(strings.TrimSpace(args), "\n") {
		if strings.TrimSpace(arg) != "" {
			cmd = append(cmd, strings.TrimSpace(arg))
		}
	}
	path, err := exec.LookPath(cmd[0])
	if err != nil {
		return nil, errors.New("未找到 " + cmd[0] + "，请先安装 CLI 并加入 PATH，或使用自定义路径")
	}
	cmd[0] = path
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
	if a.state.Project(a.state.ActiveProject) == nil {
		a.editProject("")
		return
	}
	agent := a.state.LastAgent
	if !slices.Contains(agentNames, agent) {
		agent = "Claude Code"
	}
	a.sessionForm = sessionForm{Open: true, Agent: agent}
}

func (a *App) createSession() {
	p := a.state.Project(a.state.ActiveProject)
	if p == nil {
		return
	}
	f := a.sessionForm
	command, err := commandFor(f.Agent, f.Program, f.Args, *p)
	if err != nil {
		a.sessionForm.Error = err.Error()
		return
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = f.Agent + " · " + time.Now().Format("15:04")
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Name: name, Agent: f.Agent, Command: command, Cwd: p.Root, Created: time.Now(), Updated: time.Now()}
	if err = a.launch(s, *p); err != nil {
		a.sessionForm.Error = err.Error()
		return
	}
	a.terminals = append(a.terminals, s)
	a.state.ActiveSession = s.ID
	a.state.LastAgent = f.Agent
	a.releaseHistories()
	a.sessionForm.Open = false
	a.preview = nil
	a.save()
	a.syncProcessTargets()
}

func (a *App) launch(s workspace.Session, p workspace.Project) error {
	if len(a.live) >= 16 {
		a.releaseHistories()
		count := 0
		for _, l := range a.live {
			if l.Running {
				count++
			}
		}
		if count >= 16 {
			return errors.New("已有 16 个运行中的会话，请先停止一个")
		}
	}
	if info, err := os.Stat(p.Root); err != nil || !info.IsDir() {
		return errors.New("项目主目录已不存在，请修改项目目录")
	}
	if len(s.Command) == 0 {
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
	if a.core != nil {
		return a.runCore(id, live, s, p, dir)
	}
	live.shellNames = shellNames(s.Command)
	t, err := a.newTerminal(id, live, terminal.Options{Command: s.Command, Dir: dir, Env: []string{"AGENTDESK_PROJECT_ROOT=" + p.Root, "AGENTDESK_EXTRA_DIRS=" + strings.Join(p.Extra, string(os.PathListSeparator))}})
	if err != nil {
		return err
	}
	live.Term = t
	a.live[id] = live
	a.syncProcessTargets()
	return nil
}

// newTerminal makes a view of live: its program (Command) or core stream (Conn).
func (a *App) newTerminal(id string, live *liveSession, opts terminal.Options) (*terminal.Terminal, error) {
	opts.Font = terminal.Font{Family: a.monoFont(), Size: a.state.FontSize}
	opts.Theme = terminalTheme()
	opts.MinimumContrast = minContrast()
	opts.Scrollback = 2 << 20
	opts.ImageLimit = 8 << 20
	opts.Padding = terminal.Padding{X: 20, Y: 14}
	opts.Cursor = terminal.CursorBar
	live.gen++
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
	opts.OnKey = func(_ ui.Modifiers, _ ui.Key) bool {
		live.lastInput = time.Now()
		return false
	}
	return terminal.New(opts)
}

func (a *App) terminalExited(id string, l *liveSession, code int) {
	l.Running = false
	l.Status = agentStatus{}
	defer a.updateBadge()
	l.Lost = false
	l.ExitCode = code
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
	s := a.state.Session(id)
	if s == nil {
		return
	}
	if old := a.live[a.state.ActiveSession]; old != nil && !old.History {
		a.snapshotTerminal(a.state.ActiveSession, old)
	}
	if s.ProjectID != a.state.ActiveProject {
		a.selectProject(s.ProjectID)
	}
	a.state.ActiveSession = id
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.state.ActiveSession = tid
	}
	a.releaseHistories()
	a.preview = nil
	a.previewRequest++
	if a.state.ActiveSession == id {
		a.restoreHistory(id)
	}
	a.save()
}

func (a *App) restartSession(id string) {
	s := a.state.Session(id)
	if s == nil {
		return
	}
	p := a.state.Project(s.ProjectID)
	if p == nil {
		return
	}
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.state.ActiveSession = tid
		return
	}
	copy := *s
	if s.ExternalID != "" {
		args := s.ExternalID
		switch s.Agent {
		case "Codex":
			args = "resume\n" + s.ExternalID
		case "Claude Code":
			args = "--resume\n" + s.ExternalID
		case "Gemini CLI":
			args = "--resume\n" + s.ExternalID
		case "OpenCode", "Pi":
			args = "--session\n" + s.ExternalID
		}
		command, err := commandFor(s.Agent, "", args, *p)
		if err != nil {
			a.notify(err.Error())
			return
		}
		copy.Command = command
	} else if len(s.Command) == 0 && s.Agent != "Shell" {
		command, err := commandFor(s.Agent, "", "", *p)
		if err != nil {
			a.notify(err.Error())
			return
		}
		copy.Command = command
	}
	if l := a.live[id]; l != nil {
		if l.Running {
			a.notify("请先停止当前进程")
			return
		}
		_ = l.Term.Close()
		delete(a.live, id)
	}
	copy.ID = workspace.ID()
	if err := a.launch(copy, *p); err != nil {
		a.notify(err.Error())
		return
	}
	if s.ExternalID != "" {
		a.live[copy.ID].SessionID = id
	}
	a.terminals = append(a.terminals, copy)
	a.state.ActiveSession = copy.ID
	a.save()
}

func resumeLabel(s workspace.Session) string {
	if s.ExternalID != "" {
		return "恢复会话"
	}
	return "重新启动"
}
func (a *App) closeSession(id string) {
	if tid, l := a.sessionTerminal(id); l != nil && l.Running {
		a.closeTerminal(tid)
		a.state.ActiveSession = id
		a.restoreHistory(id)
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
	t, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminalTheme(), MinimumContrast: minContrast(), Font: terminal.Font{Family: a.monoFont(), Size: a.state.FontSize}, Scrollback: 2 << 20, Padding: terminal.Padding{X: 20, Y: 14}, NoBlink: true})
	if err != nil {
		a.notify(err.Error())
		return
	}
	t.Resize(max(80, s.Cols), max(24, s.Rows))
	t.Feed(b)
	a.live[id] = &liveSession{Term: t, History: true}
}
