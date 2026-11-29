package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
)

// liveTerminal is a running terminal of p whose program is agent, as the
// process monitor found it.
func liveTerminal(t *testing.T, a *App, p workspace.Project, agent string, detectedAt time.Time) string {
	t.Helper()
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = term.Close() })
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Shell", Name: "终端", Cwd: p.Root})
	a.live[id] = &liveSession{Running: true, Term: term, Created: detectedAt, Detected: agentproc.Agent{PID: 100 + len(a.live), Name: agent}, DetectedAt: detectedAt}
	return id
}

func sessionsNamed(a *App, name string) []workspace.Session {
	var out []workspace.Session
	for _, s := range a.state.Sessions {
		if s.Name == name {
			out = append(out, s)
		}
	}
	return out
}

// What happened in E:\default-space: CodeBuddy found running got a
// placeholder, which was not bound to its transcript while another
// CodeBuddy ran in the same folder, and stayed beside it; the placeholder
// restarted then started another conversation under the same name.
func TestFoundAgentsDoNotDuplicateConversations(t *testing.T) {
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	p := workspace.Project{ID: workspace.ID(), Name: "space", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	start := time.Now().Add(-time.Minute)

	// Another CodeBuddy in the folder, bound to its own conversation.
	other := liveTerminal(t, a, p, "CodeBuddy Code", start.Add(-time.Hour))
	older := agents.Record{Agent: "CodeBuddy Code", ID: "cb-old", Cwd: p.Root, Title: "Earlier work", Created: start.Add(-time.Hour), Updated: start}
	a.catalogRecords, a.catalogLoaded = []agents.Record{older}, true
	a.mergeCatalog()
	a.live[other].SessionID = older.Key()

	// This one, found before it wrote its transcript.
	id := liveTerminal(t, a, p, "CodeBuddy Code", start)
	placeholder := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "CodeBuddy Code", Name: "Check OSC 7501", Cwd: p.Root, Created: start, Origin: "detected"}
	a.state.Sessions = append(a.state.Sessions, placeholder)
	a.live[id].SessionID = placeholder.ID
	rec := agents.Record{Agent: "CodeBuddy Code", ID: "cb-new", Cwd: p.Root, Title: "Check OSC 7501", Created: start.Add(30 * time.Second), Updated: time.Now()}
	a.catalogRecords = []agents.Record{older, rec}
	a.mergeCatalog()
	if got := sessionsNamed(a, "Check OSC 7501"); len(got) != 1 || got[0].ExternalID != "cb-new" || a.live[id].SessionID != rec.Key() {
		t.Fatalf("not bound to its transcript: %+v", got)
	}

	// Placeholders left by agents that ended go, once the catalog lists
	// their agents' conversations; one of an agent it does not read stays.
	stale := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "CodeBuddy Code", Name: "Check OSC 7501", Origin: "detected", Created: start}
	other2 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Custom CLI", Name: "custom", Origin: "detected", Created: start}
	a.state.Sessions = append(a.state.Sessions, stale, other2)
	a.mergeCatalog()
	if got := sessionsNamed(a, "Check OSC 7501"); len(got) != 1 || a.state.Session(other2.ID) == nil {
		t.Fatalf("placeholders: %+v", a.state.Sessions)
	}
	// A placeholder whose agent still runs stays until its transcript comes.
	running := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "CodeBuddy Code", Name: "still going", Origin: "detected", Created: time.Now()}
	a.state.Sessions = append(a.state.Sessions, running)
	third := liveTerminal(t, a, p, "CodeBuddy Code", time.Now())
	a.live[third].SessionID = running.ID
	a.mergeCatalog()
	if a.state.Session(running.ID) == nil {
		t.Fatal("dropped the placeholder of a running agent")
	}
}

// Codex and Antigravity take no ID for a new conversation: one going on
// with an earlier conversation (-c, resume --last) is bound to the one it
// then writes to, rather than listed again beside it.
func TestContinuedConversationIsNotListedAgain(t *testing.T) {
	for _, agent := range []string{"Codex", "Antigravity CLI", "OpenCode"} {
		t.Run(agent, func(t *testing.T) {
			a := testApp(t)
			t.Cleanup(func() { clear(a.live) })
			p := workspace.Project{ID: workspace.ID(), Name: "space", Root: t.TempDir()}
			a.state.Projects = []workspace.Project{p}
			start := time.Now().Add(-time.Minute)
			earlier := agents.Record{Agent: agent, ID: "conv-1", Cwd: p.Root, Title: "Port the settings", Created: start.Add(-48 * time.Hour), Updated: start.Add(-24 * time.Hour)}
			untouched := agents.Record{Agent: agent, ID: "conv-0", Cwd: p.Root, Title: "Older", Created: start.Add(-72 * time.Hour), Updated: start.Add(-72 * time.Hour)}
			a.catalogRecords, a.catalogLoaded = []agents.Record{earlier, untouched}, true
			a.mergeCatalog()

			id := liveTerminal(t, a, p, "", start)
			a.live[id].Detected = agentproc.Agent{}
			a.processChanged(id, agentproc.Agent{PID: 9, Name: agent, Continue: true, Started: start})
			placeholder := a.live[id].SessionID
			if s := a.state.Session(placeholder); s == nil || s.ExternalID != "" {
				t.Fatalf("placeholder %+v", s)
			}
			// It writes to the conversation it went on with.
			earlier.Updated = time.Now()
			a.catalogRecords = []agents.Record{earlier, untouched}
			a.mergeCatalog()
			if a.live[id].SessionID != earlier.Key() || a.state.Session(placeholder) != nil || len(a.state.Sessions) != 2 {
				t.Fatalf("bound to %q: %+v", a.live[id].SessionID, a.state.Sessions)
			}
		})
	}
	pi, _ := findAgentDef("Pi")
	if args := newSessionArgs(pi, []string{"pi"}, ""); !strings.HasPrefix(args, "--session-id\n") {
		t.Fatalf("pi args %q", args)
	}
}

