package desktop

import (
	"context"
	"errors"
	"slices"

	"carrel/internal/agents"
	"carrel/internal/remote"
	"carrel/internal/workspace"
)

// Directory snapshots metadata on the UI thread. It never opens transcripts,
// probes remote paths, or allocates terminal views for unselected sessions.
func (h phoneHost) Directory(ctx context.Context) ([]remote.DirectoryEntry, error) {
	entries, ok := onMain(h.a, func() []remote.DirectoryEntry {
		if ctx.Err() != nil {
			return nil
		}
		return h.a.phoneDirectory()
	})
	if !ok {
		return nil, errors.New("host_busy")
	}
	return entries, ctx.Err()
}

func (a *App) phoneDirectory() []remote.DirectoryEntry {
	entries := make([]remote.DirectoryEntry, 0, len(a.state.Projects)*2+len(a.state.Worktrees)+len(a.state.Sessions)+len(a.terminals))
	projects := make(map[string]workspace.Project, len(a.state.Projects))
	for _, p := range a.state.Projects {
		projects[p.ID] = p
		launch := append([]string{"Shell"}, a.phoneLaunchable()...)
		entries = append(entries,
			remote.DirectoryEntry{Kind: "project", ID: p.ID, Name: p.Name, Path: p.Root},
			remote.DirectoryEntry{Kind: "checkout", ID: workspace.CheckoutKey(p.ID, ""), Project: p.ID, Name: p.Name, Path: p.Root, Branch: a.mainBranches[p.ID], Launch: launch})
	}
	hasGeneral := slices.ContainsFunc(a.state.Sessions, func(s workspace.Session) bool { return workspace.IsGeneralProject(s.ProjectID) }) ||
		slices.ContainsFunc(a.terminals, func(t workspace.Session) bool { return workspace.IsGeneralProject(t.ProjectID) })
	if hasGeneral {
		gp := a.generalProject()
		projects[gp.ID] = gp
		launch := append([]string{"Shell"}, a.phoneLaunchable()...)
		entries = append(entries,
			remote.DirectoryEntry{Kind: "project", ID: gp.ID, Name: gp.Name, Path: gp.Root},
			remote.DirectoryEntry{Kind: "checkout", ID: workspace.CheckoutKey(gp.ID, ""), Project: gp.ID, Name: gp.Name, Path: gp.Root, Launch: launch})
	}
	for _, w := range a.state.Worktrees {
		if _, ok := projects[w.ProjectID]; !ok {
			continue
		}
		var launch []string
		if !w.Missing {
			launch = append([]string{"Shell"}, a.phoneLaunchable()...)
		}
		entries = append(entries, remote.DirectoryEntry{Kind: "checkout", ID: workspace.CheckoutKey(w.ProjectID, w.Path), Project: w.ProjectID, Name: w.Branch, Path: w.Path, Branch: w.Branch, Missing: w.Missing, Launch: launch})
	}
	type binding struct {
		tid  string
		live *liveSession
	}
	running := make(map[string]binding, len(a.live))
	terminalSession := make(map[string]string, len(a.live))
	for tid, l := range a.live {
		if !l.History && l.SessionID != "" {
			terminalSession[tid] = l.SessionID
		}
		if !l.Running || l.History {
			continue
		}
		if l.RunID == "" {
			l.RunID = workspace.ID()
		}
		sid := l.SessionID
		if sid == "" {
			sid = tid
		}
		terminalSession[tid] = sid
		running[sid] = binding{tid, l}
	}
	seen := make(map[string]bool, len(a.state.Sessions))
	add := func(s workspace.Session) {
		if seen[s.ID] {
			return
		}
		if _, ok := projects[s.ProjectID]; !ok {
			return
		}
		seen[s.ID] = true
		parent := s.ParentID
		if mapped := terminalSession[parent]; mapped != "" {
			parent = mapped
		}
		e := remote.DirectoryEntry{Kind: "session", ID: s.ID, Project: s.ProjectID, Checkout: workspace.CheckoutKey(s.ProjectID, a.state.WorktreeFor(s.ProjectID, s.Cwd)), Parent: parent, Name: s.Name, Path: s.Cwd, Agent: s.Agent, State: "stopped", Updated: s.Updated.UnixMilli(), Chat: agents.HasConversation(s.Agent) && s.SourcePath != "", Terminal: "snapshot", Resume: "restart"}
		if s.ExternalID != "" {
			e.Resume = "resume"
		}
		if b, ok := running[s.ID]; ok {
			l := b.live
			e.TerminalID, e.RunID, e.State, e.Resume = b.tid, l.RunID, "running", ""
			e.Terminal = "preview"
			if l.Conn != nil {
				e.Terminal = "stream"
				if l.Address == "" {
					e.State = "starting"
				}
			}
			if l.Lost {
				e.State = "unknown"
			}
		}
		entries = append(entries, e)
	}
	for _, s := range a.state.Sessions {
		add(s)
	}
	for _, t := range a.terminals {
		// A terminal bound to a conversation is represented by that record.
		if mapped := terminalSession[t.ID]; mapped != "" && mapped != t.ID {
			continue
		}
		add(t)
	}
	return entries
}

