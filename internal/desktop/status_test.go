package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/hc"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type alertLog []string

func TestCodeBuddySkippedRunKeepsOneCompletion(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.focused = false
	local := recordAlerts(a)
	var phone []remote.Alert
	a.phoneAlertFn = func(alert remote.Alert) { phone = append(phone, alert) }
	const id = "codebuddy"
	l := &liveSession{Running: true, Detected: agentproc.Agent{Name: "CodeBuddy Code"}}
	a.live[id] = l
	t.Cleanup(func() { clear(a.live) })
	title := func(prefix string) {
		l.title = prefix + " task"
		a.titleStatus(id, l)
	}
	title("⠋")
	title("✳")
	finished := l.Status
	// The 11/30 trace re-entered preparing 595 ms after AGENT_ENDED
	// and emitted RUN_SKIPPED 88 ms later, after both alerts had flushed.
	time.Sleep(595 * time.Millisecond)
	a.drainUpdates()
	l.lastInput = time.Now() // a draft keystroke doesn't submit another turn
	title("⠋")
	time.Sleep(88 * time.Millisecond)
	title("✳")
	time.Sleep(a.alertDelay + 50*time.Millisecond)
	a.drainUpdates()
	if l.Status != finished || len(*local) != 1 || len(phone) != 1 {
		t.Fatalf("skipped run changed completion: %v, desktop %v, phone %d", l.Status, *local, len(phone))
	}
	l.lastSubmit = time.Now()
	title("⠋")
	if l.Status.State != "working" {
		t.Fatalf("follow-up input did not start a new turn: %v", l.Status)
	}
	title("✳")
	time.Sleep(a.alertDelay + 50*time.Millisecond)
	a.drainUpdates()
	if l.Status.State != "done" || len(*local) != 2 || len(phone) != 2 || phone[0].EventID == phone[1].EventID {
		t.Fatalf("missing follow-up completion: %v, desktop %v, phone %v", l.Status, *local, phone)
	}
}

func TestCodeBuddyShortExternalTurnUsesTranscript(t *testing.T) {
	ui.TakeTurn(t)
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replaced=%t", replace), func(t *testing.T) {
			a := &App{ctx: t.Context(), updates: make(chan func(), 1), live: map[string]*liveSession{}}
			alerts := recordAlerts(a)
			path := filepath.Join(t.TempDir(), "session.jsonl")
			const id = "term"
			l := &liveSession{Running: true, SessionID: "session", titled: true}
			a.state.Sessions = []workspace.Session{{ID: l.SessionID, Agent: "CodeBuddy Code", SourcePath: path}}
			a.live[id] = l
			a.setStatus(id, l, agentStatus{State: "done"})
			l.Status.Since = time.Now().Add(-time.Second)
			now := time.Now().UnixMilli()
			input := fmt.Sprintf(`{"type":"message","role":"user","timestamp":%d,"content":"next task"}`, now)
			if err := os.WriteFile(path, []byte(input+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			l.title = "⠋ task"
			a.titleStatus(id, l)
			l.title = "✳ task"
			a.titleStatus(id, l)
			if replace {
				l.gen++
			}
			select {
			case apply := <-a.updates:
				apply()
			case <-time.After(3 * time.Second):
				t.Fatal("external user turn was not found")
			}
			want := 2
			if replace {
				want = 1
			}
			if len(*alerts) != want {
				t.Fatalf("got %v, want %d alerts", *alerts, want)
			}
		})
	}
}

func TestQuestionObservationAlertsOnceAndPreservesReports(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	alerts := recordAlerts(a)
	a.alertDelay = 0
	a.focused = false
	l := &liveSession{Running: true, Status: agentStatus{State: "working"}}
	a.live["silent"] = l
	t.Cleanup(func() { delete(a.live, "silent") })
	a.observeQuestion("silent", l, true)
	a.observeQuestion("silent", l, true)
	if len(*alerts) != 1 || l.Status.Kind != "question" || a.attentionCount() != 1 {
		t.Fatal("missing or duplicate alert", *alerts)
	}
	a.observeQuestion("silent", l, false)
	if l.Status.State != "blocked" {
		t.Fatal("cleared on a partial redraw")
	}
	a.observeQuestion("silent", l, false)
	if l.Status.State != "working" {
		t.Fatal("question did not clear")
	}
	a.state.Quiet = true
	a.observeQuestion("silent", l, true)
	if len(*alerts) != 1 || l.Status.Kind != "question" {
		t.Fatal("quiet mode")
	}
	a.setStatus("silent", l, agentStatus{State: "blocked", Kind: "permission", Msg: "approval"})
	a.observeQuestion("silent", l, false)
	a.observeQuestion("silent", l, false)
	if l.Status.Kind != "permission" {
		t.Fatal("overwrote process report")
	}
}

func recordAlerts(a *App) *alertLog {
	log := &alertLog{}
	a.alertFn = func(id, title, body string) { *log = append(*log, id+"|"+body) }
	return log
}

