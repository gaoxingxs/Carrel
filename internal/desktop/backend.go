package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
)

// Terminals run in herdr-core when it is installed, so they outlive the
// window and a closed window only detaches them. Without it they run in a
// local ConPTY owned by this process.

const (
	labelApp     = "carrel" // the data directory's key: several instances may share one core
	labelID      = "carrel.id"
	labelProject = "carrel.project"
	labelAgent   = "carrel.agent"
	labelName    = "carrel.name"
	labelSession = "carrel.session"
	labelParent  = "carrel.parent"
	// labelLegacy is labelApp as AgentDesk named it, and its labels.
	labelLegacy = "agentdesk"
)

// coreSession is Carrel's own core. The default one is shared, and starting
// it brings back the terminals other apps keep.
const coreSession = "carrel"

var terminalID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func storeKey(dir string) string {
	return workspace.StoreKey(dir)
}

func (a *App) coreLabels() map[string]string {
	if a.state.CoreKey != "" {
		return map[string]string{labelApp: a.state.CoreKey}
	}
	return map[string]string{labelApp: storeKey(a.store.Dir)}
}

// legacyKeys are the keys AgentDesk gave the terminals of this workspace:
// of the same directory, and of legacy once its data moved here, which no
// running AgentDesk then uses.
func legacyKeys(data, legacy string) []string {
	keys := []string{storeKey(data)}
	if legacy != "" && !workspace.Pending(data, legacy) {
		keys = append(keys, storeKey(legacy))
	}
	return keys
}

// legacyRunning reports whether AgentDesk is open.
func legacyRunning() bool {
	procs, _ := agentproc.Snapshot()
	return slices.ContainsFunc(procs, func(p agentproc.Process) bool {
		return strings.EqualFold(strings.TrimSuffix(filepath.Base(p.Name), ".exe"), "AgentDesk")
	})
}

// adoptCore gives the terminals AgentDesk left in the core for this
// workspace its labels, so they come back as its own.
func adoptCore(ctx context.Context, c *hc.Client, keys []string, own string) error {
	for _, key := range keys {
		terms, err := c.List(ctx, map[string]string{labelLegacy: key}, true)
		if err != nil {
			return err
		}
		for _, t := range terms {
			labels := map[string]string{labelLegacy: "", labelApp: own}
			for k, v := range t.Labels {
				if name, ok := strings.CutPrefix(k, labelLegacy+"."); ok {
					labels[k], labels[labelApp+"."+name] = "", v
				}
			}
			if err := c.Label(ctx, t.Address, labels); err != nil {
				return err
			}
		}
	}
	return nil
}

// coreConn is a MyGo terminal's Conn before and after its core stream
// exists: the view opens at once while the core starts the program.
type coreConn struct {
	mu         sync.Mutex
	cond       *sync.Cond
	stream     *hc.Stream
	err        error
	writes     [][]byte
	cols, rows int
	closed     bool
	screen     *terminal.Terminal
	phoneSizes []*phoneSize
	applied    [2]int
}

func newCoreConn(cols, rows int) *coreConn {
	c := &coreConn{cols: cols, rows: rows}
	c.cond = sync.NewCond(&c.mu)
	return c
}

func (c *coreConn) attach(s *hc.Stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		_ = s.Close()
		return
	}
	c.stream = s
	for _, w := range c.writes {
		_, _ = s.Write(w)
	}
	c.writes = nil
	_ = c.applySize()
	c.cond.Broadcast()
}

func (c *coreConn) fail(err error) {
	c.mu.Lock()
	c.err = err
	c.cond.Broadcast()
	c.mu.Unlock()
}

func (c *coreConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	for c.stream == nil && c.err == nil && !c.closed {
		c.cond.Wait()
	}
	s := c.stream
	c.mu.Unlock()
	if s == nil {
		return 0, io.EOF
	}
	return s.ReadResized(p, func(size hc.Size) {
		c.mu.Lock()
		screen := c.screen
		c.mu.Unlock()
		if screen != nil {
			screen.Resize(size.Cols, size.Rows)
		}
	})
}

