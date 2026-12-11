package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
)

// A process target is a running terminal: its PID from the core, or for a
// local terminal the names and creation time that find it among our children.
type processTarget struct {
	ID      string
	PID     int
	Names   []string
	Created time.Time
	Term    *terminal.Terminal
	Gen     int
}

func (a *App) startDiscovery() {
	roots := agents.DefaultRoots()
	if a.discoveryRoots != nil {
		roots = *a.discoveryRoots
	}
	cat := agents.New(roots, filepath.Join(a.store.Dir, "agent-catalog.json"))
	go cat.Run(a.ctx, a.catalogRefresh, func(records []agents.Record) {
		a.post(func() { a.catalogRecords, a.catalogLoaded = records, true; a.mergeCatalog() })
	})
	go a.monitorProcesses()
}

func (a *App) mergeCatalog() {
	changed := false
	for _, r := range a.catalogRecords {
		projectID := a.projectForCwd(r.Cwd)
		if projectID == "" {
			continue
		}
		id := r.Key()
		s := a.state.Session(id)
		if at, removed := a.state.Removed[id]; removed && s == nil {
			if !r.Updated.After(at) {
				continue
			}
			delete(a.state.Removed, id)
		}
		if s == nil {
			a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: id, ProjectID: projectID, Agent: r.Agent, ExternalID: r.ID, Cwd: r.Cwd, Origin: "catalog", SourcePath: r.Path, Name: r.Title, Created: r.Created, Updated: r.Updated})
			changed = true
			continue
		}
		name := s.Name
		if !s.CustomName {
			name = r.Title
		}
		if s.Name != name || s.Updated != r.Updated || s.ProjectID != projectID || s.SourcePath != r.Path {
			s.Name = name
			s.Updated = r.Updated
			s.ProjectID = projectID
			s.SourcePath = r.Path
			changed = true
		}
	}
	// Earlier versions persisted a task's still-starting terminal before
	// discovering its transcript. The task keeps the exact identity pair,
	// including after that terminal has exited or the app has restarted.
	for _, task := range a.state.Tasks {
		if a.mergeTerminalRecord(task.TerminalID, task.SessionID) {
			changed = true
		}
	}
	if a.dropVanished() {
		changed = true
	}
	// One binding can disambiguate another terminal from the same catalog
	// batch. Finish that work regardless of map order, without waiting for
	// another transcript write.
	for {
		bound := false
		for id, l := range a.live {
			if l.Running && l.Detected.Name != "" && a.associateConversation(id, l) {
				bound, changed = true, true
			}
		}
		if !bound {
			break
		}
	}
	if changed {
		a.contentRevision++
		a.save()
	}
}

// dropVanished removes conversations whose transcript the provider deleted:
// they can no longer be resumed; and placeholders of agents that ended. One
// still running in a terminal stays. Only after the first complete scan,
// when an absent record means a deleted one.
func (a *App) dropVanished() bool {
	if !a.catalogLoaded {
		return false
	}
	known := map[string]bool{}
	for _, r := range a.catalogRecords {
		known[r.Key()] = true
	}
	// A conversation removed from the list and since deleted is forgotten.
	for id := range a.state.Removed {
		if !known[id] {
			delete(a.state.Removed, id)
		}
	}
	var gone []string
	parents := map[string]bool{}
	for _, s := range a.state.Sessions {
		parents[s.ParentID] = true
	}
	for _, s := range a.state.Sessions {
		if parents[s.ID] {
			continue
		}
		// An agent found running whose transcripts the catalog reads was a
		// placeholder for its conversation: once it ends, the catalog lists
		// that conversation, if it had one, and the placeholder only repeats
		// it.
		// While herdr-core reconnects, its terminals may yet come back running.
		placeholder := s.Origin == "detected" && s.ExternalID == "" && indexedAgent(s.Agent) && !(a.coreRunning && a.core == nil)
		if !placeholder && (s.ExternalID == "" || known[s.ID]) {
			continue
		}
		if _, l := a.sessionTerminal(s.ID); l != nil && l.Running {
			continue
		}
		gone = append(gone, s.ID)
	}
	for _, id := range gone {
		if l := a.live[id]; l != nil && l.History {
			_ = l.Term.Close()
			delete(a.live, id)
		}
		if a.state.ActiveSession == id {
			a.state.ActiveSession = ""
		}
	}
	a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(s workspace.Session) bool { return slices.Contains(gone, s.ID) })
	a.forget(gone...)
	return len(gone) > 0
}

