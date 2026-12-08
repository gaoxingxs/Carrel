package desktop

import (
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestTaskTerminalSnapshotBindsToOneConversation(t *testing.T) {
	ui.TakeTurn(t)
	for _, legacy := range []bool{false, true} {
		name := "new launch"
		if legacy {
			name = "previously saved terminal"
		}
		t.Run(name, func(t *testing.T) {
			a, p, w := navigationFixture(t)
			id := fixtureTerminal(t, a, workspace.InWorktree(p, w))
			a.terminals[0].Agent, a.terminals[0].Name = "Codex", "Task launch"
			a.state.Tasks = []workspace.Task{{ID: "task", ProjectID: p.ID, Worktree: w.Path, Agent: "Codex", TerminalID: id, Started: time.Now()}}
			if legacy {
				s := a.terminals[0]
				s.Origin = "terminal"
				a.state.Sessions = append(a.state.Sessions, s)
			}
			// Leaving the pane before process discovery must not publish a
			// second, durable conversation for the launch terminal.
			a.snapshotTerminal(id, a.live[id])
			if !legacy && len(a.state.Sessions) != 0 {
				t.Fatal("running launch was stored as a conversation")
			}
			started := time.Now()
			a.processChanged(id, agentproc.Agent{PID: 123, Name: "Codex", Started: started})
			r := agents.Record{Agent: "Codex", ID: "task-chat", Cwd: w.Path, Title: "Task conversation", Created: started.Add(time.Second), Updated: started.Add(time.Second)}
			a.catalogRecords, a.catalogLoaded = []agents.Record{r}, true
			a.mergeCatalog()
			if len(a.state.Sessions) != 1 || a.state.Sessions[0].ID != r.Key() || a.live[id].SessionID != r.Key() || a.state.Tasks[0].SessionID != r.Key() {
				t.Fatalf("launch was not folded into its conversation: %+v", a.state.Sessions)
			}
			a.followWorktree(p.ID, w.Path)
			tt := newTester(t, a.view, 1200, 800)
			publishFrame(tt)
			count := 0
			for _, row := range a.sidebarRows() {
				if row.Session != nil {
					count++
					if row.Session.ID != r.Key() || !a.sessionSelected(row.Session.ID) {
						t.Fatal("sidebar selection lost the task conversation")
					}
				}
			}
			if count != 1 {
				t.Fatal("sidebar duplicated the task", count)
			}
			entries := 0
			for _, entry := range a.phoneDirectory() {
				if entry.Kind == "session" {
					entries++
					if entry.ID != r.Key() || entry.TerminalID != id {
						t.Fatal("device directory lost the live binding", entry)
					}
				}
			}
			if entries != 1 {
				t.Fatal("device directory duplicated the task", entries)
			}
		})
	}
}

func TestTaskLegacyTerminalRecordReconcilesAfterRestart(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	old, child := workspace.ID(), workspace.ID()
	r := agents.Record{Agent: "Codex", ID: "saved-task-chat", Cwd: w.Path, Title: "Provider title", Created: time.Now(), Updated: time.Now()}
	a.state.Sessions = []workspace.Session{
		{ID: old, ProjectID: p.ID, Cwd: w.Path, Agent: "Codex", Name: "My task name", CustomName: true, Origin: "terminal"},
		{ID: child, ProjectID: p.ID, Cwd: w.Path, Agent: "Shell", Origin: "herdr", ParentID: old},
	}
	a.state.Tasks = []workspace.Task{{ID: "task", ProjectID: p.ID, Worktree: w.Path, TerminalID: old, SessionID: r.Key()}}
	a.state.ActiveSession = old
	a.restoreSnapshot(old, []byte("Task launch snapshot\r\n"))
	key := checkoutKey{p.ID, w.Path}
	a.checkoutViews = map[checkoutKey]checkoutView{key: {Session: old}}
	a.catalogRecords, a.catalogLoaded = []agents.Record{r}, true
	a.mergeCatalog()
	if a.state.Session(old) != nil || len(a.state.Sessions) != 2 {
		t.Fatal("saved launch duplicate survived restart", a.state.Sessions)
	}
	if s := a.state.Session(r.Key()); s == nil || s.Name != "My task name" || !s.CustomName {
		t.Fatal("custom task name lost", s)
	}
	if a.state.Session(child).ParentID != r.Key() || a.state.ActiveSession != r.Key() || a.checkoutViews[key].Session != r.Key() {
		t.Fatal("cleanup lost child lineage or restored selection")
	}
	if a.live[old] != nil {
		t.Fatal("removed launch snapshot kept a stale history view")
	}
	a.mergeCatalog()
	if len(a.state.Sessions) != 2 {
		t.Fatal("repeat catalog scan restored the duplicate")
	}
}

func TestTerminalRecordNeedsConfirmedIdentity(t *testing.T) {
	ui.TakeTurn(t)
	for _, change := range []string{"no binding", "shell", "different agent", "different checkout", "transcript", "unconfirmed"} {
		t.Run(change, func(t *testing.T) {
			a := testApp(t)
			old, next := workspace.ID(), workspace.ID()
			src := workspace.Session{ID: old, ProjectID: "p", Cwd: t.TempDir(), Agent: "Codex", Origin: "terminal"}
			dst := workspace.Session{ID: next, ProjectID: "p", Cwd: src.Cwd, Agent: "Codex", ExternalID: "provider-id"}
			switch change {
			case "no binding":
				next = ""
			case "shell":
				src.Agent = "Shell"
			case "different agent":
				dst.Agent = "Claude Code"
			case "different checkout":
				dst.Cwd = t.TempDir()
			case "transcript":
				src.ExternalID = "another-conversation"
			case "unconfirmed":
				dst.ExternalID = ""
			}
			a.state.Sessions = []workspace.Session{src, dst}
			if a.mergeTerminalRecord(old, next) || len(a.state.Sessions) != 2 {
				t.Fatal("merged independent or unconfirmed records")
			}
		})
	}
}

func TestActiveShellSnapshotStaysInTabsUntilStopped(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	id := fixtureTerminal(t, a, workspace.InWorktree(p, w))
	a.snapshotTerminal(id, a.live[id])
	if a.state.Session(id) != nil {
		t.Fatal("view switch stored a live shell in the conversation list")
	}
	// Older releases and shutdown/restart can leave a durable shell record.
	s := a.terminals[0]
	s.Origin = "terminal"
	a.state.Sessions = append(a.state.Sessions, s)
	a.followWorktree(p.ID, w.Path)
	tt := newTester(t, a.view, 1200, 800)
	publishFrame(tt)
	for _, row := range a.sidebarRows() {
		if row.Session != nil && row.Session.ID == id {
			t.Fatal("live shell snapshot shown as a duplicate conversation")
		}
	}
	if entry := directorySession(t, a, id); entry.State != "running" || entry.TerminalID != id {
		t.Fatal("hiding the sidebar row lost remote terminal access", entry)
	}
	if len(a.terminals) != 1 || a.live[id] == nil || !a.live[id].Running {
		t.Fatal("hiding the sidebar row closed the shell")
	}
	a.live[id].Running = false
	publishFrame(tt)
	for _, row := range a.sidebarRows() {
		if row.Session != nil && row.Session.ID == id {
			t.Fatal("stopped shell snapshot should remain hidden from sidebar")
		}
	}
	if entry := directorySession(t, a, id); entry.State != "stopped" {
		t.Fatal("hiding stopped shell from sidebar lost remote directory history", entry)
	}
}