func (c *coreConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	s := c.stream
	if s == nil {
		if !c.closed && c.err == nil {
			c.writes = append(c.writes, slices.Clone(p))
		}
		c.mu.Unlock()
		return len(p), nil
	}
	c.mu.Unlock()
	return s.Write(p)
}

func (c *coreConn) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cols, c.rows = cols, rows
	return c.applySize()
}

// Close detaches. The program keeps running in the core.
func (c *coreConn) Close() error {
	c.mu.Lock()
	c.closed = true
	s := c.stream
	c.cond.Broadcast()
	c.mu.Unlock()
	if s != nil {
		return s.Close()
	}
	return nil
}

// ended says how the stream ended: lost is a dropped connection while the
// program may still run; otherwise code is the exit code (-1 if unknown).
func (c *coreConn) ended() (lost bool, code int) {
	c.mu.Lock()
	s, err := c.stream, c.err
	c.mu.Unlock()
	if s == nil {
		return err == nil, -1
	}
	reason, exit := s.End()
	if reason == "" {
		return true, -1
	}
	if exit != nil {
		return false, *exit
	}
	return false, -1
}

// startCore connects to herdr-core when it is installed, and keeps the
// connection up; once is enough, as after an install.
func (a *App) startCore() {
	path := findHC()
	if a.coreRunning || path == "" {
		return
	}
	a.coreRunning = true
	filter, legacy := a.coreLabels(), a.legacyKeys
	go func() {
		wait := time.Second
		for a.ctx.Err() == nil {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			c, err := hc.Connect(ctx, path)
			if err == nil {
				err = adoptCore(ctx, c, legacy, filter[labelApp])
				if err != nil {
					_ = c.Close()
				}
			}
			cancel()
			if err != nil {
				why := err.Error()
				a.post(func() { a.coreErr = why })
			}
			if err == nil {
				wait = time.Second
				a.watchCore(c, filter[labelApp])
				_ = c.Close()
				a.post(func() { a.coreLost(c) })
			}
			select {
			case <-time.After(wait):
			case <-a.ctx.Done():
				return
			}
			wait = min(wait*2, 30*time.Second)
		}
	}()
}

// coreEvent applies an event of the core's subscription, from its goroutine.
func (a *App) coreEvent(e hc.Event) {
	address := e.Params.Terminal
	switch e.Params.Type {
	case "status":
		var d struct {
			Status *hc.Status `json:"status"`
		}
		if json.Unmarshal(e.Params.Data, &d) == nil {
			a.post(func() { a.coreStatus(address, d.Status) })
		}
	case "foreground":
		var f *hc.Foreground
		if json.Unmarshal(e.Params.Data, &f) == nil && f != nil {
			cwd := f.Cwd
			a.post(func() { a.shellMoved(address, cwd) })
		}
	}
}

