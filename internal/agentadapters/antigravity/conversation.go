package antigravity

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"carrel/internal/agentapi"
)

type step struct {
	Index                                       *int64 `json:"step_index"`
	Type, Source, Status, Content, Model, Error string
	At                                          time.Time `json:"created_at"`
	Input                                       int64     `json:"input_tokens"`
	Cache                                       int64     `json:"cache_read_tokens"`
	Tools                                       []struct {
		Name string
		Args json.RawMessage
	} `json:"tool_calls"`
}

func decode(line []byte, context *agentapi.Context, child bool) []agentapi.Message {
	var s step
	if json.Unmarshal(line, &s) != nil || s.Index == nil {
		return nil
	}
	id := fmt.Sprintf("step:%d", *s.Index)
	at := s.At.UnixMilli()
	if s.At.IsZero() {
		at = 0
	}
	message := func(kind, text string) agentapi.Message {
		return agentapi.Message{ID: id, Kind: kind, Text: text, At: at}
	}
	switch s.Type {
	case "USER_INPUT":
		if s.Source != "" && s.Source != "USER_EXPLICIT" {
			return nil
		}
		if text := UserRequest(s.Content); text != "" {
			return []agentapi.Message{message("user", text)}
		}
	case "PLANNER_RESPONSE":
		if context != nil {
			if s.Model != "" {
				context.Model = s.Model
			}
			if s.Input+s.Cache > 0 {
				context.Used, context.HasUsage = s.Input+s.Cache, true
			}
		}
		var out []agentapi.Message
		if strings.TrimSpace(s.Content) != "" {
			out = append(out, message("agent", s.Content))
		}
		for i, t := range s.Tools {
			m := message("tool", string(t.Args))
			m.ID = fmt.Sprintf("%s:tool:%d", id, i)
			m.Tool = t.Name
			// The transcript has no call ID; never guess which GENERIC result
			// belongs to a call (parallel/background tools can interleave).
			out = append(out, m)
		}
		return out
	case "GENERIC":
		text := s.Content
		if s.Error != "" {
			if text != "" {
				text += "\n"
			}
			text += s.Error
		}
		if text != "" {
			m := message("result", text)
			m.Error = s.Status == "ERROR"
			return []agentapi.Message{m}
		}
	}
	return nil
}

func receipt(line []byte, want string) bool {
	for _, m := range decode(line, nil, false) {
		if m.Kind == "user" && strings.Join(strings.Fields(m.Text), " ") == want {
			return true
		}
	}
	return false
}

func activity(line []byte) agentapi.ActivityObservation {
	var s step
	if json.Unmarshal(line, &s) != nil {
		return agentapi.ActivityObservation{Skip: true}
	}
	o := agentapi.ActivityObservation{}
	if !s.At.IsZero() {
		o.At = s.At.UnixMilli()
	}
	switch s.Type {
	case "USER_INPUT", "PLANNER_RESPONSE":
		// DONE is a step boundary, not necessarily the end of the turn.
	case "GENERIC":
		o.Handled = true
		switch s.Status {
		case "RUNNING":
			o.State = "running"
		case "DONE":
			o.State = "completed"
		case "ERROR":
			o.State = "failed"
		}
	default:
		o.Skip = true
	}
	return o
}
