package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"carrel/internal/remote"
)

func (h phoneHost) AnswerPromptRun(ctx context.Context, id, run, key, fp string, allowed func() bool) error {
	deadline := time.Now().Add(4 * time.Second)
	err, ok := onMain(h.a, func() error {
		if ctx.Err() != nil || time.Now().After(deadline) || !allowed() {
			return remote.ErrAccessDenied
		}
		_, l := h.a.deviceTerminal(id, run)
		if l == nil {
			return ended()
		}
		pr := remote.ParsePrompt(l.Term.Text())
		if pr == nil || pr.FP != fp || !slices.ContainsFunc(pr.Options, func(o remote.Option) bool { return o.Key == key }) {
			return errors.New("question_changed")
		}
		l.Term.Send([]byte(key))
		l.lastInput = time.Now()
		return nil
	})
	if !ok {
		return ended()
	}
	return err
}

func (h phoneHost) TerminalTarget(ctx context.Context, id, run string) (string, error) {
	tid, ok := onMain(h.a, func() string {
		if ctx.Err() != nil {
			return ""
		}
		tid, _ := h.a.deviceTerminal(id, run)
		return tid
	})
	if !ok || tid == "" {
		return "", ended()
	}
	return tid, nil
}

func (h phoneHost) InputRun(ctx context.Context, id, run, data string, paste bool, allowed func() bool) error {
	deadline := time.Now().Add(4 * time.Second)
	err, ok := onMain(h.a, func() error {
		if ctx.Err() != nil || time.Now().After(deadline) || !allowed() {
			return remote.ErrAccessDenied
		}
		_, l := h.a.deviceTerminal(id, run)
		if l == nil {
			return ended()
		}
		l.phoneTerminalInput(data, paste)
		return nil
	})
	if !ok {
		return ended()
	}
	return err
}

func (l *liveSession) phoneTerminalInput(data string, paste bool) {
	l.lastInput = time.Now()
	if paste {
		l.Term.Paste(data)
		return
	}
	l.Term.Send([]byte(data))
	if strings.ContainsRune(data, '\r') {
		l.lastSubmit = l.lastInput
	}
}