// coreReady brings back the terminals this data directory left in the core,
// and reattaches those whose connection dropped.
func (a *App) coreReady(c *hc.Client, terms []hc.Terminal) {
	reconnected := a.core != c
	a.core = c
	a.coreErr = ""
	a.coreVersion = c.Hello.Version
	a.linkCoreSessions(terms)
	slices.SortFunc(terms, func(x, y hc.Terminal) int { return int(x.CreatedMs - y.CreatedMs) })
	seen := map[string]bool{}
	if reconnected {
		for address := range a.coreRetiring {
			a.retireCore(c, address, true)
		}
	}
	for _, t := range terms {
		if a.coreRetiring[t.Address] {
			continue
		}
		id := t.Labels[labelID]
		if _, removed := a.state.Removed[id]; removed {
			a.retireCore(c, t.Address, t.State == "live")
			continue
		}
		if _, removed := a.state.Removed[t.Labels[labelSession]]; removed {
			a.retireCore(c, t.Address, t.State == "live")
			continue
		}
		if !terminalID.MatchString(id) {
			continue
		}
		seen[t.Address] = true
		l := a.live[id]
		if t.State != "live" {
			if l != nil && l.Address == t.Address && l.Lost {
				code := -1
				if t.ExitCode != nil {
					code = *t.ExitCode
				}
				a.terminalExited(id, l, code)
			}
			// Unviewed children retain their final screen in core until opened.
			if t.Labels[labelParent] == "" {
				go a.discard(c, t.Address, false)
			}
			continue
		}
		if l != nil {
			if l.Address == t.Address && l.Lost {
				a.attachCore(id, l, t)
			}
			if t.Status != nil {
				a.coreStatus(t.Address, t.Status)
			}
			continue
		}
		p := a.state.Project(t.Labels[labelProject])
		if p == nil {
			// Its project was removed from this workspace.
			go a.discard(c, t.Address, true)
			continue
		}
		s := workspace.Session{ID: id, ProjectID: p.ID, ParentID: t.Labels[labelParent], Agent: t.Labels[labelAgent], Name: t.Labels[labelName], Command: t.Argv, Cwd: t.Cwd, Created: time.UnixMilli(t.CreatedMs), Updated: time.UnixMilli(t.CreatedMs)}
		if s.Agent == "" {
			s.Agent = "Shell"
		}
		live := &liveSession{Running: true, Created: s.Created}
		if sid := t.Labels[labelSession]; a.state.Session(sid) != nil {
			live.SessionID = sid
		}
		if t.Foreground != nil {
			live.ShellCwd = t.Foreground.Cwd
		}
		if a.attachCore(id, live, t) != nil {
			continue
		}
		if t.Status != nil {
			live.Status = agentStatus{State: t.Status.State, Kind: t.Status.Kind, Msg: t.Status.Msg, Since: time.Now()}
			live.reported = t.Status.State != ""
		}
		a.terminals = append(a.terminals, s)
		if p.ID == a.state.ActiveProject && a.inCurrentWorktree(s) && (a.state.ActiveSession == "" || a.state.ActiveSession == live.SessionID) {
			a.state.ActiveSession = id
			a.releaseHistories()
		}
	}
	for id, l := range a.live {
		if l.Lost && !seen[l.Address] {
			a.terminalExited(id, l, -1)
		}
	}
	a.syncProcessTargets()
	a.syncLabels()
	a.updateBadge()
	// The terminals back, placeholders of agents that ended go.
	if a.catalogLoaded {
		a.mergeCatalog()
	}
}

func (a *App) coreLost(c *hc.Client) {
	if a.core == c {
		a.core = nil
	}
}

// attachCore opens a view on a live core terminal, replacing the view of a
// dropped connection.
func (a *App) attachCore(id string, live *liveSession, t hc.Terminal) error {
	cols, rows := max(t.Cols, 20), max(t.Rows, 5)
	conn := newCoreConn(cols, rows)
	old := live.Term
	live.Conn, live.Address, live.Lost = conn, t.Address, false
	if t.PID != nil {
		live.ShellPID = *t.PID
	}
	term, err := a.newTerminal(id, live, terminal.Options{Conn: conn})
	if err != nil {
		live.Lost = true
		a.notify(err.Error())
		return err
	}
	live.Term = term
	a.live[id] = live
	if old != nil {
		_ = old.Close()
	}
	c, address, display := a.core, t.Address, coreDisplay()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		s, err := c.AttachOrdered(ctx, address, cols, rows, 2000, display)
		if err != nil {
			// A short-lived child can finish between the list and attach.
			// Core refuses attachment after exit but retains the final screen.
			if ended, getErr := c.Get(ctx, address); getErr == nil && ended.State == "finished" {
				if text, readErr := c.Read(ctx, address, 2000); readErr == nil {
					a.post(func() {
						if a.live[id] != live || live.Conn != conn {
							return
						}
						live.Term.Feed(coreHistory(text))
						code := -1
						if ended.ExitCode != nil {
							code = *ended.ExitCode
						}
						a.terminalExited(id, live, code)
						_ = conn.Close()
					})
					return
				}
			}
			why := err.Error()
			a.post(func() {
				if a.live[id] == live && live.Conn == conn {
					live.StartErr = why
				}
			})
			conn.fail(err)
			return
		}
		conn.attach(s)
	}()
	return nil
}