func TestStatusAlertsOnlyWhatThePersonIsNotWatching(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	alerts := recordAlerts(a)
	a.alertDelay = 0
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	front, back := workspace.ID(), workspace.ID()
	for _, id := range []string{front, back} {
		a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Shell", Name: "终端"})
		a.live[id] = &liveSession{Running: true}
	}
	// These have no view for the app's shutdown to close.
	t.Cleanup(func() { clear(a.live) })
	a.state.ActiveSession = front
	a.focused = true

	a.setStatus(front, a.live[front], agentStatus{State: "blocked", Kind: "permission"})
	if len(*alerts) != 0 || a.attentionCount() != 1 {
		t.Fatalf("watched terminal alerted: %v", *alerts)
	}
	a.setStatus(back, a.live[back], agentStatus{State: "done"})
	a.setStatus(back, a.live[back], agentStatus{State: "done"})
	if len(*alerts) != 1 || !strings.HasPrefix((*alerts)[0], back+"|已完成") || a.attentionCount() != 2 {
		t.Fatalf("background done: %v, %d", *alerts, a.attentionCount())
	}

	// Cmd+J: the one that has waited longest, other than the one in front.
	a.nextAttention()
	if a.state.ActiveSession != back {
		t.Fatal("next attention not revealed")
	}
	a.markSeen()
	if a.live[back].Status.needsYou() || a.attentionCount() != 1 {
		t.Fatal("seen done still needs the person")
	}
	// Blocked stays until the program moves on, even once seen.
	a.state.ActiveSession = front
	a.markSeen()
	if !a.live[front].Status.needsYou() {
		t.Fatal("seen blocked dropped")
	}

	// A bell never replaces a program's own state; it marks an idle one.
	a.focused = false
	a.ring(front, a.live[front], "响铃")
	if a.live[front].Status.State != "blocked" {
		t.Fatal("bell replaced 7501 state")
	}
	a.ring(back, a.live[back], "")
	if a.live[back].Status.State != stateAttention || len(*alerts) != 2 {
		t.Fatalf("bell in background: %+v %v", a.live[back].Status, *alerts)
	}
	a.focused = true
	a.state.ActiveSession = back
	a.markSeen()
	if a.live[back].Status.State != "" {
		t.Fatal("seen bell not cleared")
	}

	// The core clearing a status clears it here.
	a.live[front].Address = "t1"
	a.coreStatus("t1", nil)
	if a.live[front].Status.State != "" || a.attentionCount() != 0 {
		t.Fatal("cleared status kept")
	}
	a.coreStatus("t1", &hc.Status{State: "error", Msg: "测试失败"})
	if a.live[front].Status.describe() != "测试失败" || len(*alerts) != 3 {
		t.Fatalf("core error: %+v %v", a.live[front].Status, *alerts)
	}
}

func TestAttentionShownInTheWindow(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	first := fixtureTerminal(t, a, p)
	second := fixtureTerminal(t, a, p)
	a.state.ActiveSession = first
	a.focused = true
	tt := newTester(t, a.view, 1300, 760)
	a.setStatus(second, a.live[second], agentStatus{State: "blocked", Kind: "question"})
	publishFrame(tt)
	if !tt.HasText("1 个需要你") {
		t.Fatal("attention count missing")
	}
	click(t, tt, "1 个需要你")
	if a.state.ActiveSession != second {
		t.Fatal("attention button did not reveal the terminal")
	}
	tt.Advance(time.Second) // past the transitions the click started
	if tt.FrameRequested() {
		t.Fatal("status indicators keep requesting frames")
	}
}

func TestLocalBellNeedsYou(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	fixture := buildFixture(t)
	a := testApp(t)
	alerts := recordAlerts(a)
	p := workspace.Project{ID: workspace.ID(), Name: "本地", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	id := a.state.ActiveSession
	term := a.live[id].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") || strings.Contains(term.Text(), "$") })
	a.focused = false
	if runtime.GOOS == "windows" {
		tt.Type("& '" + fixture + "' --store '" + t.TempDir() + "' --bell")
	} else {
		tt.Type("'" + fixture + "' --store '" + t.TempDir() + "' --bell")
	}
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return a.live[id].Status.State == stateAttention })
	waitUI(t, tt, func() bool { return len(*alerts) > 0 })
	if len(*alerts) != 1 || !strings.Contains(strings.Join(*alerts, " "), "CARREL_FIXTURE_NEEDS_YOU") {
		t.Fatalf("notification text not passed on: %v", *alerts)
	}
	a.post(func() { a.focused = true })
	waitUI(t, tt, func() bool { return a.live[id].Status.State == "" })
	tt.Key(0, ui.KeyEnter)
}

func TestCoreAgentReportsStatus(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_HC=1 and MYGO_GHOSTTY_VT")
	}
	fixture := buildFixture(t)
	root := shellDir(t)
	a, c := coreApp(t, t.TempDir())
	alerts := recordAlerts(a)
	filter := a.coreLabels()
	t.Cleanup(func() {
		items, _ := c.List(t.Context(), filter, true)
		for _, item := range items {
			a.discard(c, item.Address, true)
		}
	})
	if err := c.Subscribe(t.Context(), filter, a.coreEvent); err != nil {
		t.Fatal(err)
	}
	p := workspace.Project{ID: workspace.ID(), Name: "核心", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	id := a.state.ActiveSession
	term := a.live[id].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") || strings.Contains(term.Text(), "$") })
	a.focused = false
	if runtime.GOOS == "windows" {
		tt.Type("& '" + fixture + "' --store '" + t.TempDir() + "' --status 'working,blocked/permission/允许写入 main.go？'")
	} else {
		tt.Type("'" + fixture + "' --store '" + t.TempDir() + "' --status 'working,blocked/permission/允许写入 main.go？'")
	}
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return a.live[id].Status.State == "blocked" })
	st := a.live[id].Status
	if st.Kind != "permission" || st.Msg != "允许写入 main.go？" || a.attentionCount() != 1 {
		t.Fatalf("status: %+v", st)
	}
	waitUI(t, tt, func() bool { return len(*alerts) > 0 })
	if len(*alerts) != 1 || !strings.HasSuffix((*alerts)[0], "允许写入 main.go？") {
		t.Fatalf("alerts: %v", *alerts)
	}
	tt.Key(0, ui.KeyEnter)
}
