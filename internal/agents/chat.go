package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ChatMessage keeps the source's full text and tool identity. The compact
// phone Entry remains a separate projection; display limits never change this.
type ChatMessage struct {
	ID, ParentID, Kind, Text, Tool, CallID string
	At                                     int64
	Error                                  bool
}

type chatBlock struct {
	Type, Text, Name, ID, ToolUseID, ToolCallID string
	Input, Arguments, Content                   json.RawMessage
	IsError                                     bool `json:"is_error"`
}

func (b *chatBlock) UnmarshalJSON(data []byte) error {
	type plain chatBlock
	var v struct {
		plain
		ToolUseID string `json:"tool_use_id"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*b = chatBlock(v.plain)
	b.ToolUseID = v.ToolUseID
	return nil
}

func chatBlocks(raw json.RawMessage) []chatBlock {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []chatBlock{{Type: "text", Text: text}}
	}
	var list []chatBlock
	_ = json.Unmarshal(raw, &list)
	return list
}

// ChatLine decodes a durable record, not terminal output. Unknown metadata
// stays out of the conversation; unsupported providers keep their terminal.
func ChatLine(agent string, line []byte) []ChatMessage {
	return chatLine(agent, line, nil)
}

// chatLine also updates status from the same decode when status is non-nil.
// Subagent, meta and skipped records do not describe the main session.
func chatLine(agent string, line []byte, status *ChatStatus) []ChatMessage {
	var r struct {
		Type, ID, UUID, ParentID, ParentUUID, Role, Name    string
		CallID                                              string `json:"call_id"`
		Timestamp                                           json.RawMessage
		IsSidechain, IsMeta                                 bool
		Message, Payload, Content, Arguments, Input, Output json.RawMessage
		ModelID, Provider, ThinkingLevel                    json.RawMessage
		ProviderData                                        struct {
			SkipRun         bool
			Model, RawUsage json.RawMessage
		}
	}
	if json.Unmarshal(line, &r) != nil || r.IsSidechain || r.IsMeta || r.ProviderData.SkipRun {
		return nil
	}
	if status != nil {
		switch agent {
		case "Pi":
			status.piChange(r.Type, r.ModelID, r.Provider, r.ThinkingLevel)
		case "Codex":
			if r.Type != "response_item" {
				status.codex(r.Type, r.Payload)
			}
		case "CodeBuddy Code":
			status.codeBuddy(r.ProviderData.Model, r.ProviderData.RawUsage, r.Message)
		}
	}
	id := r.UUID
	if id == "" {
		id = r.ID
	}
	parent := r.ParentUUID
	if parent == "" {
		parent = r.ParentID
	}
	at := chatTime(r.Timestamp)
	base := ChatMessage{ID: id, ParentID: parent, At: at}
	switch agent {
	case "Claude Code", "Pi":
		if agent == "Claude Code" && r.Type != "user" && r.Type != "assistant" {
			return nil
		}
		if agent == "Pi" && r.Type != "message" {
			return nil
		}
		var m struct {
			Role, ToolCallID, ToolName string
			Content                    json.RawMessage
			Model, Provider, Usage     json.RawMessage
			IsError                    bool
		}
		if json.Unmarshal(r.Message, &m) != nil {
			return nil
		}
		role := m.Role
		if role == "" {
			role = r.Type
		}
		if status != nil && role == "assistant" {
			status.assistant(agent, m.Model, m.Provider, m.Usage)
		}
		if role == "toolResult" {
			base.Kind, base.CallID, base.Tool = "result", m.ToolCallID, m.ToolName
			base.Text, base.Error = chatContent(m.Content), m.IsError
			return []ChatMessage{base}
		}
		return chatMessages(base, role, m.Content)
	case "Codex":
		if r.Type != "response_item" {
			return nil
		}
		var p struct {
			Type, Role, Name                  string
			CallID                            string `json:"call_id"`
			Content, Arguments, Input, Output json.RawMessage
		}
		if json.Unmarshal(r.Payload, &p) != nil {
			return nil
		}
		switch p.Type {
		case "message":
			return chatMessages(base, p.Role, p.Content)
		case "function_call", "custom_tool_call":
			base.Kind, base.Tool, base.CallID = "tool", p.Name, p.CallID
			base.Text = chatJSON(p.Arguments)
			if p.Type == "custom_tool_call" {
				base.Text = chatJSON(p.Input)
			}
		case "function_call_output", "custom_tool_call_output":
			base.Kind, base.CallID, base.Text = "result", p.CallID, chatJSON(p.Output)
		default:
			return nil
		}
		return []ChatMessage{base}
	case "CodeBuddy Code":
		switch r.Type {
		case "message":
			return chatMessages(base, r.Role, r.Content)
		case "function_call":
			base.Kind, base.Tool, base.Text = "tool", r.Name, chatJSON(r.Arguments)
			base.CallID = r.CallID
			if base.CallID == "" {
				base.CallID = r.ID
			}
		case "function_call_result", "function_call_output":
			base.Kind, base.Tool, base.Text = "result", r.Name, chatContent(r.Output)
			base.CallID = r.CallID
			if base.CallID == "" {
				base.CallID = r.ID
			}
		default:
			return nil
		}
		return []ChatMessage{base}
	}
	return nil
}

func chatMessages(base ChatMessage, role string, raw json.RawMessage) []ChatMessage {
	if role != "user" && role != "assistant" {
		return nil
	}
	var out []ChatMessage
	for i, b := range chatBlocks(raw) {
		m := base
		if m.ID != "" {
			m.ID = fmt.Sprintf("%s:%d", m.ID, i)
		}
		switch b.Type {
		case "text", "input_text", "output_text":
			m.Kind, m.Text = "agent", strings.TrimSpace(b.Text)
			if role == "user" {
				m.Kind, m.Text = "user", chatPerson(b.Text)
			}
			if m.Text == "" {
				continue
			}
		case "tool_use", "toolCall":
			m.Kind, m.Tool, m.CallID, m.Text = "tool", b.Name, b.ID, chatJSON(b.Input)
			if b.Type == "toolCall" {
				m.Text = chatJSON(b.Arguments)
			}
		case "tool_result":
			m.Kind, m.CallID, m.Text, m.Error = "result", b.ToolUseID, chatContent(b.Content), b.IsError
		case "image", "input_image":
			m.Kind = "attachment"
		default:
			continue
		}
		out = append(out, m)
	}
	return out
}

func chatPerson(s string) string {
	s = strings.TrimSpace(s)
	if m := commandName.FindStringSubmatch(s); m != nil {
		return "/" + strings.TrimPrefix(m[1], "/")
	}
	for _, prefix := range []string{"# AGENTS.md instructions", "<environment_context>", "<permissions instructions>", "<system-reminder>", "<task-notification>", "<local-command-", "<user_instructions>"} {
		if strings.HasPrefix(s, prefix) {
			return ""
		}
	}
	return s
}

func chatTime(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var t time.Time
	if json.Unmarshal(raw, &t) == nil {
		return millis(t)
	}
	return 0
}

func chatJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") == nil {
		return b.String()
	}
	return string(raw)
}

func chatContent(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var list []chatBlock
	if json.Unmarshal(raw, &list) == nil {
		var parts []string
		for _, b := range list {
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	var single chatBlock
	if json.Unmarshal(raw, &single) == nil && single.Text != "" {
		return single.Text
	}
	return chatJSON(raw)
}