// runCore starts a program in the core behind an already open view.
func (a *App) runCore(id string, live *liveSession, s workspace.Session, p workspace.Project, dir string) error {
	cols, rows := max(s.Cols, 120), max(s.Rows, 32)
	conn := newCoreConn(cols, rows)
	live.Conn = conn
	term, err := a.newTerminal(id, live, terminal.Options{Conn: conn})
	if err != nil {
		return err
	}
	live.Term = term
	a.live[id] = live
	labels := a.coreLabels()
	labels[labelID] = id
	labels[labelProject] = p.ID
	labels[labelAgent] = s.Agent
	labels[labelName] = s.Name
	opts := hc.RunOptions{Argv: s.Command, Cwd: dir, Labels: labels, Size: &hc.Size{Cols: cols, Rows: rows}, Display: coreDisplay(), Env: clearSessionMarks(map[string]string{
		"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "Carrel", "COLORFGBG": colorFgBg(),
		"CARREL_PROJECT_ROOT": p.Root, "CARREL_EXTRA_DIRS": strings.Join(p.Extra, string(os.PathListSeparator)),
	})}
	if s.ParentID != "" {
		_, parent := a.sessionTerminal(s.ParentID)
		if parent != nil && parent.Running && !parent.Lost {
			opts.Parent = parent.Address
		}
		labels[labelParent] = s.ParentID
	}
	// hc run in the terminal reaches the core it runs in.
	if hc.Session != "" {
		opts.Env["HC_SESSION"] = hc.Session
	}
	c := a.core
	a.coreStarting++
	go func() {
		defer a.post(func() { a.coreStarting-- })
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		t, err := c.Run(ctx, opts)
		var stream *hc.Stream
		if err == nil {
			stream, err = c.AttachOrdered(ctx, t.Address, cols, rows, 0, opts.Display)
		}
		if err != nil {
			why := err.Error()
			a.post(func() {
				if a.live[id] == live {
					live.StartErr = why
				}
			})
			conn.fail(err)
			if t.Address != "" {
				a.post(func() { a.retireCore(c, t.Address, true) })
			}
			return
		}
		conn.attach(stream)
		a.post(func() {
			if a.live[id] != live {
				// Closed while it started.
				a.retireCore(c, t.Address, true)
				return
			}
			live.Address = t.Address
			if record := a.terminalInfo(id); record != nil && record.Agent == "Shell" && len(record.Command) == 0 && len(t.Argv) > 0 {
				record.Command = slices.Clone(t.Argv)
			}
			if t.PID != nil {
				live.ShellPID = *t.PID
			}
			a.syncLabels()
			a.syncProcessTargets()
		})
	}()
	return nil
}

