package desktop

import (
	"testing"
	"time"

	"carrel/internal/remote"
)

func TestPhoneAlertsIndependentOfDesktopSeen(t *testing.T) {
	a := testApp(t)
	a.alertDelay = 0
	l := &liveSession{Running: true, SessionID: "session", RunID: "run"}
	a.live["term"] = l
	t.Cleanup(func() { clear(a.live) })
	a.state.ActiveSession = "term"
	a.focused = true
	local := recordAlerts(a)
	var received []remote.Alert
	a.phoneAlertFn = func(v remote.Alert) { received = append(received, v) }
	for _, state := range []string{"done", "blocked", "error", stateAttention} {
		a.setStatus("term", l, agentStatus{State: state})
		a.setStatus("term", l, agentStatus{State: state})
		a.markSeen()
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
	a.focused = false
	a.state.Quiet = true
	a.setStatus("term", l, agentStatus{State: "working"})
	a.setStatus("term", l, agentStatus{State: "done"})
	if len(received) != 5 || len(*local) != 0 {
		t.Fatal("desktop quiet leaked into phone events")
	}
}

func TestPhoneAlertCoalescingExitAndReplacement(t *testing.T) {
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
