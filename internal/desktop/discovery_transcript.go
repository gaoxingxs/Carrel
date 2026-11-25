package desktop

import (
	"context"
	"slices"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
)

// A probe belongs to one process generation. Once resolved, inspecting its
// handles every six seconds also catches /new without polling all histories.
type transcriptProbe struct {
	agent  agentproc.Agent
	gen    int
	next   time.Time
	record agents.Record
}

func (p *transcriptProbe) poll(ctx context.Context, agent agentproc.Agent, gen int, processes []agentproc.Process) (agents.Record, bool) {
	if p.agent != agent || p.gen != gen {
		*p = transcriptProbe{agent: agent, gen: gen}
	}
	if time.Now().Before(p.next) {
		return agents.Record{}, false
	}
	p.next = time.Now().Add(1200 * time.Millisecond)
	var records []agents.Record
	paths := agentproc.CodexTranscripts(ctx, agent.PID, processes)
	for _, path := range paths {
		if path == p.record.Path {
			records = append(records, p.record)
		} else if r, ok := agents.CodexSession(path); ok {
			records = append(records, r)
		}
	}
	if len(records) != 1 {
		return agents.Record{}, false
	}
	p.next = time.Now().Add(6 * time.Second)
	r := records[0]
	p.record = r
	return r, true
}

func (a *App) processTranscript(id string, agent agentproc.Agent, gen int, r agents.Record) {
	l := a.live[id]
	if l == nil || !l.Running || l.Lost || l.gen != gen || l.Detected != agent || r.ID == "" || r.Path == "" {
		return
	}
	if s := a.state.Session(l.SessionID); l.transcript == r.Path && s != nil && s.ID == r.Key() && s.SourcePath == r.Path {
		return
	}
	l.transcript = r.Path
	// The owning process may use --cd or a different CODEX_HOME. Its verified
	// file is usable before the directory watcher has delivered any metadata.
	if a.state.Session(r.Key()) == nil {
		p := a.projectForCwd(r.Cwd)
		if p == "" {
			if t := a.terminalInfo(id); t != nil {
				p = t.ProjectID
			}
		}
		if p == "" {
			return
		}
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: r.Key(), ProjectID: p, Agent: r.Agent, ExternalID: r.ID, Cwd: r.Cwd, SourcePath: r.Path, Origin: "catalog", Name: r.Title, Created: r.Created, Updated: r.Updated})
	} else if s := a.state.Session(r.Key()); s.SourcePath == "" {
		s.SourcePath = r.Path
	}
	if !slices.ContainsFunc(a.catalogRecords, func(item agents.Record) bool { return item.Key() == r.Key() }) {
		a.catalogRecords = append(a.catalogRecords, r)
	}
	// Process detection can arrive after a heuristic already assigned this
	// transcript elsewhere. Verified ownership wins over that earlier guess.
	displaced := map[string]agentproc.Agent{}
	for otherID, other := range a.live {
		if otherID != id && other.Running && other.SessionID == r.Key() && other.transcript == "" && other.Detected.ResumeID == "" {
			displaced[otherID] = other.Detected
			other.SessionID, other.Detected = "", agentproc.Agent{}
		}
	}
	a.mergeCatalog()
	for otherID, detected := range displaced {
		a.processChanged(otherID, detected)
	}
	a.contentRevision++
	a.save()
}