// Most-specific root wins; selecting a parent directory must not steal the
// sessions of another explicitly configured project.
func (a *App) projectForCwd(cwd string) string {
	best, id := -1, ""
	for _, w := range a.state.Worktrees {
		if a.state.Project(w.ProjectID) != nil && workspace.Within(w.Path, cwd) {
			score := len(w.Path) * 2
			if score > best {
				best, id = score, w.ProjectID
			}
		}
	}
	for _, p := range a.state.Projects {
		for _, root := range p.Roots() {
			rel, err := filepath.Rel(root, cwd)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				continue
			}
			score := len(root) * 2
			if root == p.Root {
				score++
			}
			if score > best {
				best = score
				id = p.ID
			}
		}
	}
	if id == "" && a.store != nil && workspace.Within(a.generalChatDir(), cwd) {
		return workspace.GeneralProjectID
	}
	return id
}

// conversationCandidates uses the same directory, time and resume rules for
// every terminal. A transcript may be discovered after several agents start.
func (a *App) conversationCandidates(terminalID string, l *liveSession) []workspace.Session {
	cwd := a.terminalCwd(terminalID, l)
	var matches []workspace.Session
	for _, s := range a.state.Sessions {
		if s.ExternalID == "" || s.Agent != l.Detected.Name {
			continue
		}
		if l.transcript != "" {
			if workspace.SamePath(s.SourcePath, l.transcript) {
				matches = append(matches, s)
			}
			continue
		}
		if l.Detected.ResumeID != "" {
			if s.ExternalID == l.Detected.ResumeID || s.SourcePath == l.Detected.ResumeID {
				matches = append(matches, s)
			}
			continue
		}
		if workspace.SamePath(s.Cwd, cwd) && s.Created.After(l.DetectedAt.Add(-3*time.Second)) {
			matches = append(matches, s)
		}
	}
	// An agent that went on with an earlier conversation it did not name
	// (-c, resume --last, a picker) has the one it then wrote to, which
	// began before it.
	if len(matches) == 0 && l.transcript == "" && l.Detected.Continue {
		for _, s := range a.state.Sessions {
			if s.ExternalID != "" && s.Agent == l.Detected.Name && workspace.SamePath(s.Cwd, cwd) && s.Updated.After(l.DetectedAt.Add(-3*time.Second)) {
				matches = append(matches, s)
			}
		}
	}
	// A conversation another running terminal holds is not this one's.
	matches = slices.DeleteFunc(matches, func(s workspace.Session) bool {
		for otherID, other := range a.live {
			if otherID != terminalID && other.Running && other.SessionID == s.ID {
				return true
			}
		}
		return false
	})
	return matches
}

func (a *App) associateConversation(terminalID string, l *liveSession) bool {
	// Keep a binding until a process-owned rollout proves the CLI changed
	// conversations. PID and directory timestamps alone cannot identify /new.
	if s := a.state.Session(l.SessionID); s != nil && s.ExternalID != "" && (l.transcript == "" || workspace.SamePath(s.SourcePath, l.transcript)) {
		return a.mergeTerminalRecord(terminalID, s.ID)
	}
	if a.terminalInfo(terminalID) == nil {
		return false
	}
	matches := a.conversationCandidates(terminalID, l)
	if len(matches) == 0 {
		return false
	}
	if l.Detected.ResumeID == "" && l.transcript == "" {
		// Only a transcript that could belong to another unbound process is
		// ambiguous. An earlier conversation cannot belong to a later process;
		// binding it also makes that process's own conversation unambiguous.
		shared := map[string]bool{}
		for otherID, other := range a.live {
			if otherID == terminalID || !other.Running || other.Detected.Name != l.Detected.Name {
				continue
			}
			if bound := a.state.Session(other.SessionID); bound != nil && bound.ExternalID != "" {
				continue
			}
			for _, s := range a.conversationCandidates(otherID, other) {
				shared[s.ID] = true
			}
		}
		matches = slices.DeleteFunc(matches, func(s workspace.Session) bool { return shared[s.ID] })
	}
	if len(matches) != 1 {
		return false
	}
	s := matches[0]
	for otherID, other := range a.live {
		if otherID != terminalID && other.Running && other.SessionID == s.ID {
			return false
		}
	}
	if l.SessionID == s.ID {
		return false
	}
	old := l.SessionID
	l.SessionID = s.ID
	a.rebindSessionTree(old, s.ID)
	a.bindTaskSession(terminalID, s.ID)
	if prior := a.state.Session(old); prior != nil && (prior.Origin == "detected" || prior.Origin == "herdr") && prior.ExternalID == "" {
		if prior.CustomName {
			if dst := a.state.Session(s.ID); dst != nil {
				dst.Name = prior.Name
				dst.CustomName = true
			}
		}
		a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(x workspace.Session) bool { return x.ID == old })
		a.forget(old)
	}
	a.mergeTerminalRecord(terminalID, s.ID)
	a.applyBaseline(l)
	return true
}

