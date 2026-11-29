package desktop

import (
	"context"
	"errors"
	"slices"
	"time"

	"carrel/internal/hc"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
)

// phoneHost answers what phones ask of the app. Its methods run on the
// server's goroutines: they read the app's state on the window's thread,
// and do what takes time, attaching or reading a terminal, off it.
type phoneHost struct{ a *App }

// onMain runs fn on the window's thread and returns what it returns, if it
// ran in time: not when the app is closing or its thread is held up. The
// result comes over a channel, so fn running late writes nothing shared.
func onMain[T any](a *App, fn func() T) (T, bool) {
	got := make(chan T, 1)
	go a.post(func() { got <- fn() })
	select {
	case v := <-got:
		return v, true
	case <-a.ctx.Done():
	case <-time.After(5 * time.Second):
	}
	var zero T
	return zero, false
}

// liveTerminal is the terminal of a running agent, nil once it ended.
func (a *App) liveTerminal(id string) *liveSession {
	if l := a.live[id]; l != nil && l.Running && !l.History && l.Term != nil {
		return l
	}
	return nil
}

func ended() error { return errors.New(T("This terminal has ended")) }

func (h phoneHost) Seen(id, statusID string) {
	onMain(h.a, func() bool {
		l := h.a.live[id]
		if l == nil || !l.Running || l.History || statusID == "" || statusID != l.Status.phoneID() {
			return false
		}
		h.a.acknowledgeStatus(id)
		return true
	})
}

func (h phoneHost) Transcript(id string) (agent, path string) {
	got, _ := onMain(h.a, func() [2]string {
		if l := h.a.live[id]; l != nil {
			if s := h.a.state.Session(l.SessionID); s != nil {
				return [2]string{s.Agent, s.SourcePath}
			}
		}
		if s := h.a.state.Session(id); s != nil {
			return [2]string{s.Agent, s.SourcePath}
		}
		return [2]string{}
	})
	return got[0], got[1]
}

func (h phoneHost) Type(id string, data []byte) error {
	return h.Input(id, string(data), false, func() bool { return true })
}

func (h phoneHost) Paste(id, text string) error {
	return h.Input(id, text, true, func() bool { return true })
}

func (h phoneHost) Input(id, data string, paste bool, allowed func() bool) error {
	deadline := time.Now().Add(5 * time.Second)
	err, ran := onMain(h.a, func() error {
		if h.a.ctx.Err() != nil || !time.Now().Before(deadline) || !allowed() {
			return remote.ErrAccessDenied
		}
		if l := h.a.liveTerminal(id); l != nil {
			if paste {
				l.Term.Paste(data)
			} else {
				l.Term.Send([]byte(data))
			}
			l.lastInput = time.Now()
			return nil
		}
		return ended()
	})
	if !ran {
		return ended()
	}
	return err
}

func (h phoneHost) Watch(id string) (remote.Watcher, error) {
	type found struct {
		ok      bool
		client  *hc.Client
		address string
	}
	f, _ := onMain(h.a, func() found {
		l := h.a.liveTerminal(id)
		if l == nil {
			return found{}
		}
		if l.Conn != nil && !l.Lost {
			return found{true, h.a.core, l.Address}
		}
		return found{ok: true}
	})
	switch {
	case !f.ok:
		return nil, ended()
	case f.client == nil:
		return nil, nil // a terminal of this app: read its Screen
	}
	ctx, cancel := context.WithTimeout(h.a.ctx, 10*time.Second)
	defer cancel()
	t, err := f.client.Get(ctx, f.address)
	if err != nil {
		return nil, err
	}
	s, err := f.client.Watch(ctx, f.address, max(1, t.Cols), max(1, t.Rows), 500)
	if err != nil {
		return nil, err
	}
	return &coreWatcher{s: s, cols: t.Cols, rows: t.Rows}, nil
}

// Screen reads the terminal's text off the window's thread: the terminal
// guards it itself.
func (h phoneHost) Screen(id string) (string, error) {
	term, _ := onMain(h.a, func() *terminal.Terminal {
		if l := h.a.liveTerminal(id); l != nil {
			return l.Term
		}
		return nil
	})
	if term == nil {
		return "", ended()
	}
	return term.Text(), nil
}

// coreWatcher is a herdr-core terminal watched for a phone.
type coreWatcher struct {
	s          *hc.Stream
	cols, rows int
}

func (w *coreWatcher) Size() (int, int) { return w.cols, w.rows }

func (w *coreWatcher) Next() ([]byte, int, int, error) {
	data, size, err := w.s.Next()
	if size != nil {
		return nil, size.Cols, size.Rows, err
	}
	return data, 0, 0, err
}

func (w *coreWatcher) Close() error { return w.s.Close() }

// Launch starts a shell, or an agent, in a new terminal of a project, as
// the desktop's + does, without changing what the desktop shows.
func (h phoneHost) Launch(project, agent string) (string, error) {
	return h.LaunchAllowed(project, agent, func() bool { return true })
}

func (h phoneHost) LaunchAllowed(project, agent string, allowed func() bool) (string, error) {
	type started struct {
		id  string
		err error
	}
	deadline := time.Now().Add(5 * time.Second)
	got, ok := onMain(h.a, func() started {
		a := h.a
		if a.ctx.Err() != nil || !time.Now().Before(deadline) || !allowed() {
			return started{err: remote.ErrAccessDenied}
		}
		p := a.state.Project(project)
		if p == nil {
			return started{err: errors.New(T("This project is gone"))}
		}
		if agent != "" && !slices.Contains(a.phoneLaunchable(), agent) {
			return started{err: errors.New(Tf("%s is not installed", agent))}
		}
		var s workspace.Session
		var err error
		if agent == "" {
			s, err = a.spawnShell(*p)
		} else {
			s, err = a.spawnAgent(*p, agent, "", "", "")
		}
		if err != nil {
			return started{err: err}
		}
		a.syncPhone()
		return started{id: s.ID}
	})
	if !ok {
		return "", errors.New(T("Carrel is busy. Try again."))
	}
	return got.id, got.err
}
