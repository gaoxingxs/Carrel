package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestCodexTerminalMessagesAttachToChatAfterDelayedDiscovery(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	start := time.Now().Add(-2 * time.Minute)
	var ids []string
	var records []agents.Record
	for i, message := range []string{"First terminal message", "Second terminal message"} {
		id := fixtureTerminal(t, a, p)
		ids = append(ids, id)
		at := start.Add(time.Duration(i) * time.Minute)
		a.processChanged(id, agentproc.Agent{PID: 100 + i, Name: "Codex", Started: at})
		r := agents.Record{Agent: "Codex", ID: id, Cwd: p.Root, Created: at.Add(2 * time.Second), Updated: at.Add(5 * time.Second), Path: filepath.Join(p.Root, id+".jsonl")}
		var data []byte
		for _, item := range []struct{ role, text string }{{"user", message}, {"assistant", "Reply to " + message}} {
			line, err := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": item.role, "content": []map[string]string{{"type": "input_text", "text": item.text}}}})
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, append(line, '\n')...)
		}
		if err := os.WriteFile(r.Path, data, 0600); err != nil {
			t.Fatal(err)
		}
		a.live[id].Term.Feed([]byte(message + "\r\nReply to " + message))
		records = append(records, r)
	}
	// The first pane is already in Chat when both transcripts are discovered;
	// the second stays in Terminal until discovery has finished.
	a.chatFor(ids[1])
	a.state.ActiveSession = ids[0]
	tt := newTester(t, a.view, 1200, 800)
	click(t, tt, T("Chat"))
	a.catalogRecords, a.catalogLoaded = records, true
	a.mergeCatalog()
	if len(a.state.Sessions) != 2 {
		t.Fatalf("unbound placeholders remain: %d sessions", len(a.state.Sessions))
	}
	for i, id := range ids {
		if a.live[id].SessionID != records[i].Key() {
			t.Fatalf("terminal %d attached to %q, want %q", i, a.live[id].SessionID, records[i].Key())
		}
		a.state.ActiveSession = id
		term := a.live[id].Term
		publishFrame(tt)
		if i == 0 && a.chats[id].terminal {
			t.Fatal("attaching the transcript switched away from Chat")
		}
		if i == 1 {
			if !a.chats[id].terminal {
				t.Fatal("attaching the transcript switched away from Terminal")
			}
			click(t, tt, T("Chat"))
		}
		v := waitChat(t, a, id, tt, 1)
		if len(v.refs) != 2 || len(v.outbox) != 0 || a.live[id].Term != term {
			t.Fatalf("terminal conversation changed: refs=%d outbox=%d", len(v.refs), len(v.outbox))
		}
		for _, ref := range v.refs {
			if _, ok := tt.Find(ref.Preview); !ok {
				t.Fatalf("terminal %d message not rendered: %q", i, ref.Preview)
			}
		}
	}
}

func TestReattachedCodexPlaceholderBindsExistingTranscript(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	agent := agentproc.Agent{PID: 123, Name: "Codex", Started: time.Now().Add(-time.Minute)}
	a.processChanged(id, agent)
	placeholder := a.live[id].SessionID
	// Reattachment restores the placeholder before discovering its process.
	a.live[id].Detected = agentproc.Agent{}
	r := agents.Record{Agent: "Codex", ID: "reattached", Cwd: p.Root, Created: agent.Started.Add(time.Second), Updated: time.Now()}
	a.catalogRecords, a.catalogLoaded = []agents.Record{r}, true
	a.mergeCatalog()
	a.processChanged(id, agent)
	if a.live[id].SessionID != r.Key() || a.state.Session(placeholder) != nil {
		t.Fatal("idle restored terminal did not bind to the already loaded transcript")
	}
}

func TestConcurrentCodexTranscriptsRemainUnboundWhenAmbiguous(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	start := time.Now()
	var ids []string
	for i := range 2 {
		id := fixtureTerminal(t, a, p)
		ids = append(ids, id)
		a.processChanged(id, agentproc.Agent{PID: 100 + i, Name: "Codex", Started: start})
		a.catalogRecords = append(a.catalogRecords, agents.Record{Agent: "Codex", ID: id, Cwd: p.Root, Created: start.Add(time.Second), Updated: start})
	}
	a.mergeCatalog()
	for _, id := range ids {
		if s := a.state.Session(a.live[id].SessionID); s == nil || s.ExternalID != "" {
			t.Fatal("overlapping process and transcript times must not guess a conversation")
		}
	}
}