// mergeTerminalRecord folds a launch snapshot into its confirmed agent
// conversation. Never infer identity from a shared worktree or title, and
// never consume an independent shell's history.
func (a *App) mergeTerminalRecord(terminalID, sessionID string) bool {
	if terminalID == "" || sessionID == "" || terminalID == sessionID {
		return false
	}
	src, dst := a.state.Session(terminalID), a.state.Session(sessionID)
	if src == nil || dst == nil || src.Origin != "terminal" || src.ExternalID != "" || src.SourcePath != "" || src.Agent == "Shell" || src.Agent != dst.Agent || dst.ExternalID == "" || src.ProjectID != dst.ProjectID || !workspace.SamePath(src.Cwd, dst.Cwd) {
		return false
	}
	if src.CustomName && !dst.CustomName {
		dst.Name, dst.CustomName = src.Name, true
	}
	a.rebindSessionTree(terminalID, sessionID)
	if l := a.live[terminalID]; l == nil || l.History {
		if l != nil {
			_ = l.Term.Close()
			delete(a.live, terminalID)
		}
		if a.state.ActiveSession == terminalID {
			a.state.ActiveSession = sessionID
			a.restoreHistory(sessionID)
		}
		for key, view := range a.checkoutViews {
			if view.Session == terminalID {
				view.Session = sessionID
				a.checkoutViews[key] = view
			}
		}
	}
	a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(s workspace.Session) bool { return s.ID == terminalID })
	a.forget(terminalID)
	return true
}

func (a *App) syncProcessTargets() {
	targets := []processTarget{}
	for id, l := range a.live {
		if l.Running && !l.History && (l.ShellPID != 0 || l.shellNames != nil) {
			targets = append(targets, processTarget{id, l.ShellPID, l.shellNames, l.Created, l.Term, l.gen})
		}
	}
	// Local terminals claim their processes in the order they started.
	slices.SortFunc(targets, func(x, y processTarget) int { return x.Created.Compare(y.Created) })
	select {
	case a.monitorTargets <- targets:
	default:
		select {
		case <-a.monitorTargets:
		default:
		}
		a.monitorTargets <- targets
	}
}

type shellProcess struct {
	PID     int
	Started time.Time
}