// rememberTerminal keeps a stopped unbound terminal available after its tab
// closes. Bound conversations already have a durable workspace record.
func (a *App) rememberTerminal(id string, l *liveSession, closing bool) {
	if l.History || l.Running && !closing || l.SessionID != "" || a.state.Session(id) != nil {
		return
	}
	if t := a.terminalInfo(id); t != nil {
		s := *t
		s.Command = slices.Clone(t.Command)
		s.Origin = "terminal"
		a.state.Sessions = append(a.state.Sessions, s)
		a.contentRevision++
	}
}

// History returns only an already saved snapshot, never a synthetic terminal
// log. Reading a stopped record does not require an entry in a.live.
func (h phoneHost) History(ctx context.Context, id string) ([]byte, int, int, error) {
	type source struct {
		found      bool
		data       []byte
		cols, rows int
	}
	s, ok := onMain(h.a, func() source {
		if ctx.Err() != nil {
			return source{}
		}
		record := h.a.state.Session(id)
		if record == nil || h.a.sessionProject(record.ProjectID) == nil {
			return source{}
		}
		return source{true, slices.Clone(h.a.historyPending[id]), record.Cols, record.Rows}
	})
	if !ok || !s.found {
		return nil, 0, 0, errors.New("session_gone")
	}
	if ctx.Err() != nil {
		return nil, 0, 0, ctx.Err()
	}
	data := s.data
	var err error
	if data == nil {
		data, err = h.a.store.History(id)
	}
	if err != nil {
		return nil, 0, 0, errors.New("history_unavailable")
	}
	if len(data) > 4<<20 {
		return nil, 0, 0, errors.New("snapshot_too_large")
	}
	return data, max(80, s.cols), max(24, s.rows), nil
}

func (h phoneHost) Conversation(ctx context.Context, id string) (remote.ConversationSource, error) {
	type result struct {
		source remote.ConversationSource
		found  bool
	}
	r, ok := onMain(h.a, func() result {
		if ctx.Err() != nil {
			return result{}
		}
		s := h.a.state.Session(id)
		if s == nil {
			if l := h.a.live[id]; l != nil {
				s = h.a.state.Session(l.SessionID)
			}
		}
		if s == nil || h.a.sessionProject(s.ProjectID) == nil {
			return result{}
		}
		_, l := h.a.sessionTerminal(s.ID)
		return result{remote.ConversationSource{Agent: s.Agent, Path: s.SourcePath, Running: l != nil && l.Running}, true}
	})
	if !ok || !r.found {
		return remote.ConversationSource{}, errors.New("session_gone")
	}
	return r.source, ctx.Err()
}