// An agent started with its conversation's ID is that conversation from
// the start: its transcript, once written, is the same session.
func TestAgentStartedWithItsSessionIDIsOneSession(t *testing.T) {
	a := testApp(t)
	t.Cleanup(func() { clear(a.live) })
	p := workspace.Project{ID: workspace.ID(), Name: "space", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.catalogLoaded = true
	id := liveTerminal(t, a, p, "", time.Now())
	a.live[id].Detected = agentproc.Agent{}
	a.processChanged(id, agentproc.Agent{PID: 7, Name: "CodeBuddy Code", ResumeID: "0f0e-uuid"})
	rec := agents.Record{Agent: "CodeBuddy Code", ID: "0f0e-uuid", Cwd: p.Root, Title: "Fix the build", Created: time.Now(), Updated: time.Now()}
	if s := a.state.Session(a.live[id].SessionID); s == nil || s.ID != rec.Key() || s.ExternalID != rec.ID {
		t.Fatalf("session %+v", s)
	}
	a.catalogRecords = []agents.Record{rec}
	a.mergeCatalog()
	n := 0
	for _, s := range a.state.Sessions {
		if s.Agent == "CodeBuddy Code" {
			n++
		}
	}
	if n != 1 || a.state.Session(rec.Key()).Name != "Fix the build" {
		t.Fatalf("sessions %+v", a.state.Sessions)
	}

	// New sessions are started with an ID where the agent takes one, but
	// not when the command already picks a conversation.
	d, _ := findAgentDef("CodeBuddy Code")
	if args := newSessionArgs(d, []string{"cbc"}, ""); !strings.HasPrefix(args, "--session-id\n") || len(strings.Split(args, "\n")[1]) != 36 {
		t.Fatalf("args %q", args)
	}
	for _, picked := range [][]string{{"cbc", "-c"}, {"cbc", "--resume=x"}} {
		if args := newSessionArgs(d, picked, ""); args != "" {
			t.Fatalf("%v: %q", picked, args)
		}
	}
	if args := newSessionArgs(d, []string{"cbc"}, "--resume\nabc"); args != "--resume\nabc" {
		t.Fatalf("resume args %q", args)
	}
	codex, _ := findAgentDef("Codex")
	if args := newSessionArgs(codex, []string{"codex"}, ""); args != "" {
		t.Fatalf("codex takes no ID: %q", args)
	}
	// Restarting a placeholder starts a conversation with its ID too.
	fakeProgram(t, "cbc")
	cmd, err := a.resumeCommand(workspace.Session{Agent: "CodeBuddy Code", Origin: "detected"}, p)
	if err != nil || !slices.Contains(cmd, "--session-id") {
		t.Fatalf("restart %v %v", cmd, err)
	}
}

// CodeBuddy Code reports no states (OSC 7501), but turns a spinner before
// its title while a turn runs: then it is at work, and finished once it
// stops.
func TestTitleSpinnerShowsAnAgentAtWork(t *testing.T) {
	a := testApp(t)
	a.alertDelay = 0
	alerts := recordAlerts(a)
	t.Cleanup(func() { clear(a.live) })
	p := workspace.Project{ID: workspace.ID(), Name: "space", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := liveTerminal(t, a, p, "CodeBuddy Code", time.Now())
	l := a.live[id]
	title := func(s string) { l.title = s; a.titleStatus(id, l) }

	title("✳ Check OSC 7501")
	if l.Status.State != "" {
		t.Fatalf("idle title: %+v", l.Status)
	}
	title("⠋ Check OSC 7501")
	title("⠙ Check OSC 7501")
	if l.Status.State != "working" || len(*alerts) != 0 {
		t.Fatalf("spinner: %+v", l.Status)
	}
	if cards := a.agentCards(); len(cards) != 1 || cards[0].group != groupWorking {
		t.Fatalf("board: %+v", cards)
	}
	// A bell mid-turn asks for the person; the spinner's frames keep it.
	a.ring(id, l, "")
	title("⠹ Check OSC 7501")
	if l.Status.State != stateAttention {
		t.Fatalf("bell mid-turn: %+v", l.Status)
	}
	title("✳ Check OSC 7501")
	if l.Status.State != "done" || len(*alerts) != 2 {
		t.Fatalf("turn end: %+v %v", l.Status, *alerts)
	}
	// A program that reports its own states is not read from its title.
	l.reported = true
	title("⠋ x")
	if l.Status.State != "done" {
		t.Fatalf("reported program read from its title: %+v", l.Status)
	}
}