func (a *App) monitorProcesses() {
	var targets []processTarget
	timer := time.NewTicker(1200 * time.Millisecond)
	defer timer.Stop()
	timer.Stop()
	last := map[string]agentproc.Agent{}
	counts := map[string]int{}
	shells := map[string]shellProcess{}
	type questionObservation struct {
		fingerprint string
		agent       agentproc.Agent
		gen         int
		present     bool
		misses      int
	}
	questions := map[string]questionObservation{}
	transcripts := map[string]*transcriptProbe{}
	self := os.Getpid()
	for {
		select {
		case <-a.ctx.Done():
			return
		case targets = <-a.monitorTargets:
			for id := range last {
				if !slices.ContainsFunc(targets, func(t processTarget) bool { return t.ID == id }) {
					delete(last, id)
					delete(counts, id)
					delete(questions, id)
					delete(transcripts, id)
				}
			}
			for id := range shells {
				if !slices.ContainsFunc(targets, func(t processTarget) bool { return t.ID == id }) {
					delete(shells, id)
				}
			}
			if len(targets) == 0 {
				timer.Stop()
			} else {
				timer.Reset(1200 * time.Millisecond)
			}
		case <-timer.C:
			processes, err := agentproc.Snapshot()
			if err != nil {
				continue
			}
			for _, target := range targets {
				pid := target.PID
				if pid == 0 {
					shell, ok := shells[target.ID]
					if !ok {
						claimed := map[int]bool{}
						for _, s := range shells {
							claimed[s.PID] = true
						}
						if runtime.GOOS == "windows" || runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
							// Native PTYs start asynchronously, so creation order can
							// differ from tab order. Match the explicit per-launch tag.
							for _, p := range processes {
								if p.Parent == self && !claimed[p.PID] && agentproc.EnvironmentValue(p.PID, "CARREL_TERMINAL_ID") == target.ID {
									shell.PID, shell.Started = p.PID, agentproc.StartTime(p.PID)
									break
								}
							}
						} else {
							shell.PID, shell.Started = matchShell(self, processes, target.Names, claimed, target.Created, agentproc.StartTime)
						}
						if shell.PID == 0 {
							continue
						}
						shells[target.ID] = shell
						command := agentproc.SplitArgs(agentproc.CommandLine(shell.PID))
						a.post(func() {
							if l := a.live[target.ID]; l != nil && l.Term == target.Term && l.gen == target.Gen && l.Running {
								l.localProcess = shell
								if record := a.terminalInfo(target.ID); record != nil && record.Agent == "Shell" && len(record.Command) == 0 && len(command) > 0 {
									record.Command = slices.Clone(command)
								}
							}
						})
					}
					// A reused PID is another program.
					if !shell.Started.IsZero() && !agentproc.StartTime(shell.PID).Equal(shell.Started) {
						continue
					}
					pid = shell.PID
				}
				found := agentproc.DescendantAgents(pid, processes, agentproc.CommandLine)
				current := agentproc.Agent{}
				if len(found) == 1 {
					current = found[0]
					current.Started = agentproc.StartTime(current.PID)
				}
				if last[target.ID] == current {
					counts[target.ID]++
				} else {
					last[target.ID] = current
					counts[target.ID] = 1
				}
				if counts[target.ID] == 2 {
					a.post(func() { a.processChanged(target.ID, current) })
				}
				if counts[target.ID] >= 2 && current.Name == "Codex" {
					probe := transcripts[target.ID]
					if probe == nil {
						probe = &transcriptProbe{}
						transcripts[target.ID] = probe
					}
					if r, changed := probe.poll(a.ctx, current, target.Gen, processes); changed {
						a.post(func() { a.processTranscript(target.ID, current, target.Gen, r) })
					}
				}
				// Use the existing monitor, including hidden panes. No transcript
				// reader or additional process poll is needed for an input alert.
				if counts[target.ID] >= 2 && current.PID > 0 && target.Term != nil {
					text := target.Term.Text()
					question := remote.ParseQuestion(text)
					prompt := remote.ParseAnyPrompt(text)
					if question == nil && prompt != nil {
						question = prompt.ToQuestion()
					}
					present := question != nil || prompt != nil
					observation := questionObservation{agent: current, gen: target.Gen, present: present}
					if question != nil {
						observation.fingerprint = question.FP
					} else if prompt != nil {
						observation.fingerprint = prompt.FP
					}
					last, exists := questions[target.ID]
					if observation.present && exists && last.agent == current && last.gen == target.Gen && last.present && last.fingerprint == observation.fingerprint {
						continue
					}
					if !observation.present {
						if !exists || last.agent != current || last.gen != target.Gen || last.misses >= 2 {
							continue
						}
						observation.misses = last.misses + 1
					}
					questions[target.ID] = observation
					a.post(func() {
						l := a.live[target.ID]
						if l != nil && l.Running && !l.Lost && l.Term == target.Term && l.gen == target.Gen && l.Detected == current {
							a.observeQuestion(target.ID, l, present)
							a.phoneObservedQuestion(target.ID, l, question, prompt)
						}
					})
				}
			}
		}
	}
}

