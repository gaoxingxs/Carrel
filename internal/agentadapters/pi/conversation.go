package pi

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
	if status != nil {
		piChange(status, r.Type, r.ModelID, r.Provider, r.ThinkingLevel)
	}
	base := r.Base()

	if r.Type != "message" {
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
	}
	if role == "toolResult" {
		base.Kind, base.CallID, base.Tool = "result", m.ToolCallID, m.ToolName
		base.Text, base.Error = format.Content(m.Content), m.IsError
		return []agentapi.Message{base}
	}

	messages := format.Messages(base, role, m.Content)
	if role == "assistant" && m.StopReason == "error" && strings.TrimSpace(m.ErrorMessage) != "" {
		diagnostic := base
		if diagnostic.ID != "" {
			diagnostic.ID += ":error"
		}
		messages = append(messages, format.Error(diagnostic, m.ErrorMessage)...)
	}
	return messages
}
