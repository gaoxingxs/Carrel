package remote

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

type phoneLifecycleBrowserHost struct {
	*phoneBrowserHost
	name       string
	entries    []DirectoryEntry
	operations []Operation
}

func (h *phoneLifecycleBrowserHost) Directory(context.Context) ([]DirectoryEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.entries), nil
}
func (h *phoneLifecycleBrowserHost) Conversation(_ context.Context, id string) (ConversationSource, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.entries {
		if e.Kind == "session" && e.ID == id {
			return ConversationSource{Agent: "Pi", Path: h.path, Running: e.State == "running"}, nil
		}
	}
	return ConversationSource{}, errors.New("session_gone")
}
func (h *phoneLifecycleBrowserHost) History(context.Context, string) ([]byte, int, int, error) {
	return []byte("STOPPED HISTORY 中文\r\n"), 80, 24, nil
}
func (h *phoneLifecycleBrowserHost) TerminalTarget(_ context.Context, id, run string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.entries {
		if e.ID == id && e.RunID == run && e.State == "running" {
			return id, nil
		}
	}
	return "", errors.New("stale_session_run")
}
func (h *phoneLifecycleBrowserHost) InputRun(ctx context.Context, id, run, data string, paste bool, allowed func() bool) error {
	if _, err := h.TerminalTarget(ctx, id, run); err != nil {
		return err
	}
	if !allowed() {
		return ErrAccessDenied
	}
	return h.Type(id, []byte(data))
}
func (h *phoneLifecycleBrowserHost) MessageRun(ctx context.Context, id, run, data string, allowed func() bool) error {
	if _, err := h.TerminalTarget(ctx, id, run); err != nil {
		return err
	}
	return h.Message(ctx, id, data, allowed)
}
func (h *phoneLifecycleBrowserHost) StopPreview(_ context.Context, id, run string) ([]RunTarget, error) {
	return []RunTarget{{SessionID: id, RunID: run, Name: h.name + " session"}, {SessionID: "child", RunID: "child", Name: "Dependent child"}, {SessionID: "independent", RunID: "independent", Name: "Independent child", OutliveParent: true}}, nil
}
func (h *phoneLifecycleBrowserHost) Operate(ctx context.Context, op Operation, allowed func() bool) (OperationResult, error) {
	if !allowed() {
		return OperationResult{}, ErrAccessDenied
	}
	h.mu.Lock()
	h.operations = append(h.operations, op)
	n := len(h.operations)
	result := OperationResult{SessionID: op.SessionID}
	switch op.Action {
	case "create":
		result.SessionID = fmt.Sprintf("created-%d", n)
		result.RunID = fmt.Sprintf("run-%d", n)
		h.entries = append(h.entries, DirectoryEntry{Kind: "session", ID: result.SessionID, Project: "p1", Checkout: "checkout", Name: h.name + " created", Agent: "Shell", RunID: result.RunID, State: "running", Terminal: "preview"})
	case "stop", "resume", "restart":
		for i := range h.entries {
			e := &h.entries[i]
			if e.Kind != "session" || e.ID != op.SessionID {
				continue
			}
			if op.Action == "stop" {
				if e.RunID != op.RunID {
					h.mu.Unlock()
					return result, errors.New("stale_session_run")
				}
				e.State, e.RunID, e.Resume, e.Terminal = "stopped", "", "restart", "snapshot"
			} else {
				e.State, e.RunID, e.Resume, e.Terminal = "running", fmt.Sprintf("run-%d", n), "", "preview"
			}
			result.RunID = e.RunID
		}
	}
	h.mu.Unlock()
	select {
	case <-time.After(1500 * time.Millisecond):
	case <-ctx.Done():
		return result, ctx.Err()
	}
	return result, nil
}
