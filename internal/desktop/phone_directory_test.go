package desktop

import (
	"context"
	"slices"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func directorySession(t *testing.T, a *App, id string) remote.DirectoryEntry {
	t.Helper()
	for _, e := range a.phoneDirectory() {
		if e.Kind == "session" && e.ID == id {
			return e
		}
	}
	t.Fatalf("session %s missing", id)
	return remote.DirectoryEntry{}
}

func TestPhoneDirectoryStableRecordAndRuntime(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "project", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	first := directorySession(t, a, id)
	if first.RunID == "" || first.TerminalID != id || first.State != "running" {
		t.Fatal(first)
	}
	if again := directorySession(t, a, id); again.RunID != first.RunID {
		t.Fatal("view refresh changed run")
	}
	record := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Name: "record", Agent: "Codex", ExternalID: "provider-id", SourcePath: "not-opened.jsonl", ParentID: "parent"}
	a.state.Sessions = append(a.state.Sessions, record)
	a.live[id].SessionID = record.ID
	bound := directorySession(t, a, record.ID)
	if bound.RunID != first.RunID || bound.TerminalID != id || bound.Parent != "parent" || !bound.Chat {
		t.Fatal(bound)
	}
	a.live[id].Running = false
	stopped := directorySession(t, a, record.ID)
	if stopped.State != "stopped" || stopped.RunID != "" || stopped.Resume != "resume" {
		t.Fatal(stopped)
	}
	for _, e := range a.phoneDirectory() {
		if e.Kind == "session" && e.ID == id {
			t.Fatal("stopped terminal duplicated its bound conversation")
		}
	}
	next := fixtureTerminal(t, a, p)
	a.live[next].SessionID = record.ID
	resumed := directorySession(t, a, record.ID)
	if resumed.ID != bound.ID || resumed.RunID == bound.RunID || resumed.TerminalID != next {
		t.Fatal(resumed)
	}
	a.live[next].Lost = true
	a.live[next].Conn = newCoreConn(80, 24)
	if e := directorySession(t, a, record.ID); e.State != "unknown" {
		t.Fatal("lost backend shown as stopped")
	}
}

func TestPhoneStoppedShellHistoryAndMissingRecord(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "project", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	a.terminals[0].Agent = "Shell"
	a.live[id].Term.Feed([]byte("remember this\r\n"))
	a.closeTerminal(id)
	s := a.state.Session(id)
	if s == nil || s.Origin != "terminal" {
		t.Fatal("shell record lost")
	}
	if e := directorySession(t, a, id); e.State != "stopped" || e.Terminal != "snapshot" {
		t.Fatal(e)
	}
	tt := newTester(t, func() { mountTestApp(a) }, 100, 100)
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() { data, _, _, err := (phoneHost{a}).History(context.Background(), id); done <- result{data, err} }()
	var got result
	finished := false
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case got = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if got.err != nil || len(got.data) == 0 {
		t.Fatalf("snapshot: %v", got.err)
	}
	copy := a.state
	if err := a.store.Save(copy); err != nil {
		t.Fatal(err)
	}
	_, saved, err := workspace.OpenStore(a.store.Dir)
	if err != nil || saved.Session(id) == nil {
		t.Fatal("shell not persisted")
	}
	a.state.Sessions = nil
	finished = false
	go func() { data, _, _, err := (phoneHost{a}).History(context.Background(), id); done <- result{data, err} }()
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case got = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if got.err == nil {
		t.Fatal("removed record remained accessible")
	}
}

func TestPhoneDirectoryDoesNotReadUnopenedBodies(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "p", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.Worktrees = []workspace.Worktree{{ProjectID: p.ID, Path: "missing-checkout", Missing: true}}
	for range 1000 {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", SourcePath: "unavailable-body", Updated: time.Now()})
	}
	before := len(a.live)
	list := a.phoneDirectory()
	if len(list) != 1003 || len(a.live) != before {
		t.Fatalf("metadata created views: %d %d", len(list), len(a.live))
	}
	i := slices.IndexFunc(list, func(e remote.DirectoryEntry) bool { return e.Kind == "checkout" && e.Missing })
	if i < 0 || len(list[i].Launch) != 0 {
		t.Fatal("missing checkout can launch")
	}
	a.state.Projects = nil
	if got := a.phoneDirectory(); len(got) != 0 {
		t.Fatal("removed project remained accessible")
	}
}

func TestPhoneDirectoryIncludesGeneralChatSessions(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	gp := a.generalProject()
	tid := workspace.ID()
	sid := "Codex:general-1"
	a.terminals = append(a.terminals, workspace.Session{
		ID:        tid,
		ProjectID: workspace.GeneralProjectID,
		Agent:     "Codex",
		Name:      "General Codex",
		Cwd:       gp.Root,
	})
	a.live[tid] = &liveSession{
		Running:   true,
		RunID:     "run-general-codex",
		SessionID: sid,
	}
	defer delete(a.live, tid)
	a.state.Sessions = append(a.state.Sessions, workspace.Session{
		ID:         sid,
		ProjectID:  workspace.GeneralProjectID,
		Agent:      "Codex",
		Name:       "General Codex",
		Cwd:        gp.Root,
		ExternalID: "general-1",
	})

	entries := a.phoneDirectory()
	var foundProject, foundSession bool
	for _, e := range entries {
		if e.Kind == "project" && e.ID == workspace.GeneralProjectID {
			foundProject = true
		}
		if e.Kind == "session" && e.ID == sid {
			foundSession = true
			if e.RunID != "run-general-codex" || e.TerminalID != tid || e.State != "running" {
				t.Fatalf("unexpected general session directory entry: %+v", e)
			}
		}
	}
	if !foundProject || !foundSession {
		t.Fatalf("expected general project and session in phoneDirectory, got %+v", entries)
	}

	tt := newTester(t, func() { mountTestApp(a) }, 100, 100)
	type convResult struct {
		src remote.ConversationSource
		err error
	}
	done := make(chan convResult, 1)
	go func() {
		src, err := (phoneHost{a}).Conversation(context.Background(), sid)
		done <- convResult{src, err}
	}()
	var got convResult
	finished := false
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case got = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if got.err != nil || got.src.Agent != "Codex" || !got.src.Running {
		t.Fatalf("Conversation(general) = %+v, %v", got.src, got.err)
	}
}