func fixtureTerminal(t testing.TB, a *App, p workspace.Project) string {
	t.Helper()
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	term, err := terminal.New(terminal.Options{OnKey: a.terminalKey, Conn: &historyConn{done: make(chan struct{})}, Theme: terminalTheme(), Padding: terminal.Padding{X: 20, Y: 14}, Cursor: terminal.CursorBar, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Shell", Cwd: p.Root, Name: "终端"})
	a.live[id] = &liveSession{Term: term, Running: true}
	a.state.ActiveSession = id
	return id
}

func TestDetectionBindingExitAndSecondAgent(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	id := fixtureTerminal(t, a, p)
	tt := newTester(t, a.view, 1200, 700)
	if len(a.state.Sessions) != 0 {
		t.Fatal("ordinary terminal created a conversation")
	}
	a.processChanged(id, agentproc.Agent{PID: 123, Name: "Codex", Started: time.Now()})
	publishFrame(tt)
	if len(a.state.Sessions) != 1 || !a.sessionSelected(a.state.Sessions[0].ID) {
		t.Fatal("agent not added or selected")
	}
	a.state.Sessions[0].CustomName = true
	a.state.Sessions[0].Name = "保留名称"
	r := agents.Record{Agent: "Codex", ID: "external-123", Cwd: p.Root, Title: "扫描标题", Created: time.Now(), Updated: time.Now()}
	a.catalogRecords = []agents.Record{r}
	a.mergeCatalog()
	publishFrame(tt)
	if len(a.state.Sessions) != 1 || a.live[id].SessionID != r.Key() || a.state.Sessions[0].Name != "保留名称" {
		t.Fatalf("provisional merge failed: %+v", a.state.Sessions)
	}
	a.mergeCatalog()
	if len(a.state.Sessions) != 1 {
		t.Fatal("duplicate import")
	}
	a.processChanged(id, agentproc.Agent{})
	publishFrame(tt)
	if tid, _ := a.sessionTerminal(r.Key()); tid != "" {
		t.Fatal("exited agent still marked running")
	}
	if !a.live[id].Running || a.live[id].SessionID != "" {
		t.Fatal("agent exit killed shell or kept binding")
	}
	a.processChanged(id, agentproc.Agent{PID: 456, Name: "Claude Code"})
	publishFrame(tt)
	if len(a.state.Sessions) != 2 {
		t.Fatal("second agent overwrote first conversation")
	}
	a.closeTerminal(id)
	publishFrame(tt)
	if len(a.terminals) != 0 || len(a.state.Sessions) != 2 {
		t.Fatal("closing tab discarded conversations")
	}
}

func TestAmbiguousSessionsAndExplicitResume(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	id := fixtureTerminal(t, a, p)
	r := agents.Record{Agent: "Codex", ID: "first", Cwd: p.Root, Created: time.Now(), Updated: time.Now()}
	other := r
	other.ID = "second"
	a.catalogRecords = []agents.Record{r, other}
	a.mergeCatalog()
	a.processChanged(id, agentproc.Agent{PID: 123, Name: "Codex"})
	if s := a.state.Session(a.live[id].SessionID); s == nil || s.ExternalID != "" {
		t.Fatal("ambiguous transcripts forcibly bound")
	}
	a.processChanged(id, agentproc.Agent{})
	a.processChanged(id, agentproc.Agent{PID: 456, Name: "Codex", ResumeID: "second"})
	if a.live[id].SessionID != other.Key() {
		t.Fatal("explicit resume not bound")
	}
}

func TestProjectMatchingAndRefreshIsolation(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	a.state.Projects = []workspace.Project{{ID: "parent", Root: root, Extra: []string{filepath.Join(root, "extra")}}, {ID: "nested", Root: filepath.Join(root, "nested")}}
	if a.projectForCwd(filepath.Join(root, "nested", "src")) != "nested" || a.projectForCwd(filepath.Join(root, "extra", "src")) != "parent" || a.projectForCwd(filepath.Dir(root)) != "" {
		t.Fatal("incorrect project scope")
	}
	a.refresh()
	select {
	case <-a.catalogRefresh:
		t.Fatal("file refresh triggers catalog enumeration")
	default:
	}
}

func TestNativeOrdinaryTerminalsRetainStoppedHistory(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires terminal")
	}
	a := testApp(t)
	go a.monitorProcesses()
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	tt.Key(appMod, ui.KeyT)
	if len(a.terminals) != 1 || len(a.state.Sessions) != 0 {
		t.Fatal("ordinary terminal became session")
	}
	first := a.state.ActiveSession
	tt.Key(appMod, ui.KeyT)
	tt.Advance(time.Second) // the new tabs grow in
	click(t, tt, "终端标签 终端 1")
	if a.state.ActiveSession != first {
		t.Fatal("tab switch failed")
	}
	click(t, tt, "关闭终端 终端 1")
	waitUI(t, tt, func() bool { return !a.lifecycle[first] })
	if len(a.terminals) != 1 {
		t.Fatal("close tab failed")
	}
	a.shutdown()
	_, saved, err := workspace.OpenStore(a.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := saved.Session(first); s == nil || s.Agent != "Shell" || s.Origin != "terminal" || s.ExternalID != "" {
		t.Fatal("stopped shell history was not retained as a terminal record")
	}
}

func TestVanishedTranscriptsLeaveTheList(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	kept := agents.Record{Agent: "Codex", ID: "kept", Cwd: p.Root, Created: time.Now(), Updated: time.Now()}
	gone := kept
	gone.ID = "gone"
	a.catalogRecords = []agents.Record{kept, gone}
	a.catalogLoaded = true
	a.mergeCatalog()
	if len(a.state.Sessions) != 2 {
		t.Fatal("not imported")
	}
	a.catalogLoaded = false
	a.catalogRecords = nil
	a.mergeCatalog()
	if len(a.state.Sessions) != 2 {
		t.Fatal("removed before the first complete scan")
	}
	a.catalogLoaded = true
	a.catalogRecords = []agents.Record{kept}
	a.mergeCatalog()
	if len(a.state.Sessions) != 1 || a.state.Sessions[0].ID != kept.Key() {
		t.Fatalf("vanished transcript kept: %+v", a.state.Sessions)
	}
}

func TestSavesWaitForChangesToPause(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	path := filepath.Join(a.store.Dir, "workspace.json")
	for i := range 40 {
		a.state.SidebarWidth = float32(200 + i)
		a.save()
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("wrote while changes continued")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, state, err := workspace.OpenStore(a.store.Dir)
	if err != nil || state.SidebarWidth != 239 {
		t.Fatalf("last state not written: %v %v", state.SidebarWidth, err)
	}
}
