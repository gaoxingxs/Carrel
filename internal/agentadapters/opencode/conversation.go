package opencode

import (
	"encoding/json"
	"fmt"
	"strings"

	"carrel/internal/agentapi"
)

type part struct {
	Type, Text, CallID, Tool, ID, Name, Mime, Filename, URL string
	Synthetic                                               bool
	State                                                   struct {
		Status  string
		Input   json.RawMessage
		Output  string
		Content []struct{ Type, Text string }
		Error   json.RawMessage
	}
}
type messageData struct {
	Text, ModelID, ProviderID, Finish, Outcome string
	Model                                      struct{ ID, ModelID, ProviderID, Variant string }
	Time                                       struct{ Completed int64 }
	Tokens                                     *struct {
		Input int64
		Cache struct{ Read, Write int64 }
	}
	Content []part
	Error   json.RawMessage
}

func decode(line []byte, context *agentapi.Context, child bool) []agentapi.Message {
	var e envelope
	var d messageData
	if json.Unmarshal(line, &e) != nil || json.Unmarshal(e.Data, &d) != nil {
		return nil
	}
	if context != nil && (e.Role == "assistant" || e.Role == "user") {
		model, provider := d.ModelID, d.ProviderID
		if e.V2 {
			model, provider = d.Model.ID, d.Model.ProviderID
		} else if model == "" {
			model, provider = d.Model.ModelID, d.Model.ProviderID
		}
		if model != "" {
			context.Model = model
			context.Provider = provider
		}
		if d.Model.Variant != "" {
			context.Effort = d.Model.Variant
		}
		if d.Tokens != nil {
			context.Used = d.Tokens.Input + d.Tokens.Cache.Read + d.Tokens.Cache.Write
			context.HasUsage = true
		}
	}
	if e.Role != "user" && e.Role != "assistant" {
		return nil
	}
	kind := "agent"
	if e.Role == "user" {
		kind = "user"
	}
	var out []agentapi.Message
	add := func(suffix, kind, text string) int {
		out = append(out, agentapi.Message{ID: e.ID + ":" + suffix, Kind: kind, Text: text, At: e.At})
		return len(out) - 1
	}
	parts := d.Content
	if !e.V2 {
		for _, raw := range e.Parts {
			var p part
			if json.Unmarshal(raw, &p) == nil {
				parts = append(parts, p)
			}
		}
	} else if e.Role == "user" && d.Text != "" {
		add("text", "user", d.Text)
	}
	for i, p := range parts {
		key := fmt.Sprint(i)
		switch p.Type {
		case "text":
			if !p.Synthetic && p.Text != "" {
				add(key, kind, p.Text)
			}
		case "tool":
			if e.Role != "assistant" {
				continue
			}
			call, name := p.CallID, p.Tool
			if e.V2 {
				call, name = p.ID, p.Name
			}
			n := add(key, "tool", string(p.State.Input))
			out[n].Tool = name
			out[n].CallID = call
			if p.State.Status == "completed" || p.State.Status == "error" || p.State.Status == "failed" || p.State.Status == "succeeded" {
				text := p.State.Output
				for _, c := range p.State.Content {
					if c.Type == "text" {
						if text != "" {
							text += "\n"
						}
						text += c.Text
					}
				}
				failed := p.State.Status == "error" || p.State.Status == "failed"
				if failed && len(p.State.Error) > 0 {
					text = string(p.State.Error)
				}
				n = add(key+":result", "result", text)
				out[n].CallID = call
				out[n].Error = failed
			}
		case "file":
			if strings.HasPrefix(p.Mime, "image/") {
				n := add(key, "attachment", p.Filename)
				out[n].Attachment.URL, _ = json.Marshal(p.URL)
			}
		}
	}
	if len(d.Error) > 0 && string(d.Error) != "null" {
		n := add("error", "error", string(d.Error))
		out[n].Error = true
	}
	return out
}
func activity(line []byte) agentapi.ActivityObservation {
	var e envelope
	var d messageData
	if json.Unmarshal(line, &e) != nil || json.Unmarshal(e.Data, &d) != nil {
		return agentapi.ActivityObservation{Skip: true}
	}
	o := agentapi.ActivityObservation{At: e.At}
	if e.Role == "idle" {
		o.Handled = true
		o.State = "finished"
		if d.Outcome == "failed" {
			o.State = "failed"
		} else if d.Outcome == "interrupted" {
			o.State = "interrupted"
		}
	} else if e.Role != "assistant" && e.Role != "user" {
		o.Skip = true
	} else {
		o.Final = e.Role == "assistant" && d.Time.Completed > 0 && d.Finish != "tool-calls" && d.Finish != ""
	}
	return o
}
