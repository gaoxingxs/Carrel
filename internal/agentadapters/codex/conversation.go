package codex

import (
	"encoding/json"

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
	if status != nil && r.Type != "response_item" {
		contextRecord(status, r.Type, r.Payload)
	}
	base := r.Base()

	if r.Type == "event_msg" {
		var event struct{ Type, Message string }
		if json.Unmarshal(r.Payload, &event) == nil && event.Type == "error" {
			return format.Error(base, event.Message)
		}
		return nil
	}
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
		return format.Messages(base, p.Role, p.Content)
	case "function_call", "custom_tool_call":
		base.Kind, base.Tool, base.CallID = "tool", p.Name, p.CallID
		base.Text = format.JSON(p.Arguments)
		if p.Type == "custom_tool_call" {
			base.Text = format.JSON(p.Input)
		}
	case "function_call_output", "custom_tool_call_output":
		base.Kind, base.CallID, base.Text = "result", p.CallID, format.JSON(p.Output)
	default:
		return nil
	}
	return []agentapi.Message{base}

}
