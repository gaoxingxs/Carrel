package remote

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"
)

// ErrSubmissionUnconfirmed means Enter was sent but delivery is ambiguous.
var ErrSubmissionUnconfirmed = errors.New("CLI submission could not be confirmed")

// MessageHost submits a complete message using the agent's input adapter.
// allowed must be checked again immediately before every terminal write.
type MessageHost interface {
	Message(context.Context, string, string, func() bool) error
}

type RunMessageHost interface {
	MessageRun(context.Context, string, string, string, func() bool) error
}

type submission struct {
	id, state, error string
	run              string
	digest           [32]byte
	at               time.Time
}

// Receipt lookup survives a dropped acknowledgement. Reconnects only query:
// an unknown/expired receipt never causes an automatic second submission.
func (p *peer) submit(host Host, r request) {
	if r.Token == "" || len(r.Token) > 128 {
		return
	}
	reply := func(state, err string) {
		p.deliver(p.ctx, map[string]string{"t": "submission", "id": r.ID, "token": r.Token, "state": state, "error": err})
	}
	key := p.device + ":" + r.Token
	s := p.s
	s.mu.Lock()
	if old := s.submissions[key]; old != nil {
		state, msg := old.state, old.error
		if old.id != r.ID || r.T == "submit" && (old.digest != sha256.Sum256([]byte(r.Data)) || old.run != r.RunID) {
			state, msg = "failed", "Submission identifier does not match the message"
		}
		s.mu.Unlock()
		reply(state, msg)
		return
	}
	s.mu.Unlock()
	if r.T == "submission" {
		reply("unknown", "")
		return
	}
	if !p.answers() || !p.visible.Load() {
		reply("failed", "This device cannot send messages now")
		return
	}
	if strings.TrimSpace(r.Data) == "" || len(r.Data) > 64<<10 || strings.ContainsFunc(r.Data, func(r rune) bool { return r < 32 && r != '\n' && r != '\r' && r != '\t' || r == 127 }) {
		reply("failed", "Message is empty, too large, or contains terminal controls")
		return
	}
	h, ok := host.(MessageHost)
	if !ok {
		reply("failed", "Update Carrel to send messages")
		return
	}
	modern := p.supports(CapabilityChatStream)
	bound, boundOK := host.(RunMessageHost)
	if modern && (!boundOK || r.RunID == "" || r.Epoch != p.epoch || r.HostID != HostIdentity(s.key.Public)) {
		reply("failed", "stale_or_unsupported_target")
		return
	}
	s.mu.Lock()
	if s.submissions == nil {
		s.submissions = make(map[string]*submission)
	}
	// Another connection for this device may have accepted the same token.
	// Check before eviction: even a receipt that is oldest must not be replayed.
	if s.submissions[key] != nil {
		s.mu.Unlock()
		p.submit(host, r)
		return
	}
	// Bound retained receipts; never evict work still in flight.
	if len(s.submissions) >= 256 {
		oldest := ""
		for k, v := range s.submissions {
			if v.state != "sending" && (oldest == "" || v.at.Before(s.submissions[oldest].at)) {
				oldest = k
			}
		}
		if oldest != "" {
			delete(s.submissions, oldest)
		}
	}
	if len(s.submissions) >= 256 {
		s.mu.Unlock()
		reply("failed", "Too many pending messages")
		return
	}
	entry := &submission{id: r.ID, run: r.RunID, state: "sending", digest: sha256.Sum256([]byte(r.Data)), at: time.Now()}
	s.submissions[key] = entry
	s.mu.Unlock()
	reply("sending", "")
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 4*time.Minute)
		defer cancel()
		allowed := func() bool { return ctx.Err() == nil && p.visible.Load() && p.answers() }
		var err error
		if modern {
			err = bound.MessageRun(ctx, r.ID, r.RunID, r.Data, allowed)
		} else {
			err = h.Message(ctx, r.ID, r.Data, allowed)
		}
		state, message := "sent", ""
		if errors.Is(err, ErrSubmissionUnconfirmed) {
			state = "unknown"
		} else if err != nil {
			state, message = "failed", err.Error()
		}
		s.mu.Lock()
		entry.state, entry.error, entry.at = state, message, time.Now()
		s.mu.Unlock()
		reply(state, message)
	}()
}