func (a *App) processChanged(id string, agent agentproc.Agent) {
	l := a.live[id]
	if l == nil || !l.Running {
		return
	}
	if l.Detected.PID == agent.PID && l.Detected.Name == agent.Name && l.Detected.Started.Equal(agent.Started) {
		return
	}
	if l.screenQuestion {
		a.setStatus(id, l, agentStatus{})
	}
	// A reattached core terminal keeps the conversation it was bound to.
	if l.Detected.Name == "" && agent.Name != "" && l.SessionID != "" {
		if s := a.state.Session(l.SessionID); s != nil && s.Agent == agent.Name {
			l.Detected = agent
			l.DetectedAt = agent.Started
			// The catalog may already have loaded before process detection.
			// A restored placeholder must bind even if the CLI is now idle.
			a.mergeCatalog()
			return
		}
	}
	previous := l.SessionID
	l.titleRestart = false
	if l.SessionID != "" {
		a.snapshotTerminal(id, l)
	}
	l.SessionID = ""
	l.transcript = ""
	l.Detected = agent
	l.DetectedAt = time.Now()
	if !agent.Started.IsZero() {
		l.DetectedAt = agent.Started
	}
	if agent.Name == "" {
		a.save()
		return
	}
	a.takeBaseline(id, l, a.terminalCwd(id, l))
	if a.associateConversation(id, l) {
		a.rebindSessionTree(previous, l.SessionID)
		a.save()
		return
	}
	t := a.terminalInfo(id)
	if t == nil {
		return
	}
	name := agent.Name + " · " + time.Now().Format("15:04")
	if t.Agent == agent.Name && t.Name != "" {
		name = t.Name
	}
	s := workspace.Session{ID: workspace.ID(), ProjectID: t.ProjectID, ParentID: t.ParentID, Agent: agent.Name, Name: name, Created: time.Now(), Updated: time.Now(), Cwd: t.Cwd, Origin: "detected"}
	if t.ParentID != "" {
		s.Origin = "herdr"
	}
	if agent.ResumeID != "" && indexedAgent(agent.Name) {
		// Its conversation is known by its ID before its transcript is:
		// the session is the one the catalog then lists, under its key.
		s.ExternalID = agent.ResumeID
		s.ID = agents.Record{Agent: agent.Name, ID: agent.ResumeID}.Key()
		if a.state.Session(s.ID) != nil {
			l.SessionID = s.ID
			a.rebindSessionTree(previous, s.ID)
			a.bindTaskSession(id, s.ID)
			a.applyBaseline(l)
			a.save()
			return
		}
	}
	if dir := l.Term.Dir(); dir != "" {
		s.Cwd = dir
	}
	if l.ShellCwd != "" {
		s.Cwd = l.ShellCwd
	}
	if agent.Cwd != "" {
		s.Cwd = agent.Cwd
	}
	if pid := a.projectForCwd(s.Cwd); pid != "" {
		s.ProjectID = pid
	}
	a.state.Sessions = append(a.state.Sessions, s)
	a.rebindSessionTree(previous, s.ID)
	if prior := a.state.Session(previous); prior != nil && prior.Origin == "herdr" && prior.ExternalID == "" {
		a.state.Sessions = slices.DeleteFunc(a.state.Sessions, func(x workspace.Session) bool { return x.ID == previous })
	}
	l.SessionID = s.ID
	a.bindTaskSession(id, s.ID)
	a.applyBaseline(l)
	a.nameFromTitle(l)
	a.save()
	select {
	case a.catalogRefresh <- struct{}{}:
	default:
	}
}

// terminalCwd is the folder a terminal's program works in, as best known.
func (a *App) terminalCwd(id string, l *liveSession) string {
	cwd := ""
	if t := a.terminalInfo(id); t != nil {
		cwd = t.Cwd
		if cwd == "" {
			if p := a.state.Project(t.ProjectID); p != nil {
				cwd = p.Root
			}
		}
	}
	if l.Term != nil {
		if dir := l.Term.Dir(); dir != "" {
			cwd = dir
		}
	}
	if l.ShellCwd != "" {
		cwd = l.ShellCwd
	}
	if l.Detected.Cwd != "" {
		cwd = l.Detected.Cwd
	}
	return cwd
}

// frameIndexes holds per-frame O(1) lookup tables rebuilt at the start of view().
type frameIndexes struct {
	ready         bool
	liveBySession map[string]string
	sessionByID   map[string]*workspace.Session
}

func (a *App) rebuildFrameIndexes() {
	idx := &a.frameIdx
	if idx.liveBySession == nil {
		idx.liveBySession = make(map[string]string, len(a.live))
	} else {
		clear(idx.liveBySession)
	}
	for tid, l := range a.live {
		if l != nil && l.Running && l.SessionID != "" {
			idx.liveBySession[l.SessionID] = tid
		}
	}
	if idx.sessionByID == nil {
		idx.sessionByID = make(map[string]*workspace.Session, len(a.terminals)+len(a.state.Sessions))
	} else {
		clear(idx.sessionByID)
	}
	for i := range a.state.Sessions {
		idx.sessionByID[a.state.Sessions[i].ID] = &a.state.Sessions[i]
	}
	for i := range a.terminals {
		idx.sessionByID[a.terminals[i].ID] = &a.terminals[i]
	}
	idx.ready = true
}

