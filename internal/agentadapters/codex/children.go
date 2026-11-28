package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func children() *agentapi.Children {
	return &agentapi.Children{Observe: observeChildren, ControlTool: controlTool, ControlResult: controlResult, HistoryStart: historyStart, Resolve: resolve}
}
func observeChildren(record agentapi.ChildRecord) []agentapi.ChildEvent {
	line := record.Line
	if !(bytes.Contains(line, []byte("collab_"))) {
		return nil
	}
	var r format.ChildRecord
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !strings.HasPrefix(filepath.Base(record.Path), "agent-") {
		return nil
	}
	var out []agentapi.ChildEvent
	emit := func(e agentapi.ChildEvent) { out = append(out, e) }
	if r.Type == "event_msg" {
		observeCollab(r.Payload, emit)
	}
	return out
}
func codexAgentState(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return format.ChildState(name)
	}
	var variants map[string]json.RawMessage
	if json.Unmarshal(raw, &variants) == nil {
		for _, name := range []string{"completed", "errored", "shutdown", "running", "interrupted"} {
			if _, ok := variants[name]; ok {
				return format.ChildState(name)
			}
		}
	}
	return ""
}
func historyStart(line []byte) int64 {
	var r struct {
		Payload struct {
			Start *int64 `json:"subagent_history_start_ordinal"`
		}
	}
	if json.Unmarshal(line, &r) == nil && r.Payload.Start != nil {
		return max(0, *r.Payload.Start)
	}
	return 0
}
func observeCollab(raw json.RawMessage, emit func(agentapi.ChildEvent)) {
	put := func(child agentapi.Child) { emit(agentapi.ChildEvent{Child: child}) }
	var p struct {
		Type             string
		CallID           string `json:"call_id"`
		NewThreadID      string `json:"new_thread_id"`
		ReceiverThreadID string `json:"receiver_thread_id"`
		Nickname         string `json:"new_agent_nickname"`
		Prompt           string
		Status           json.RawMessage
		Statuses         map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	status := codexAgentState
	if p.Type == "collab_agent_spawn_end" && p.NewThreadID != "" {
		put(agentapi.Child{ID: p.NewThreadID, CallID: p.CallID, Name: p.Nickname, Task: format.TargetLine(p.Prompt), State: status(p.Status)})
	}
	if strings.HasPrefix(p.Type, "collab_") {
		for id, value := range p.Statuses {
			emit(agentapi.ChildEvent{Child: agentapi.Child{ID: id, State: status(value)}, ExistingOnly: true})
		}
		emit(agentapi.ChildEvent{Child: agentapi.Child{ID: p.ReceiverThreadID, State: status(p.Status)}, ExistingOnly: true})
	}
}
func resolve(ctx context.Context, rootPath string, child agentapi.Child) (string, error) {
	root := filepath.Dir(rootPath)
	for dir := root; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "sessions" {
			root = dir
			break
		}
	}
	var found string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator)) > 4 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), "-"+child.ID+".jsonl") {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", os.ErrNotExist
	}
	return found, nil
}
func controlTool(tool string) bool {
	if strings.HasPrefix(strings.ToLower(tool), "mcp__") {
		return false
	}
	switch format.NativeToolName(tool) {
	case "wait", "wait_agent", "send_input", "send_message", "resume_agent", "close_agent", "followup_task", "interrupt_agent":
		return true
	}
	return false
}
func controlResult(text string) []agentapi.ChildEvent {
	var r struct{ Status map[string]json.RawMessage }
	var out []agentapi.ChildEvent
	if json.Unmarshal([]byte(text), &r) == nil {
		for id, state := range r.Status {
			out = append(out, agentapi.ChildEvent{Child: agentapi.Child{ID: id, State: codexAgentState(state)}, ExistingOnly: true})
		}
	}
	return out
}
