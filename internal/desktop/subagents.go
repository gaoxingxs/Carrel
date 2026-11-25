package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/hc"
	"carrel/internal/workspace"
)

// A single subscription includes unlabelled workers. Only lifecycle changes
// refresh the registry; keystrokes, output and status never trigger a list RPC.
// Subscribe before listing so creation during the first snapshot is not lost.
func (a *App) watchCore(c *hc.Client, owner string) {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	dirty := make(chan struct{}, 1)
	mark := func() {
		select {
		case dirty <- struct{}{}:
		default:
		}
	}
	if err := c.Subscribe(ctx, nil, func(e hc.Event) {
		switch e.Params.Type {
		case "created", "finished", "removed", "restarted", "lost", "labels", "snapshot", "missed":
			mark()
		}
		a.coreEvent(e)
	}); err != nil {
		a.post(func() { a.coreErr = err.Error() })
		return
	}
	mark()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.Done():
			return
		case <-dirty:
		}
		// Coalesce bursts, including label writes made by adoption itself.
		select {
		case <-time.After(120 * time.Millisecond):
		case <-ctx.Done():
			return
		case <-c.Done():
			return
		}
		select {
		case <-dirty:
		default:
		}
		readCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		terms, err := c.List(readCtx, nil, true)
		if err == nil {
			var labels map[string]map[string]string
			terms, labels = ownedCoreTree(terms, owner)
			for address, label := range labels {
				if err = c.Label(readCtx, address, label); err != nil {
					break
				}
			}
		}
		stop()
		if err != nil {
			a.post(func() { a.coreErr = err.Error() })
			return // reconnect supplies a complete snapshot after a failed read
		}
		a.post(func() { a.coreReady(c, terms) })
	}
}

// Ownership follows ancestry, never just a matching directory. A foreign
// workspace's labels are a boundary even if its terminal names our parent.
// Breadth-first traversal handles arbitrary snapshot order and deep nesting.
func ownedCoreTree(terms []hc.Terminal, owner string) ([]hc.Terminal, map[string]map[string]string) {
	children := map[string][]int{}
	selected := map[string]bool{}
	queue := []int{}
	for i, t := range terms {
		children[t.Parent] = append(children[t.Parent], i)
		if t.Labels[labelApp] == owner && terminalID.MatchString(t.Labels[labelID]) {
			selected[t.Address] = true
			queue = append(queue, i)
		}
	}
	writes := map[string]map[string]string{}
	for n := 0; n < len(queue); n++ {
		p := terms[queue[n]]
		for _, i := range children[p.Address] {
			t := &terms[i]
			if selected[t.Address] || t.Labels[labelApp] != "" && t.Labels[labelApp] != owner {
				continue
			}
			selected[t.Address] = true
			labels := maps.Clone(t.Labels)
			if labels == nil {
				labels = map[string]string{}
			}
			// Stable even if the window closes before labels are written.
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d", owner, t.Address, t.CreatedMs)))
			labels[labelApp], labels[labelID] = owner, fmt.Sprintf("%x", sum[:16])
			labels[labelProject] = p.Labels[labelProject]
			labels[labelParent] = p.Labels[labelSession]
			if labels[labelParent] == "" {
				labels[labelParent] = p.Labels[labelID]
			}
			labels[labelAgent] = coreAgent(*t)
			labels[labelName] = t.Name
			if labels[labelName] == "" {
				labels[labelName] = labels[labelAgent] + " · " + t.Address
			}
			t.Labels = labels
			writes[t.Address] = labels
			queue = append(queue, i)
		}
	}
	result := make([]hc.Terminal, 0, len(queue))
	for _, i := range queue {
		result = append(result, terms[i])
	}
	return result, writes
}

func coreAgent(t hc.Terminal) string {
	argv := t.Argv
	if t.Foreground != nil && len(t.Foreground.Argv) > 0 {
		argv = t.Foreground.Argv
	}
	if len(argv) > 0 {
		p := agentproc.Process{Name: argv[0], Command: strings.Join(argv, " ")}
		if agent := agentproc.Identify(p); agent.Name != "" {
			return agent.Name
		}
	}
	return "Shell"
}

