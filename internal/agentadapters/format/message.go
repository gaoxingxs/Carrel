// Package format shares record primitives without selecting a provider.
package format

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"carrel/internal/agentapi"
)

type Block struct {
	Type, Text, Name, ID, ToolUseID, ToolCallID string
	Input, Arguments, Content                   json.RawMessage
	IsError                                     bool `json:"is_error"`
	Source, Data                                json.RawMessage
	ImageURL                                    json.RawMessage `json:"image_url"`
}

func (b *Block) UnmarshalJSON(data []byte) error {
	type plain Block
	var v struct {
		plain
		ToolUseID string          `json:"tool_use_id"`
		ImageURL  json.RawMessage `json:"image_url"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*b = Block(v.plain)
	b.ToolUseID = v.ToolUseID
	b.ImageURL = v.ImageURL
	return nil
}

func Blocks(raw json.RawMessage) []Block {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []Block{{Type: "text", Text: text}}
	}
	var list []Block
	_ = json.Unmarshal(raw, &list)
	return list
}

func Messages(base agentapi.Message, role string, raw json.RawMessage) []agentapi.Message {
	if role != "user" && role != "assistant" {
		return nil
	}
	var out []agentapi.Message
	for i, b := range Blocks(raw) {
		m := base
		if m.ID != "" {
			m.ID = fmt.Sprintf("%s:%d", m.ID, i)
		}
		switch b.Type {
		case "text", "input_text", "output_text":
			m.Kind, m.Text = "agent", strings.TrimSpace(b.Text)
			if role == "user" {
				m.Kind, m.Text = "user", Person(b.Text)
			}
			if m.Text == "" {
				continue
			}
		case "tool_use", "toolCall":
			m.Kind, m.Tool, m.CallID, m.Text = "tool", b.Name, b.ID, JSON(b.Input)
			if b.Type == "toolCall" {
				m.Text = JSON(b.Arguments)
			}
		case "tool_result":
			m.Kind, m.CallID, m.Text, m.Error = "result", b.ToolUseID, Content(b.Content), b.IsError
		case "image", "input_image":
			m.Kind = "attachment"
			m.Attachment = agentapi.ImageSource{Source: b.Source, Data: b.Data, URL: b.ImageURL}
		default:
			continue
		}
		out = append(out, m)
	}
	return out
}

func Person(s string) string {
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

func Time(raw json.RawMessage) int64 {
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

func JSON(raw json.RawMessage) string {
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

func Content(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var list []Block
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
	var single Block
	if json.Unmarshal(raw, &single) == nil && single.Text != "" {
		return single.Text
	}
	return JSON(raw)
}
func Error(base agentapi.Message, text string) []agentapi.Message {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	base.Kind, base.Text, base.Error = "error", text, true
	return []agentapi.Message{base}
}

// Keep the provider's human-readable message; stack traces and arbitrary
// provider metadata are not chat prose.
func ErrorText(raw json.RawMessage) string {
	if text := RawString(raw); text != "" {
		return text
	}
	var value struct{ Message string }
	if json.Unmarshal(raw, &value) == nil {
		return value.Message
	}
	return ""
}

func Aborted(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "interrupted by user", "operation aborted", "this operation was aborted", "request aborted", "aborted":
		return true
	}
	return false
}
func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

var commandName = regexp.MustCompile(`<command-name>\s*(/?[^<\s]+)\s*</command-name>`)

// Status fields are decoded as raw values next to the message fields, so a
// differently typed metadata field never hides a conversation message.
func RawString(raw json.RawMessage) string {
	var s string
	if len(raw) > 0 && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}
