package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentdesk/internal/agentproc"
	"agentdesk/internal/agents"
	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func fixtureTerminal(t *testing.T, a *App, p workspace.Project) string {
	t.Helper()
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminalTheme(), Padding: terminal.Padding{X: 20, Y: 14}, Cursor: terminal.CursorBar, NoBlink: true})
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
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	id := fixtureTerminal(t, a, p)
	tt := ui.NewTester(a.view, 1200, 700)
	if len(a.state.Sessions) != 0 {
		t.Fatal("ordinary terminal created a conversation")
	}
	a.processChanged(id, agentproc.Agent{PID: 123, Name: "Codex", Started: time.Now()})
	tt.Frame()
	if len(a.state.Sessions) != 1 || !a.sessionSelected(a.state.Sessions[0].ID) {
		t.Fatal("agent not added or selected")
	}
	a.state.Sessions[0].CustomName = true
	a.state.Sessions[0].Name = "保留名称"
	r := agents.Record{Agent: "Codex", ID: "external-123", Cwd: p.Root, Title: "扫描标题", Created: time.Now(), Updated: time.Now()}
	a.catalogRecords = []agents.Record{r}
	a.mergeCatalog()
	tt.Frame()
	if len(a.state.Sessions) != 1 || a.live[id].SessionID != r.Key() || a.state.Sessions[0].Name != "保留名称" {
		t.Fatalf("provisional merge failed: %+v", a.state.Sessions)
	}
	a.mergeCatalog()
	if len(a.state.Sessions) != 1 {
		t.Fatal("duplicate import")
	}
	a.processChanged(id, agentproc.Agent{})
	tt.Frame()
	if tid, _ := a.sessionTerminal(r.Key()); tid != "" {
		t.Fatal("exited agent still marked running")
	}
	if !a.live[id].Running || a.live[id].SessionID != "" {
		t.Fatal("agent exit killed shell or kept binding")
	}
	a.processChanged(id, agentproc.Agent{PID: 456, Name: "Claude Code"})
	tt.Frame()
	if len(a.state.Sessions) != 2 {
		t.Fatal("second agent overwrote first conversation")
	}
	a.closeTerminal(id)
	tt.Frame()
	if len(a.terminals) != 0 || len(a.state.Sessions) != 2 {
		t.Fatal("closing tab discarded conversations")
	}
}

func TestAmbiguousSessionsAndExplicitResume(t *testing.T) {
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

func TestNativeOrdinaryTerminalTabsNotPersisted(t *testing.T) {
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires terminal")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := ui.NewTester(a.view, 1200, 700)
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
	if len(a.terminals) != 1 {
		t.Fatal("close tab failed")
	}
	a.shutdown()
	_, saved, err := workspace.OpenStore(a.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Sessions) != 0 || saved.ActiveSession != "" {
		t.Fatal("shell persisted as conversation")
	}
}

func TestVanishedTranscriptsLeaveTheList(t *testing.T) {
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