// Link sessions before attaching views. A worker can finish while the window
// is closed, and its durable lineage must not depend on process detection.
func (a *App) linkCoreSessions(terms []hc.Terminal) {
	byAddress := map[string]hc.Terminal{}
	byID := map[string]hc.Terminal{}
	before := map[string][2]string{}
	for _, t := range terms {
		byAddress[t.Address], byID[t.Labels[labelID]] = t, t
		before[t.Address] = [2]string{t.Labels[labelSession], t.Labels[labelParent]}
	}
	for id, t := range a.coreFinished {
		if _, exists := byAddress[t.Address]; !exists {
			delete(a.coreFinished, id)
		}
	}
	changed := false
	ensure := func(t hc.Terminal) string {
		if a.coreRetiring[t.Address] {
			return ""
		}
		id := t.Labels[labelSession]
		if _, removed := a.state.Removed[id]; removed {
			return ""
		}
		if l := a.live[t.Labels[labelID]]; l != nil && l.SessionID != "" {
			id = l.SessionID
		}
		if s := a.state.Session(id); s != nil {
			return id
		}
		id = t.Labels[labelID]
		if a.state.Session(id) != nil {
			return id
		}
		if !terminalID.MatchString(id) || a.state.Project(t.Labels[labelProject]) == nil {
			return ""
		}
		if _, removed := a.state.Removed[id]; removed {
			return ""
		}
		name, agent := t.Labels[labelName], t.Labels[labelAgent]
		if agent == "" {
			agent = coreAgent(t)
		}
		if name == "" {
			name = agent + " · " + t.Address
		}
		created := time.UnixMilli(t.CreatedMs)
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: id, ProjectID: t.Labels[labelProject], Name: name, Agent: agent, Command: t.Argv, Cwd: t.Cwd, Origin: "herdr", Created: created, Updated: created})
		changed = true
		return id
	}
	for i := range terms {
		t := &terms[i]
		parent, child := byAddress[t.Parent]
		if !child && t.Labels[labelParent] == "" {
			continue
		}
		id := ensure(*t)
		if id == "" {
			continue
		}
		parentID := t.Labels[labelParent]
		// A terminal may later host another conversation. Existing workers
		// remain children of the conversation that launched them.
		if s := a.state.Session(id); s != nil && s.ParentID != "" {
			parentID = s.ParentID
		} else if a.state.Session(parentID) != nil {
			// The creation-time label already names a durable conversation.
		} else if child {
			parentID = ensure(parent)
		} else if p, ok := byID[parentID]; ok {
			parentID = ensure(p)
		}
		// Labels are local snapshot copies here; syncLabels publishes the
		// conversation once a transcript has replaced its placeholder.
		t.Labels[labelSession] = id
		t.Labels[labelParent] = parentID
		if s := a.state.Session(id); s != nil && s.ParentID != parentID && id != parentID {
			s.ParentID = parentID
			changed = true
		}
		if t.State != "live" && a.live[t.Labels[labelID]] == nil {
			if a.coreFinished == nil {
				a.coreFinished = map[string]hc.Terminal{}
			}
			a.coreFinished[id] = *t
		} else {
			delete(a.coreFinished, id)
		}
	}
	// Parents may be shells, so process discovery need not bind them.
	writes := map[string]map[string]string{}
	for i := range terms {
		t := &terms[i]
		if t.Labels[labelSession] == "" && a.state.Session(t.Labels[labelID]) != nil {
			t.Labels[labelSession] = t.Labels[labelID]
		}
		if l := a.live[t.Labels[labelID]]; l != nil && l.SessionID == "" {
			l.SessionID = t.Labels[labelSession]
		}
		if before[t.Address] != [2]string{t.Labels[labelSession], t.Labels[labelParent]} {
			writes[t.Address] = map[string]string{labelSession: t.Labels[labelSession], labelParent: t.Labels[labelParent]}
		}
	}
	if len(writes) > 0 && a.core != nil {
		c := a.core
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			defer cancel()
			for address, labels := range writes {
				_ = c.Label(ctx, address, labels)
			}
		}()
	}
	if changed {
		a.contentRevision++
		a.save()
	}
}

