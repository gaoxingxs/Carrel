package desktop

import (
	"context"
	"errors"
	"time"

	"carrel/internal/agentproc"
	"carrel/internal/remote"
)

// Modern input identifies a stable record and its run. Legacy phone calls
// still use terminal IDs; neither ID is interpreted as a local path.
func (a *App) deviceTerminal(id, run string) (string, *liveSession) {
	tid, l := a.sessionTerminal(id)
	if l == nil {
		tid, l = id, a.liveTerminal(id)
	}
	if l == nil || !l.Running || l.History || l.Lost || l.Term == nil || run == "" || l.RunID != run {
		return "", nil
	}
	return tid, l
}

func (h phoneHost) Question(ctx context.Context, id, run string) (*remote.Question, error) {
	type observed struct {
		l     *liveSession
		gen   int
		input time.Time
	}
	r, ok := onMain(h.a, func() observed {
		if ctx.Err() != nil {
			return observed{}
		}
		_, l := h.a.deviceTerminal(id, run)
		if l == nil {
			return observed{}
		}
		return observed{l, l.gen, l.lastInput}
	})
	if !ok || r.l == nil {
		return nil, ended()
	}
	q := remote.ParseQuestion(r.l.Term.Text())
	valid, ok := onMain(h.a, func() bool {
		_, l := h.a.deviceTerminal(id, run)
		return ctx.Err() == nil && l == r.l && l.gen == r.gen && l.lastInput == r.input
	})
	if !ok || !valid {
		return nil, ended()
	}
	return q, nil
}

func (h phoneHost) AnswerQuestion(ctx context.Context, id, run, state string, answer remote.QuestionAnswer, allowed func() bool) error {
	a := h.a
	type observed struct {
		l   *liveSession
		tid string
		err error
	}
	deadline := time.Now().Add(4 * time.Second)
	r, ok := onMain(a, func() observed {
		if ctx.Err() != nil || !allowed() || time.Now().After(deadline) {
			return observed{err: remote.ErrAccessDenied}
		}
		tid, l := a.deviceTerminal(id, run)
		if l == nil {
			return observed{err: ended()}
		}
		if l.phoneQuestion || l.phoneInput != nil && l.phoneInput.busy || l.answeredQuestion == state {
			return observed{err: errors.New(T("The question changed. Review it before answering."))}
		}
		if v := a.chats[tid]; v != nil && (v.sending || v.paste != nil) {
			return observed{err: errors.New(T("Another message is still in the CLI's input. Submit or clear it in the terminal."))}
		}
		l.phoneQuestion = true
		return observed{l: l, tid: tid}
	})
	if !ok {
		return ended()
	}
	if r.err != nil {
		return r.err
	}
	l := r.l
	defer func() { onMain(a, func() bool { l.phoneQuestion = false; return true }) }()
	// Snapshot mutable identity on the main thread, including an input counter.
	type identity struct {
		gen, root int
		input     time.Time
		detected  agentproc.Agent
	}
	i, ok := onMain(a, func() identity {
		return identity{l.gen, l.ShellPID, l.lastInput, l.Detected}
	})
	if !ok {
		return ended()
	}
	input := i.input
	guard := func() bool {
		_, current := a.deviceTerminal(id, run)
		return ctx.Err() == nil && allowed() && current == l && l.gen == i.gen && l.Detected == i.detected && l.lastInput == input
	}
	alive := func() bool { valid, ran := onMain(a, guard); return ran && valid }
	shown := remote.ParseQuestion(l.Term.Text())
	changed := errors.New(T("The question changed. Review it before answering."))
	if shown == nil || shown.State != state {
		return changed
	}
	if err := validateQuestionAnswer(shown, answer); err != nil {
		return err
	}
	write := func(keys []byte) error {
		by := time.Now().Add(4 * time.Second)
		valid, ran := onMain(a, func() bool {
			if !guard() || time.Now().After(by) {
				return false
			}
			l.Term.Send(keys)
			l.lastInput = time.Now()
			input = l.lastInput
			return true
		})
		if !ran || !valid {
			return remote.ErrAccessDenied
		}
		return nil
	}
	_, finished, err := executeQuestion(ctx, shown, answer, l.Term.Text, func() bool { return i.detected.Name == "" || a.checkChatProcess(i.detected, i.root) }, alive, write)
	if finished {
		onMain(a, func() bool {
			if l.gen == i.gen {
				l.answeredQuestion = state
			}
			return true
		})
	}
	return err
}
