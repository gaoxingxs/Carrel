package desktop

import (
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestPhoneAlertsIndependentOfAcknowledgementAndQuiet(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 0
	l := &liveSession{Running: true, SessionID: "session", RunID: "run"}
	a.live["term"] = l
	t.Cleanup(func() { clear(a.live) })
	a.state.ActiveSession = "term"
	a.focused = false
	a.state.Quiet = true
	local := recordAlerts(a)
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	for _, state := range []string{"done", "blocked", "error", stateAttention} {
		a.setStatus("term", l, agentStatus{State: state})
		a.setStatus("term", l, agentStatus{State: state})
		// A phone acknowledgement must not silence the other phones.
		a.acknowledgeStatus("term")
	}
	if len(received) != 4 || len(*local) != 0 {
		t.Fatalf("phone %d desktop %d", len(received), len(*local))
	}
	for i, v := range received {
		if v.SessionID != "session" || v.RunID != "run" || v.EventID == "" {
			t.Fatalf("missing target %+v", v)
		}
		if i > 0 && v.EventID == received[i-1].EventID {
			t.Fatal("event reused")
		}
	}
	a.setStatus("term", l, agentStatus{State: "working"})
	a.setStatus("term", l, agentStatus{State: "done"})
	if len(received) != 5 || len(*local) != 0 {
		t.Fatal("desktop quiet leaked into phone events")
	}
}

func TestPhoneQuestionsWhileAnsweringOnDesktop(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 0
	l := &liveSession{Running: true, RunID: "run"}
	a.live["term"] = l
	t.Cleanup(func() { clear(a.live) })
	a.state.ActiveSession = "term"
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	question := func(step, answer string) {
		t.Helper()
		q := remote.ParseQuestion("Question " + step + "/2\nShare details.\n› " + answer + "\nenter to submit answer | esc to interrupt")
		if q == nil {
			t.Fatal("invalid Codex question fixture")
		}
		a.observeQuestion("term", l, true)
		a.phoneObservedQuestion("term", l, q, nil)
	}
	question("1", "Type your answer (optional)")
	if len(received) != 1 {
		t.Fatal("background question did not notify", received)
	}
	a.focused = true
	a.markSeen()
	for _, step := range []string{"1", "2", "1", "2"} {
		question(step, "正在回答")
		question(step, "正在回答 Codex 的问题")
	}
	// A new status/message during the interaction is quiet too.
	a.setStatus("term", l, agentStatus{State: "blocked", Kind: "question", Msg: "Review your answers"})
	if len(received) != 1 {
		t.Fatalf("phone interrupted desktop answers: %d alerts", len(received))
	}
	// Leaving the pane does not replay an old question, but new events notify.
	a.focused = false
	question("2", "正在回答 Codex 的问题")
	if len(received) != 1 {
		t.Fatal("old question replayed after leaving desktop")
	}
	question("1", "Type your answer (optional)")
	a.setStatus("term", l, agentStatus{State: "working"})
	a.setStatus("term", l, agentStatus{State: "done"})
	if len(received) != 3 {
		t.Fatal("background events were lost", received)
	}
}

func TestPhoneAlertDesktopFocusDuringDelay(t *testing.T) {
	ui.TakeTurn(t)
	for _, paint := range []bool{false, true} {
		t.Run(map[bool]string{false: "before next frame", true: "after frame"}[paint], func(t *testing.T) {
			a := testApp(t)
			a.alertDelay = 10 * time.Millisecond
			l := &liveSession{Running: true, RunID: "run"}
			a.live["term"] = l
			t.Cleanup(func() { clear(a.live) })
			a.state.ActiveSession = "term"
			var received []remote.Alert
			a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
			a.setStatus("term", l, agentStatus{State: "blocked", Kind: "question"})
			a.focused = true
			if paint {
				a.markSeen()
				// Leaving again before the timer fires must not revive the alert.
				a.focused = false
			}
			time.Sleep(20 * time.Millisecond)
			a.drain()
			if len(received) != 0 {
				t.Fatal("queued phone alert interrupted desktop", received)
			}
		})
	}
}

func TestPhoneAlertsFollowDesktopPanes(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 0
	p := workspace.Project{ID: workspace.ID(), Name: "project", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	first, second := fixtureTerminal(t, a, p), fixtureTerminal(t, a, p)
	a.state.ActiveSession, a.focused = first, true
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	tt := newTester(t, a.view, 1440, 900)
	set := func(id, state string) { a.setStatus(id, a.live[id], agentStatus{State: state}) }
	for _, state := range []string{"blocked", "done", "error", stateAttention} {
		set(first, state)
	}
	set(second, "blocked")
	if len(received) != 1 || received[0].ID != second {
		t.Fatal("active and background panes were not distinguished", received)
	}
	tt.Key(appMod, ui.KeyBackslash)
	if beside, _ := a.besideTerminal(); beside != second {
		t.Fatal("split fixture did not open")
	}
	set(second, "working")
	set(second, "blocked")
	if len(received) != 1 {
		t.Fatal("visible split pane notified")
	}
	// A selected terminal behind the overview is not being watched.
	a.overview = true
	set(first, "working")
	set(first, "blocked")
	if len(received) != 2 || received[1].ID != first {
		t.Fatal("overview suppressed background alert", received)
	}
}

func TestPhoneAlertCoalescingExitAndReplacement(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 10 * time.Millisecond
	l := &liveSession{Running: true, RunID: "run"}
	a.live["term"] = l
	t.Cleanup(func() { clear(a.live) })
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	a.setStatus("term", l, agentStatus{State: "blocked"})
	a.setStatus("term", l, agentStatus{State: "blocked", Msg: "Allow writing?"})
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if len(received) != 1 || received[0].Body != "Allow writing?" {
		t.Fatal("signals not merged", received)
	}
	a.setStatus("term", l, agentStatus{State: "done"})
	l.Running = false
	l.Status = agentStatus{} // terminalExited clears display status
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if len(received) != 2 {
		t.Fatal("completion lost on process exit")
	}
	l.Running = true
	a.setStatus("term", l, agentStatus{State: "blocked"})
	a.setStatus("term", l, agentStatus{State: "working"})
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if len(received) != 2 {
		t.Fatal("resolved event sent")
	}
	a.setStatus("term", l, agentStatus{State: "blocked"})
	l.RunID = "new"
	time.Sleep(20 * time.Millisecond)
	a.drain()
	if len(received) != 2 {
		t.Fatal("stale run sent")
	}
}

func TestPhoneNewQuestionWithoutStatusTransition(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 0
	l := &liveSession{Running: true, RunID: "run"}
	a.live["term"] = l
	t.Cleanup(func() { clear(a.live) })
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	a.setStatus("term", l, agentStatus{State: "blocked", Kind: "question"})
	first := remote.ParseQuestion("Run tests?\n❯ 1. Yes\n  2. No\nEnter to confirm · Esc to cancel\n")
	second := remote.ParseQuestion("Write file?\n❯ 1. Yes\n  2. No\nEnter to confirm · Esc to cancel\n")
	if first == nil || second == nil {
		t.Fatal("fixture questions")
	}
	a.phoneObservedQuestion("term", l, first, nil)
	a.phoneObservedQuestion("term", l, first, nil)
	if len(received) != 1 {
		t.Fatal("same question repeated")
	}
	a.phoneObservedQuestion("term", l, second, nil)
	if len(received) != 2 || received[0].EventID == received[1].EventID {
		t.Fatal("new question lost")
	}
}
