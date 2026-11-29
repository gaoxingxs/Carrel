package remote

import (
	"context"
	"errors"
)

const CapabilityTerminalStream = "terminal-stream/1"

// RunTerminalHost resolves a stable record to an immutable terminal instance.
// The returned ID MUST NOT be reused for a different process. Writes recheck
// the stable record, run and permission immediately before delivering input.
type RunTerminalHost interface {
	TerminalTarget(context.Context, string, string) (string, error)
	InputRun(context.Context, string, string, string, bool, func() bool) error
}

type PromptAnswerHost interface {
	AnswerPromptRun(context.Context, string, string, string, string, func() bool) error
}

func (p *peer) matchingTerm(r request) bool {
	return !p.supports(CapabilityTerminalStream) || p.terminalEpoch(r) && r.Token != "" && r.Token == p.views.termToken && r.RunID == p.views.termRun && r.ID == p.views.termID
}

func (p *peer) terminalEpoch(r request) bool {
	return r.HostID == HostIdentity(p.s.key.Public) && r.Epoch == p.epoch
}

func (p *peer) deliverTerminal(ctx context.Context, msg map[string]any, subscription []request) bool {
	if len(subscription) != 0 {
		r := subscription[0]
		msg["id"], msg["runId"], msg["token"] = r.ID, r.RunID, r.Token
	}
	return p.deliver(ctx, msg)
}

func (p *peer) followBoundTerm(ctx context.Context, host Host, r request, sizes <-chan terminalSize, inputs <-chan terminalInput) {
	h, ok := host.(RunTerminalHost)
	if !ok {
		return
	}
	id, err := h.TerminalTarget(ctx, r.ID, r.RunID)
	if err == nil && id == "" {
		err = errors.New("stale_session_run")
	}
	if err != nil {
		p.deliverTerminal(ctx, map[string]any{"t": "term", "error": err.Error()}, []request{r})
		return
	}
	p.followTerm(ctx, host, id, sizes, inputs, r)
}
