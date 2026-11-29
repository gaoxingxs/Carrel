package desktop

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"carrel/internal/remote"
)

func TestPhoneExecutionChecksPermissionOnUIThread(t *testing.T) {
	for _, operation := range []string{"input", "paste", "launch", "create", "stop", "resume", "prompt-answer"} {
		t.Run(operation, func(t *testing.T) {
			a, id, conn, tt, _ := keyboardFixture(t, "Codex", "hello")
			a.drainUpdates()
			var allowed atomic.Bool
			allowed.Store(true)
			done := make(chan error, 1)
			go func() {
				if operation == "prompt-answer" {
					done <- (phoneHost{a}).AnswerPromptRun(a.ctx, id, "run", "1", "fp", allowed.Load)
				} else if operation == "create" || operation == "stop" || operation == "resume" {
					_, err := (phoneHost{a}).Operate(a.ctx, remote.Operation{Action: operation, SessionID: id}, allowed.Load)
					done <- err
				} else if operation == "launch" {
					_, err := (phoneHost{a}).LaunchAllowed("missing", "", allowed.Load)
					done <- err
				} else {
					done <- (phoneHost{a}).Input(id, "forbidden", operation == "paste", allowed.Load)
				}
			}()
			// Deliberately hold the main-thread queue until authorization changes.
			for end := time.Now().Add(time.Second); len(a.updates) == 0 && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			if len(a.updates) == 0 {
				t.Fatal("operation did not reach UI queue")
			}
			allowed.Store(false)
			var result error
			finished := false
			waitUI(t, tt, func() bool {
				if finished {
					return true
				}
				select {
				case result = <-done:
					finished = true
					return true
				default:
					return false
				}
			})
			if !errors.Is(result, remote.ErrAccessDenied) {
				t.Fatalf("result = %v", result)
			}
			if got := typedInput(conn); got != "" {
				t.Fatalf("revoked input was written: %q", got)
			}
		})
	}
}

func TestPhoneNotificationAnswerRechecksRunAndQuestion(t *testing.T) {
	a, id, conn, tt, _ := keyboardFixture(t, "Codex", "hello")
	l := a.live[id]
	l.RunID, l.Running = "run", true
	l.Term.Feed([]byte("\x1b[2J\x1b[HDo you want to proceed?\r\n> 1. Yes\r\n  2. No\r\n"))
	pr := remote.ParsePrompt(l.Term.Text())
	if pr == nil {
		t.Fatal("missing prompt fixture")
	}
	for _, tc := range []struct {
		run, fp, key string
		want         bool
	}{
		{"old", pr.FP, "1", false}, {"run", "old-question", "1", false}, {"run", pr.FP, "9", false}, {"run", pr.FP, "1", true},
	} {
		done := make(chan error, 1)
		go func() {
			done <- (phoneHost{a}).AnswerPromptRun(a.ctx, id, tc.run, tc.key, tc.fp, func() bool { return true })
		}()
		waitUI(t, tt, func() bool { return len(done) > 0 })
		if err := <-done; (err == nil) != tc.want {
			t.Fatalf("run=%s fp=%s key=%s: %v", tc.run, tc.fp, tc.key, err)
		}
	}
	if got := typedInput(conn); got != "1" {
		t.Fatalf("stale notification typed: %q", got)
	}
}
