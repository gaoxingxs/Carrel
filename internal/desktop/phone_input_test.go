package desktop

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPhoneMessageAdapters(t *testing.T) {
	for _, agent := range []string{"Codex", "Claude Code", "Pi", "CodeBuddy Code"} {
		t.Run(agent, func(t *testing.T) {
			a, id, conn, tt, v := keyboardFixture(t, agent, "hello")
			// A desktop paste invalidated by later terminal input must not
			// permanently block the phone from sending a new message.
			l := a.live[id]
			v.paste = &chatPaste{live: l, gen: l.gen, detected: l.Detected, input: l.lastInput.Add(-time.Second)}
			done := make(chan error, 1)
			go func() {
				done <- (phoneHost{a}).Message(context.Background(), id, "first\nsecond", func() bool { return true })
			}()
			var err error
			finished := false
			waitUI(t, tt, func() bool {
				if finished {
					return true
				}
				select {
				case err = <-done:
					finished = true
					return true
				default:
					return false
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			want := chatPayload(agent, "first\nsecond") + "\r"
			waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.String() == want })
			if a.live[id].phoneInput != nil {
				t.Fatal("input ownership leaked")
			}
		})
	}
}

func TestPhoneMessageCancelledPasteCanResume(t *testing.T) {
	a, id, conn, tt, v := keyboardFixture(t, "Claude Code", "hello")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- (phoneHost{a}).Message(ctx, id, "keep the draft", func() bool { return true }) }()
	waitUI(t, tt, func() bool { return a.live[id].phoneInput != nil && a.live[id].phoneInput.paste.marked })
	if a.canChatDeliver(id, v) {
		t.Fatal("desktop can interleave a phone paste")
	}
	cancel()
	finished := false
	var err error
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case err = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if err == nil {
		t.Fatal("cancelled paste submitted")
	}
	conn.mu.Lock()
	got := conn.typed.String()
	conn.mu.Unlock()
	if strings.HasSuffix(got, "\r") {
		t.Fatal("Enter after cancellation", got)
	}
	go func() {
		done <- (phoneHost{a}).Message(context.Background(), id, "keep the draft", func() bool { return true })
	}()
	finished = false
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case err = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := chatPayload("Claude Code", "keep the draft") + "\r"
	waitUI(t, tt, func() bool { conn.mu.Lock(); defer conn.mu.Unlock(); return conn.typed.String() == want })
}

func TestPhoneMessageStopsOnTerminalInput(t *testing.T) {
	a, id, conn, tt, _ := keyboardFixture(t, "Codex", "hello")
	done := make(chan error, 1)
	changed := false
	go func() {
		done <- (phoneHost{a}).Message(context.Background(), id, "pending", func() bool {
			// This guard runs on the UI thread. Simulate a terminal keystroke
			// immediately after paste, before the next Enter check.
			l := a.live[id]
			if l.phoneInput != nil && l.phoneInput.paste.marked && !changed {
				l.lastInput = time.Now()
				changed = true
			}
			return true
		})
	}()
	finished := false
	var err error
	waitUI(t, tt, func() bool {
		if finished {
			return true
		}
		select {
		case err = <-done:
			finished = true
			return true
		default:
			return false
		}
	})
	if err == nil {
		t.Fatal("input takeover still submitted")
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if strings.HasSuffix(conn.typed.String(), "\r") {
		t.Fatal("unsafe Enter")
	}
}

func TestPhoneTerminalDiagnostic(t *testing.T) {
	a, id, conn, tt, _ := keyboardFixture(t, "Codex", "hello")
	l := a.live[id]
	l.Status = agentStatus{State: "working", Since: time.Now()}
	conn.out <- []byte("\x1b[2J\x1b[H■ " + capacityError + "\r\n\r\n› ")
	waitUI(t, tt, func() bool { return strings.Contains(l.Term.Text(), capacityError) })
	a.phone.listen = "127.0.0.1:0"
	a.startPhone()
	defer a.stopPhone()
	if a.phone.err != "" {
		t.Fatal(a.phone.err)
	}
	code, _ := a.phone.srv.Code()
	p := pairPhone(t, a.phone.srv.Addr(), a.phone.srv.PublicKey(), code)
	defer p.ws.CloseNow()
	msgs := p.listen()
	p.say(t, map[string]any{"t": "visible", "on": true})
	p.say(t, map[string]any{"t": "open", "id": id})
	if m := awaitPhone(t, tt, msgs, "diagnostic"); m["text"] != capacityError {
		t.Fatal(m)
	}
	// New input dismisses the old screen even if scrollback still contains it.
	l.lastInput = time.Now()
	if m := awaitPhone(t, tt, msgs, "diagnostic"); m["text"] != "" {
		t.Fatal("stale diagnostic", m)
	}
}
