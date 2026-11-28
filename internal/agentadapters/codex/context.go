package codex

import (
	"bytes"
	"encoding/json"

	"carrel/internal/agentapi"
)

// codex reads the small session, turn and token records; response items
// never carry model state, so their payloads are not decoded twice.
func contextRecord(s *agentapi.Context, kind string, payload json.RawMessage) {
	if kind != "session_meta" && kind != "turn_context" && (kind != "event_msg" || !bytes.Contains(payload, []byte(`"token_count"`))) {
		return
	}
	var p struct {
		Type, Model, Effort string
		ReasoningEffort     string `json:"reasoning_effort"`
		ModelProvider       string `json:"model_provider"`
		Info                *struct {
			Window int64 `json:"model_context_window"`
			Last   *struct {
				Input  int64 `json:"input_tokens"`
				Output int64 `json:"output_tokens"`
				Total  int64 `json:"total_tokens"`
			} `json:"last_token_usage"`
		}
	}
	if json.Unmarshal(payload, &p) != nil {
		return
	}
	switch kind {
	case "session_meta":
		s.Provider = p.ModelProvider
	case "turn_context":
		if p.Model != s.Model {
			s.Used, s.Capacity, s.HasUsage = 0, 0, false
		}
		s.Model, s.Effort = p.Model, p.Effort
		if s.Effort == "" {
			s.Effort = p.ReasoningEffort
		}
	case "event_msg":
		if p.Type != "token_count" || p.Info == nil {
			return
		}
		s.Capacity = max(0, p.Info.Window)
		if l := p.Info.Last; l != nil {
			s.Used, s.HasUsage = max(0, l.Total), true
			if s.Used == 0 {
				s.Used = max(0, l.Input) + max(0, l.Output)
			}
		}
	}
}
