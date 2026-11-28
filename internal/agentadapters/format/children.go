package format

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"carrel/internal/agentapi"
)

func FirstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func ChildState(raw string) string {
	switch strings.ToLower(raw) {
	case "running", "in_progress", "async_launched", "pending_init", "pending":
		return "running"
	case "completed", "done", "success":
		return "completed"
	case "failed", "errored", "error":
		return "failed"
	case "shutdown", "interrupted", "cancelled", "canceled", "aborted":
		return "stopped"
	}
	return ""
}
func NativeToolName(tool string) string {
	tool = strings.ToLower(tool)
	if i := strings.LastIndexByte(tool, '.'); i >= 0 {
		tool = tool[i+1:]
	}
	return tool
}
func XMLField(text, field string) string {
	_, after, ok := strings.Cut(text, "<"+field+">")
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(after, "</"+field+">")
	return strings.TrimSpace(value)
}
func NativeAgentTool(tool string) bool {
	if strings.HasPrefix(strings.ToLower(tool), "mcp__") {
		return false
	}
	switch NativeToolName(tool) {
	case "agent", "task", "subagent", "spawn_agent":
		return true
	}
	return false
}
func TargetLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			s = line
			break
		}
	}
	return Cut(strings.Join(strings.Fields(s), " "), 200)
}
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}

type ChildRecord struct {
	Type            string
	IsSidechain     bool
	ParentToolUseID string
	ToolUseResult   struct {
		AgentID, Description, Status string
		IsAsync                      bool
	}
	Data         struct{ Type, AgentID string }
	Payload      json.RawMessage
	CallID       string `json:"callId"`
	ProviderData struct {
		ToolResult struct {
			ReplPresentation struct {
				Calls []struct {
					SubAgent struct {
						SessionID  string
						Descriptor struct {
							Role, Description, Status string
							CreatedAt                 int64
						}
					}
				}
			}
		}
	}
	Message struct {
		Role, ToolName, ToolCallID string
		Content                    json.RawMessage
		Details                    struct{ Results []PiChild }
	}
}
type PiChild struct {
	Agent, Task, Status, StopReason string
	ExitCode                        *int
	Messages                        json.RawMessage
}

func ChildHeader(b []byte) (agentapi.Child, bool) {
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		var r struct {
			Timestamp    json.RawMessage
			ProviderData struct{ Agent string }
			Message      struct{ Content json.RawMessage }
			Content      json.RawMessage
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		text := FirstText(MessageText(r.Message.Content), MessageText(r.Content))
		return agentapi.Child{Name: r.ProviderData.Agent, Task: TargetLine(text), At: Time(r.Timestamp)}, true
	}
	return agentapi.Child{}, false
}
func ChildDirectory(path string) string {
	if strings.HasPrefix(filepath.Base(path), "agent-") {
		return ""
	}
	return filepath.Join(strings.TrimSuffix(path, filepath.Ext(path)), "subagents")
}
func ResolveSibling(ctx context.Context, path string, child agentapi.Child) (string, error) {
	return filepath.Join(strings.TrimSuffix(path, filepath.Ext(path)), "subagents", "agent-"+child.ID+".jsonl"), nil
}
