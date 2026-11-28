package codebuddy

import (
	"encoding/json"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func decode(line []byte, status *agentapi.Context, child bool) []agentapi.Message {
	var r format.Record
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !child || r.IsMeta || r.ProviderData.SkipRun && !(r.Type == "message" && r.Role == "assistant" && format.ErrorText(r.ProviderData.Error) != "") {
		return nil
	}
	if r.CallID == "" {
		r.CallID = r.CallIDCamel
	}
	if status != nil {
		contextRecord(status, r.ProviderData.Model, r.ProviderData.RawUsage, r.Message)
	}
	base := r.Base()

	switch r.Type {
	case "message":
		if r.Role == "assistant" && format.ErrorText(r.ProviderData.Error) != "" {
			text := format.Content(r.Content)
			if text == "" || text == "[]" || text == "null" {
				text = format.ErrorText(r.ProviderData.Error)
			}
			if !format.Aborted(text) {
				return format.Error(base, text)
			}
		}
		if r.ProviderData.SkipRun {
			return nil
		}
		return format.Messages(base, r.Role, r.Content)
	case "function_call":
		base.Kind, base.Tool, base.Text = "tool", r.Name, format.JSON(r.Arguments)
		base.CallID = r.CallID
		if base.CallID == "" {
			base.CallID = r.ID
		}
	case "function_call_result", "function_call_output":
		base.Kind, base.Tool, base.Text = "result", r.Name, format.Content(r.Output)
		base.CallID = r.CallID
		if base.CallID == "" {
			base.CallID = r.ID
		}
	default:
		return nil
	}
	return []agentapi.Message{base}
}
