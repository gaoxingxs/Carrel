package claude

import (
	"encoding/json"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func decode(line []byte, status *agentapi.Context, child bool) []agentapi.Message {
	var r format.Record
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !child || r.IsMeta || r.ProviderData.SkipRun {
		return nil
	}
	if r.CallID == "" {
		r.CallID = r.CallIDCamel
	}

	base := r.Base()

	if r.Type != "user" && r.Type != "assistant" {
		return nil
	}

	var m struct {
		Role, ToolCallID, ToolName string
		Content                    json.RawMessage
		Model, Provider, Usage     json.RawMessage
		IsError                    bool
		StopReason, ErrorMessage   string
	}
	if json.Unmarshal(r.Message, &m) != nil {
		return nil
	}
	role := m.Role
	if role == "" {
		role = r.Type
	}
	if status != nil && role == "assistant" {
		assistant(status, m.Model, m.Provider, m.Usage)
		// Claude Code writes the turn's effort beside each reply.
		if e := format.RawString(r.Effort); e != "" {
			status.Effort = e
		}
	}
	if role == "toolResult" {
		base.Kind, base.CallID, base.Tool = "result", m.ToolCallID, m.ToolName
		base.Text, base.Error = format.Content(m.Content), m.IsError
		return []agentapi.Message{base}
	}
	if role == "assistant" && (r.IsAPIErrorMessage || format.RawString(m.Model) == "<synthetic>") {
		text := format.Content(m.Content)
		if r.IsAPIErrorMessage || strings.HasPrefix(strings.ToLower(text), "api error") {
			return format.Error(base, text)
		}
	}
	return format.Messages(base, role, m.Content)
}
