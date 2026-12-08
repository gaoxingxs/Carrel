package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func ownedConversation(t *testing.T, p workspace.Project, id, message string, created time.Time) agents.Record {
	t.Helper()
	path := filepath.Join(p.Root, "rollout-"+id+".jsonl")
	var data []byte
	for _, item := range []struct{ role, kind, text string }{{"user", "input_text", message}, {"assistant", "output_text", "Reply to " + message}} {
		line, err := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": item.role, "content": []map[string]string{{"type": item.kind, "text": item.text}}}})
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, append(line, '\n')...)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return agents.Record{Agent: "Codex", ID: id, Cwd: p.Root, Path: path, Title: message, Created: created, Updated: created}
}

func TestCodexOwnedTranscriptRendersFirstTerminalMessage(t *testing.T) {
	ui.TakeTurn(t)
	for _, scenario := range []string{"single", "simultaneous", "older_idle"} {
		t.Run(scenario, func(t *testing.T) {
			a := testApp(t)
			p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
			a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
			start := time.Now().Add(-time.Minute)
			if scenario != "single" {
				other := fixtureTerminal(t, a, p)
				otherStart := start
				if scenario == "older_idle" {
					otherStart = start.Add(-time.Minute)
				}
				a.processChanged(other, agentproc.Agent{PID: 100, Name: "Codex", Started: otherStart})
			}
			id := fixtureTerminal(t, a, p)
			agent := agentproc.Agent{PID: 200, Name: "Codex", Started: start}
			a.processChanged(id, agent)
			placeholder := a.live[id].SessionID
			r := ownedConversation(t, p, "first", "First terminal message", start.Add(time.Second))
			a.live[id].Term.Feed([]byte(r.Title + "\r\nReply to " + r.Title))
			tt := newTester(t, a.view, 1200, 800)
			click(t, tt, T("Chat")) // Already in Chat when ownership becomes known.
			a.processTranscript(id, agent, a.live[id].gen, r)
			v := waitChat(t, a, id, tt, 1)
			if v.terminal || v.path != r.Path || len(v.refs) != 2 || a.live[id].SessionID != r.Key() || a.state.Session(placeholder) != nil {
				t.Fatalf("first message not attached: path=%q refs=%d", v.path, len(v.refs))
			}
			if _, ok := tt.Find(r.Title); !ok {
				t.Fatal("first terminal message not rendered")
			}
		})
	}
}

func TestCodexOwnedTranscriptSwitchAndStaleObservation(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := fixtureTerminal(t, a, p)
	agent := agentproc.Agent{PID: 123, Name: "Codex", Started: time.Now()}
	a.processChanged(id, agent)
	r := ownedConversation(t, p, "old", "Old message", time.Now())
	a.processTranscript(id, agent, 1, r)
	if a.state.Session(r.Key()) != nil {
		t.Fatal("accepted observation from stale terminal generation")
	}
	a.processTranscript(id, agent, 0, r)
	first := a.live[id].SessionID
	newRecord := ownedConversation(t, p, "new", "New message", time.Now())
	a.processTranscript(id, agent, 0, newRecord)
	if a.live[id].SessionID != newRecord.Key() || a.state.Session(first) == nil {
		t.Fatal("/new did not rebind or discarded old conversation")
	}
	a.processChanged(id, agentproc.Agent{})
	a.processTranscript(id, agent, 0, r)
	if a.live[id].transcript != "" {
		t.Fatal("accepted observation after agent exit")
	}
}

func TestCodexOwnershipCorrectsEarlierHeuristic(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	start := time.Now()
	first := fixtureTerminal(t, a, p)
	a.processChanged(first, agentproc.Agent{PID: 123, Name: "Codex", Started: start})
	r := ownedConversation(t, p, "actual-second", "Message from second terminal", start.Add(time.Second))
	a.catalogRecords = []agents.Record{r}
	a.mergeCatalog()
	if a.live[first].SessionID != r.Key() {
		t.Fatal("expected initial heuristic binding")
	}
	second := fixtureTerminal(t, a, p)
	agent := agentproc.Agent{PID: 456, Name: "Codex", Started: start}
	a.processChanged(second, agent)
	a.processTranscript(second, agent, a.live[second].gen, r)
	if a.live[second].SessionID != r.Key() || a.live[first].SessionID == r.Key() {
		t.Fatal("heuristic prevented the verified owner from binding")
	}
	if s := a.chatSource(first); s == nil || s.ExternalID != "" {
		t.Fatal("displaced terminal did not recover its placeholder")
	}
}

func TestCodexFirstTerminalMessageNativeDiscovery(t *testing.T) {
	ui.TakeTurn(t)
	if runtime.GOOS != "windows" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires Windows ConPTY")
	}
	fixture := buildFixture(t)
	a := testApp(t)
	a.state.LocalTerminals = true
	a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	root, store := shellDir(t), t.TempDir()
	p := workspace.Project{ID: "native-first-message", Root: root}
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	a.discoveryRoots = &agents.Roots{Codex: store, Claude: t.TempDir()}
	a.startDiscovery()
	tt := newTester(t, a.view, 1200, 800)
	var ids []string
	for range 2 {
		a.createTerminal()
		id := a.state.ActiveSession
		ids = append(ids, id)
		term := a.live[id].Term
		publishFrame(tt)
		waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") })
		tt.Type("& '" + fixture + "' --chat --hold-rollout --store '" + store + "'")
		tt.Key(0, ui.KeyEnter)
		waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "CARREL_CHAT_READY") })
		waitUI(t, tt, detected(a, id, "Codex"))
	}
	id := ids[1]
	term := a.live[id].Term
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("terminal: %s", term.Text())
		}
	})
	const message = "First message through the terminal"
	tt.Type(message)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), message) })
	time.Sleep(250 * time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	click(t, tt, T("Chat"))
	v := waitChat(t, a, id, tt, 1)
	if v.path == "" || len(v.refs) != 2 || a.live[id].Term != term {
		t.Fatal("native first turn did not reach Chat")
	}
	if _, ok := tt.Find(message); !ok {
		t.Fatal("native terminal message not rendered")
	}
	if s := a.chatSource(ids[0]); s.ExternalID != "" || s.SourcePath != "" {
		t.Fatal("idle terminal stole the other conversation")
	}
}