// discard ends a core terminal if asked and removes its finished record.
func (a *App) discard(c *hc.Client, address string, kill bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if kill {
		_ = c.Kill(ctx, address)
	}
	for ctx.Err() == nil {
		err := c.Remove(ctx, address)
		var e *hc.Error
		if err == nil || errors.As(err, &e) && e.Data.Kind == "not_found" {
			return true
		}
		if !errors.As(err, &e) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// Removal stays blocked until core confirms that a closed terminal ended.
// A failed disconnect cannot be treated as proof that its process stopped.
func (a *App) retireCore(c *hc.Client, address string, kill bool) {
	if a.coreRetiring == nil {
		a.coreRetiring = map[string]bool{}
	}
	a.coreRetiring[address] = true
	go func() {
		if a.discard(c, address, kill) {
			a.post(func() { delete(a.coreRetiring, address) })
		}
	}()
}

// syncLabels records each core terminal's conversation, so a later window
// shows it bound again.
func (a *App) syncLabels() {
	if a.core == nil {
		return
	}
	for _, l := range a.live {
		parent := ""
		if s := a.state.Session(l.SessionID); s != nil {
			parent = s.ParentID
		}
		if l.Conn == nil || l.Address == "" || !l.Running || l.labeled == l.SessionID && l.labeledParent == parent {
			continue
		}
		c, address, sid := a.core, l.Address, l.SessionID
		l.labeled = sid
		l.labeledParent = parent
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			defer cancel()
			if err := c.Label(ctx, address, map[string]string{labelSession: sid, labelParent: parent}); err != nil {
				a.post(func() {
					if l.labeled == sid {
						l.labeled = ""
					}
				})
			}
		}()
	}
}

func (a *App) shellMoved(address, cwd string) {
	for _, l := range a.live {
		if l.Address == address {
			l.ShellCwd = cwd
		}
	}
}

func (a *App) backendName() string {
	if a.core != nil {
		return "herdr-core " + a.coreVersion
	}
	return T("Local terminals")
}

// shellNames are the executable names a local terminal's own process has.
func shellNames(command []string) []string {
	if len(command) > 0 {
		return []string{filepath.Base(command[0])}
	}
	if runtime.GOOS == "windows" {
		return []string{"pwsh.exe", "powershell.exe", filepath.Base(os.Getenv("COMSPEC")), "cmd.exe"}
	}
	return []string{filepath.Base(os.Getenv("SHELL")), "sh", "bash", "zsh", "fish"}
}

// matchShell finds a local terminal's process: an unclaimed child of this
// process with the shell's name, the earliest started since the terminal.
// Terminals are matched in the order they were created.
func matchShell(self int, procs []agentproc.Process, names []string, claimed map[int]bool, created time.Time, start func(int) time.Time) (int, time.Time) {
	best, bestStart := 0, time.Time{}
	for _, p := range procs {
		if p.Parent != self || claimed[p.PID] || !slices.ContainsFunc(names, func(n string) bool {
			return n != "" && strings.EqualFold(strings.TrimPrefix(filepath.Base(p.Name), "-"), n)
		}) {
			continue
		}
		st := start(p.PID)
		// Local launch is deferred until after live.Created. Accepting an
		// earlier shell can bind a still-exiting terminal from the previous
		// window, so stopping this view would wait for the wrong process.
		if !st.IsZero() && st.Before(created) {
			continue
		}
		if best == 0 || (!st.IsZero() && st.Before(bestStart)) {
			best, bestStart = p.PID, st
		}
	}
	return best, bestStart
}

// coreDisplay is what core terminals look like in the theme in use, which
// the core tells programs that ask: agents choose their light or dark
// colors by the background (OSC 11), which is otherwise the core's own dark
// one.
func coreDisplay() *hc.Display {
	t := terminalTheme()
	hex := func(c style.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	return &hc.Display{Fg: hex(t.Foreground), Bg: hex(t.Background), Cursor: hex(t.Cursor)}
}

// colorFgBg is the theme as COLORFGBG has it, the text's color and the
// background's among the 16: agents read it when the terminal does not
// answer for its colors, as a local one does not, its query lost in ConPTY.
func colorFgBg() string {
	if dark {
		return "15;0"
	}
	return "0;15"
}

// redisplayCore attaches the core terminals again with the theme in use, as
// the core learns a viewer's colors only as it attaches. Programs started
// since, or asking again, see the new background.
func (a *App) redisplayCore() {
	if a.core == nil {
		return
	}
	for id, l := range a.live {
		if l.Conn == nil || l.Address == "" || !l.Running || l.Lost {
			continue
		}
		cols, rows := l.Term.Size()
		_ = a.attachCore(id, l, hc.Terminal{Address: l.Address, Cols: cols, Rows: rows})
	}
}
