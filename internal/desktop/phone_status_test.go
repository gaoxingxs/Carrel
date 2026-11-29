package desktop

import (
	"testing"
	"time"

	"carrel/internal/workspace"
)

func phoneStatusApp(t *testing.T) (*App, string, *testPhone) {
	t.Helper()
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.agentsFound = map[string]bool{}
	a.alertDelay = 0
	a.alertFn = func(string, string, string) {}
	a.focused = false
	p := workspace.Project{ID: "p", Name: "project", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.terminals = []workspace.Session{{ID: "agent", ProjectID: p.ID, Agent: "Claude Code"}}
	a.live["agent"] = &liveSession{Running: true, Created: time.Now(), Status: agentStatus{State: "working", Since: time.Now()}}
	t.Cleanup(func() { clear(a.live) })
	a.startPhone()
	if !a.phoneRunning() {
		t.Fatal(a.phone.err)
	}
	a.drain()
	code, _ := a.phone.srv.Code()
	phone := pairPhone(t, a.phone.srv.Addr(), a.phone.srv.PublicKey(), code)
	t.Cleanup(func() { _ = phone.ws.CloseNow() })
	if b, err := phone.next(t); err != nil || len(b.Agents) != 1 || b.Agents[0].State != "working" {
		t.Fatalf("initial board: %+v %v", b, err)
	}
	return a, "agent", phone
}

// Use only the native event-loop drain, never a view/frame. This is the
// path that must keep phones current while the desktop window is minimized.
func TestPhoneStatusUpdatesWithoutPaint(t *testing.T) {
	a, id, phone := phoneStatusApp(t)
	for _, state := range []string{"blocked", "done", "working"} {
		a.post(func() { a.setStatus(id, a.live[id], agentStatus{State: state}) })
		a.drain()
		b, err := phone.next(t)
		if err != nil || len(b.Agents) != 1 || b.Agents[0].State != state {
			t.Fatalf("background %s: %+v %v", state, b, err)
		}
	}
	// A batch publishes only its final state. Ended agents disappear too.
	a.post(func() { a.setStatus(id, a.live[id], agentStatus{State: "done"}) })
	a.post(func() { a.live[id].Running = false })
	a.drain()
	if b, err := phone.next(t); err != nil || len(b.Agents) != 0 {
		t.Fatalf("ended: %+v %v", b, err)
	}
}

func awaitPhoneWithoutPaint(t *testing.T, a *App, msgs <-chan map[string]any, typ string) map[string]any {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		a.drain()
		select {
		case m, ok := <-msgs:
			if !ok {
				t.Fatal("phone disconnected")
			}
			if m["t"] == typ {
				return m
			}
		case <-tick.C:
		case <-deadline.C:
			t.Fatalf("no %s without a paint", typ)
		}
	}
}

func TestPhoneAcknowledgesOnlyTheStatusItSaw(t *testing.T) {
	a, id, phone := phoneStatusApp(t)
	msgs := phone.listen()
	phone.say(t, remoteRequest("visible", "", ""))
	phone.say(t, remoteRequest("open", id, ""))
	awaitPhoneWithoutPaint(t, a, msgs, "chat")

	for _, state := range []string{"done", "error", "attention", "blocked"} {
		a.post(func() { a.setStatus(id, a.live[id], agentStatus{State: state, Kind: "permission"}) })
		a.drain()
		board := awaitPhoneWithoutPaint(t, a, msgs, "board")
		agent := board["agents"].([]any)[0].(map[string]any)
		phone.say(t, remoteRequest("seen", id, agent["statusId"].(string)))
		board = awaitPhoneWithoutPaint(t, a, msgs, "board")
		agent = board["agents"].([]any)[0].(map[string]any)
		st := a.live[id].Status
		if state == "attention" {
			if st.State != "" || agent["state"] != nil {
				t.Fatalf("seen bell kept: %+v %v", st, agent)
			}
		} else if !st.Seen || agent["seen"] != true || st.State != state {
			t.Fatalf("seen %s: %+v %v", state, st, agent)
		}
		wantGroup := groupIdle
		if state == "blocked" {
			wantGroup = groupNeedsYou
		}
		if int(agent["group"].(float64)) != wantGroup {
			t.Fatalf("seen %s group: %v", state, agent)
		}
	}

	// Two turns can finish within one millisecond. A delayed acknowledgement
	// of the first must not mark the second seen, even with the same state.
	first := time.Now().Truncate(time.Millisecond)
	a.live[id].Status = agentStatus{State: "done", Since: first}
	oldID := a.live[id].Status.phoneID()
	a.live[id].Status.Since = first.Add(time.Nanosecond)
	phone.say(t, remoteRequest("seen", id, oldID))
	phone.say(t, map[string]string{"t": "ping"})
	awaitPhoneWithoutPaint(t, a, msgs, "pong")
	if a.live[id].Status.Seen {
		t.Fatal("old acknowledgement dismissed the new turn")
	}
	currentID := a.live[id].Status.phoneID()
	phone.say(t, remoteRequest("seen", id, currentID))
	for {
		board := awaitPhoneWithoutPaint(t, a, msgs, "board")
		agent := board["agents"].([]any)[0].(map[string]any)
		if agent["statusId"] == currentID && agent["seen"] == true {
			break
		}
	}
	if !a.live[id].Status.Seen {
		t.Fatal("current acknowledgement was not applied")
	}
}

func remoteRequest(typ, id, statusID string) map[string]any {
	return map[string]any{"t": typ, "id": id, "statusId": statusID, "on": true}
}

func TestDesktopSeenIsPublishedToPhone(t *testing.T) {
	a, id, phone := phoneStatusApp(t)
	a.setStatus(id, a.live[id], agentStatus{State: "done"})
	a.focused = true
	a.state.ActiveSession = id
	a.markSeen()
	a.syncPhone()
	b, err := phone.next(t)
	if err != nil || len(b.Agents) != 1 {
		t.Fatalf("seen board: %+v %v", b, err)
	}
	agent := b.Agents[0]
	if agent.State != "done" || !agent.Seen || agent.Group != groupIdle || agent.StatusID == "" {
		t.Fatalf("seen desktop status lost: %+v", agent)
	}
	if _, shown := a.live[id].Status.color(); shown {
		t.Fatal("desktop kept the seen done mark")
	}
}
