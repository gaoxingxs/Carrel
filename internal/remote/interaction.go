package remote

import (
	"context"
	"time"
)

const CapabilityChatStream = "chat-stream/1"
const CapabilityQuestions = "questions/1"

// QuestionAnswer is intent, never an arbitrary byte sequence. The host checks
// every choice/navigation against the observed question before staged input.
type QuestionAnswer struct {
	Choice   int      `json:"choice"`
	Checks   []bool   `json:"checks,omitempty"`
	Text     string   `json:"text,omitempty"`
	Notes    bool     `json:"notes,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	Navigate string   `json:"navigate,omitempty"`
}

type QuestionHost interface {
	Question(context.Context, string, string) (*Question, error)
	AnswerQuestion(context.Context, string, string, string, QuestionAnswer, func() bool) error
}

func (p *peer) interaction(host Host, r request) {
	h, ok := host.(QuestionHost)
	if !ok || !p.supports(CapabilityQuestions) || r.Token == "" || len(r.Token) > 128 {
		return
	}
	if r.Epoch != p.epoch || r.HostID != HostIdentity(p.s.key.Public) {
		p.deliver(p.ctx, map[string]string{"t": "question-result", "id": r.ID, "runId": r.RunID, "token": r.Token, "error": "stale_target"})
		return
	}
	if r.T == "question" {
		q, err := h.Question(p.ctx, r.ID, r.RunID)
		msg := map[string]any{"t": "question", "id": r.ID, "runId": r.RunID, "token": r.Token, "question": q}
		if err != nil {
			msg["error"] = err.Error()
		}
		p.deliver(p.ctx, msg)
		return
	}
	reply := func(err string) {
		p.deliver(p.ctx, map[string]string{"t": "question-result", "id": r.ID, "runId": r.RunID, "token": r.Token, "error": err})
	}
	if r.Answer == nil || r.QuestionState == "" || len(r.QuestionState) > 128 || !p.answers() || !p.visible.Load() {
		reply("cannot_answer")
		return
	}
	// A peer cannot spawn unbounded staged input workers. The host also
	// serializes per process across different viewers and local input.
	if !p.questionBusy.CompareAndSwap(false, true) {
		reply("question_busy")
		return
	}
	go func() {
		defer p.questionBusy.Store(false)
		ctx, cancel := context.WithTimeout(p.ctx, 2*time.Minute)
		defer cancel()
		allowed := func() bool { return ctx.Err() == nil && p.answers() && p.visible.Load() }
		err := h.AnswerQuestion(ctx, r.ID, r.RunID, r.QuestionState, *r.Answer, allowed)
		message := ""
		if err != nil {
			message = err.Error()
		}
		reply(message)
	}()
}