func (a *App) clearFrameIndexes() {
	a.frameIdx.ready = false
}

func (a *App) terminalInfo(id string) *workspace.Session {
	if a.frameIdx.ready {
		return a.frameIdx.sessionByID[id]
	}
	for i := range a.terminals {
		if a.terminals[i].ID == id {
			return &a.terminals[i]
		}
	}
	return a.state.Session(id)
}
func (a *App) sessionTerminal(id string) (string, *liveSession) {
	if a.frameIdx.ready {
		if tid, ok := a.frameIdx.liveBySession[id]; ok {
			if l := a.live[tid]; l != nil && l.SessionID == id && l.Running {
				return tid, l
			}
		}
		if l := a.live[id]; l != nil && (l.History || l.SessionID == id) {
			return id, l
		}
		return "", nil
	}
	for tid, l := range a.live {
		if l.SessionID == id && l.Running {
			return tid, l
		}
	}
	if l := a.live[id]; l != nil && (l.History || l.SessionID == id) {
		return id, l
	}
	return "", nil
}
func (a *App) sessionSelected(id string) bool {
	if a.state.ActiveSession == id {
		return true
	}
	if l := a.live[a.state.ActiveSession]; l != nil {
		return l.SessionID == id
	}
	return false
}
func (a *App) snapshotTerminal(id string, l *liveSession, closing ...bool) {
	if l == nil || l.Term == nil {
		return
	}
	a.rememberTerminal(id, l, a.closing.Load() || len(closing) > 0 && closing[0])
	sid := l.SessionID
	if sid == "" {
		sid = id
	}
	if s := a.state.Session(sid); s != nil && s.ExternalID == "" && l.lastInput.After(s.Updated) {
		s.Updated = l.lastInput
	}
	if l.SessionID != "" {
		a.snapshot(l.SessionID, l.Term)
	} else if a.state.Session(id) != nil {
		a.snapshot(id, l.Term)
	}
}

func (a *App) createTerminal() {
	a.withWorkProject(a.createTerminalIn)
}

func (a *App) createTerminalIn(p *workspace.Project) {
	a.hideUsage()
	a.tasks.Open = false
	if p == nil {
		a.editProject("")
		return
	}
	s, err := a.spawnShell(*p)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.state.ActiveSession = s.ID
	a.newChat.Open = false
	a.overview = false
	a.preview = nil
	a.previewRequest++
}

func (a *App) closeTerminal(id string) {
	if l := a.live[id]; l != nil {
		a.snapshotTerminal(id, l, true)
		_ = l.Term.Close()
		delete(a.live, id)
		// Closing the view only detaches a core terminal; closing its tab ends it.
		if l.Conn != nil && l.Address != "" && a.core != nil {
			a.retireCore(a.core, l.Address, l.Running || l.Lost)
		} else if l.Conn != nil && l.Address != "" {
			if a.coreRetiring == nil {
				a.coreRetiring = map[string]bool{}
			}
			a.coreRetiring[l.Address] = true
		} else if l.Conn == nil && l.Running {
			a.ending = slices.DeleteFunc(a.ending, func(t *terminal.Terminal) bool {
				select {
				case <-t.Done():
					return true
				default:
					return false
				}
			})
			a.ending = append(a.ending, l.Term)
		}
	}
	a.terminals = slices.DeleteFunc(a.terminals, func(s workspace.Session) bool { return s.ID == id })
	if a.state.ActiveSession == id {
		a.state.ActiveSession = ""
		for _, t := range a.terminals {
			if t.ProjectID == a.state.ActiveProject && a.inCurrentWorktree(t) {
				a.state.ActiveSession = t.ID
				break
			}
		}
	}
	a.syncProcessTargets()
	a.updateBadge()
	a.save()
}

// nameFromTitle names the conversation of a terminal, found running but not
// yet in its agent's transcripts, after the title the agent gave the
// terminal. The transcript's title replaces it once found.
func (a *App) nameFromTitle(l *liveSession) {
	s := a.state.Session(l.SessionID)
	if s == nil || s.Origin != "detected" || s.ExternalID != "" || s.CustomName {
		return
	}
	if name := titleName(l.title, s.Agent, s.Cwd); name != "" && name != s.Name {
		s.Name = name
		a.save()
	}
}
