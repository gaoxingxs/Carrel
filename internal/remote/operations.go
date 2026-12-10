package remote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

const CapabilityOperations = "operations/1"

// RunTarget identifies a process in a stop preview. Descendants are informative:
// confirmation authorizes the host's lifecycle rules at execution time, including
// children created after preview. The parent runID still must match.
type RunTarget struct {
	SessionID     string `json:"sessionId"`
	RunID         string `json:"runId"`
	Name          string `json:"name"`
	OutliveParent bool   `json:"outliveParent,omitempty"`
}

type Operation struct {
	Action    string      `json:"action"`
	SessionID string      `json:"sessionId,omitempty"`
	RunID     string      `json:"runId,omitempty"`
	Project   string      `json:"project,omitempty"`
	Checkout  string      `json:"checkout,omitempty"`
	Agent     string      `json:"agent,omitempty"`
	Prompt    string      `json:"prompt,omitempty"`
	Scope     []RunTarget `json:"scope,omitempty"`
}

func (o Operation) Digest() string {
	data, _ := json.Marshal(o)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type OperationResult struct {
	SessionID string `json:"sessionId,omitempty"`
	RunID     string `json:"runId,omitempty"`
}

// ErrOutcomeUnknown means a process action may have happened but its final
// state could not be confirmed. Clients must query, never replay, this action.
var ErrOutcomeUnknown = errors.New("operation_outcome_unknown")

type OperationHost interface {
	StopPreview(context.Context, string, string) ([]RunTarget, error)
	Operate(context.Context, Operation, func() bool) (OperationResult, error)
}

type OperationReceipt struct {
	T         string `json:"t"`
	HostID    string `json:"hostId"`
	Epoch     string `json:"serverEpoch"`
	Sequence  uint64 `json:"sequence"`
	HighWater uint64 `json:"highWater"`
	Digest    string `json:"digest,omitempty"`
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
	OperationResult
}

type operationKey struct {
	device   string
	sequence uint64
}
type operationRecord struct {
	receipt OperationReceipt
	at      time.Time
}

func (s *Server) operatorLocked(device, epoch string) bool {
	if s.srv == nil || epoch == "" || epoch != s.epoch {
		return false
	}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == device })
	return i >= 0 && CanOperate(s.devices[i].Role)
}

func (p *peer) operation(r request, host Host) {
	if !p.supports(CapabilityOperations) {
		return
	}
	h, ok := host.(OperationHost)
	if !ok {
		return
	}
	s := p.s
	s.mu.Lock()
	reply := OperationReceipt{T: "operation", HostID: HostIdentity(s.key.Public), Epoch: p.epoch, Sequence: r.Sequence, HighWater: s.operationWater[p.device], State: "failed"}
	finish := func(state, message string) {
		reply.State, reply.Error = state, message
		s.mu.Unlock()
		p.deliver(p.ctx, reply)
	}
	if r.HostID != reply.HostID || r.Epoch != p.epoch || s.epoch != p.epoch {
		if r.T == "receipt" {
			finish("unknown", "server_epoch_changed")
		} else {
			finish("failed", "server_epoch_changed")
		}
		return
	}
	if r.T == "receipt" && r.Sequence == 0 {
		finish("watermark", "")
		return
	}
	key := operationKey{p.device, r.Sequence}
	if old := s.operations[key]; old != nil {
		reply = old.receipt
		reply.HighWater = s.operationWater[p.device]
		if r.T == "operate" && (r.Operation == nil || r.Operation.Digest() != reply.Digest || r.Digest != reply.Digest) {
			finish("failed", "sequence_conflict")
			return
		}
		s.mu.Unlock()
		p.deliver(p.ctx, reply)
		return
	}
	if r.T == "receipt" {
		finish("unknown", "")
		return
	}
	if !s.operatorLocked(p.device, p.epoch) || p.ctx.Err() != nil {
		finish("failed", "access_denied")
		return
	}
	if r.Sequence == 0 || r.Sequence > 1<<53-1 || r.Operation == nil || len(r.Operation.Scope) > 256 || r.Operation.Digest() != r.Digest {
		finish("failed", "invalid_operation")
		return
	}
	if r.Sequence <= s.operationWater[p.device] {
		finish("unknown", "sequence_expired")
		return
	}
	if !slices.Contains([]string{"create", "stop", "resume", "restart"}, r.Operation.Action) {
		finish("failed", "unsupported_action")
		return
	}
	// Receipt and high-water reservation are atomic across all connections
	// sharing a client key. High-water survives receipt eviction.
	if len(s.operations) >= 256 {
		var oldest operationKey
		var at time.Time
		for k, v := range s.operations {
			if v.receipt.State == "accepted" || v.receipt.State == "executing" {
				continue
			}
			if at.IsZero() || v.at.Before(at) {
				oldest, at = k, v.at
			}
		}
		if at.IsZero() {
			finish("failed", "operation_capacity")
			return
		}
		delete(s.operations, oldest)
	}
	reply.State, reply.Digest, reply.HighWater = "accepted", r.Digest, r.Sequence
	record := &operationRecord{receipt: reply, at: time.Now()}
	s.operations[key] = record
	s.operationWater[p.device] = r.Sequence
	ctx := s.operationCtx
	s.mu.Unlock()
	p.deliver(p.ctx, reply)
	op := *r.Operation
	op.Scope = slices.Clone(op.Scope)
	go s.runOperation(ctx, key, record, h, op)
}

func (s *Server) runOperation(parent context.Context, key operationKey, record *operationRecord, h OperationHost, op Operation) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	epoch := record.receipt.Epoch
	allowed := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return ctx.Err() == nil && s.operatorLocked(key.device, epoch)
	}
	set := func(state string, result OperationResult, err error) {
		s.mu.Lock()
		record.receipt.State, record.receipt.OperationResult = state, result
		if err != nil {
			record.receipt.Error = err.Error()
		}
		record.at = time.Now()
		reply := record.receipt
		reply.HighWater = s.operationWater[key.device]
		var peers []*peer
		if s.epoch == epoch {
			for p := range s.peers {
				if p.device == key.device && p.supports(CapabilityOperations) {
					peers = append(peers, p)
				}
			}
		}
		s.mu.Unlock()
		data, _ := json.Marshal(reply)
		for _, p := range peers {
			p.push(data)
		}
	}
	if !allowed() {
		set("failed", OperationResult{}, ErrAccessDenied)
		return
	}
	set("executing", OperationResult{}, nil)
	result, err := h.Operate(ctx, op, allowed)
	state := "succeeded"
	if err != nil {
		state = "failed"
	}
	if errors.Is(err, ErrOutcomeUnknown) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		state = "unknown"
	}
	set(state, result, err)
}

func (p *peer) stopPreview(r request, host Host) {
	if !p.supports(CapabilityOperations) {
		return
	}
	h, ok := host.(OperationHost)
	if !ok {
		return
	}
	msg := map[string]any{"t": "stop-preview", "id": r.ID, "token": r.Token, "hostId": HostIdentity(p.s.key.Public), "serverEpoch": p.epoch, "runId": r.RunID}
	if r.HostID != HostIdentity(p.s.key.Public) || r.Epoch != p.epoch {
		msg["error"] = "server_epoch_changed"
	} else {
		scope, err := h.StopPreview(p.ctx, r.ID, r.RunID)
		if err != nil {
			msg["error"] = err.Error()
		} else {
			msg["scope"] = scope
		}
	}
	p.deliver(p.ctx, msg)
}