// Rebinding a placeholder to a provider transcript must move both edges of
// the tree. Children may have arrived before the parent's first disk write.
func (a *App) rebindSessionTree(old, next string) {
	if old == "" || old == next {
		return
	}
	a.contentRevision++
	if src, dst := a.state.Session(old), a.state.Session(next); src != nil && dst != nil && dst.ParentID == "" {
		dst.ParentID = src.ParentID
	}
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ParentID == old {
			a.state.Sessions[i].ParentID = next
		}
	}
	for i := range a.terminals {
		if a.terminals[i].ParentID == old {
			a.terminals[i].ParentID = next
		}
	}
	if a.sessionForm.ParentID == old {
		a.sessionForm.ParentID = next
	}
	if t, ok := a.coreFinished[old]; ok {
		a.coreFinished[next] = t
		delete(a.coreFinished, old)
	}
}

func (a *App) newSubagentForm(id string) {
	s := a.state.Session(id)
	if s == nil {
		return
	}
	a.sessionForm = sessionForm{Open: true, ParentID: id, Agent: agentLabel(s.Agent)}
	if !slices.Contains(defaultAgents, s.Agent) {
		a.sessionForm.Agent = agentLabel("CodeBuddy Code")
	}
}

func (a *App) startSubagent(f sessionForm) error {
	parent := a.state.Session(f.ParentID)
	_, live := a.sessionTerminal(f.ParentID)
	if a.core == nil || a.state.LocalTerminals {
		return errors.New(T("Subagents require herdr-core"))
	}
	if parent == nil || live == nil || !live.Running || live.Lost || live.Address == "" {
		return errors.New(T("The parent session is no longer running"))
	}
	if strings.TrimSpace(f.Prompt) == "" {
		return errors.New(T("Enter a task for the subagent"))
	}
	if agentID(f.Agent) == "Shell" {
		return errors.New(T("Choose an agent for this task"))
	}
	p := a.state.Project(parent.ProjectID)
	if p == nil {
		return errors.New(T("The parent session is no longer running"))
	}
	project := a.checkoutProject(*p, parent.Cwd)
	project.Root = parent.Cwd
	if project.Root == "" {
		project.Root = p.Root
	}
	prompt := f.Prompt + "\n\nYou are a subagent. Don't write memories. Work only on this task; do not start more agents unless explicitly asked. Read hc --skill and report your result or blocker to the parent with hc send " + live.Address + "."
	s, err := a.spawnAgentChild(project, agentID(f.Agent), f.Name, f.Program, f.Args, parent.ID, prompt)
	if err != nil {
		return err
	}
	a.followWorktree(s.ProjectID, s.Cwd)
	a.state.ActiveSession = s.ID
	a.overview, a.tasks.Open = false, false
	a.hideUsage()
	a.preview = nil
	a.previewRequest++
	delete(a.sessionCollapsed, parent.ID)
	a.save()
	return nil
}

func coreHistory(text string) []byte {
	// terminal.read is text, never an escape stream. Retain line breaks and
	// tabs but do not interpret control characters from a program's output.
	text = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r >= 32 && r != 127 {
			return r
		}
		return -1
	}, text)
	return []byte(strings.ReplaceAll(text, "\n", "\r\n"))
}

func (a *App) restoreCoreFinished(id string, t hc.Terminal) {
	c := a.core
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		text, err := c.Read(ctx, t.Address, 2000)
		a.post(func() {
			if err != nil {
				a.notify(err.Error())
				return
			}
			if a.state.Session(id) == nil || a.live[id] != nil {
				return
			}
			a.restoreSnapshot(id, coreHistory(text))
			if l := a.live[id]; l != nil {
				l.SessionID = id
				a.snapshot(id, l.Term)
				delete(a.coreFinished, id)
				a.retireCore(c, t.Address, false)
			}
		})
	}()
}
