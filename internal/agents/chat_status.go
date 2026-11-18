package agents

import (
	"bytes"
	"encoding/json"
)

// ChatStatus is the latest session state, not cumulative billable usage.
// A zero capacity means the transcript did not report a context limit.
type ChatStatus struct {
	Model, Provider, Effort string
	Used, Capacity          int64
	HasUsage                bool
}

type chatUsage struct {
	Input    int64 `json:"input_tokens"`
	Output   int64 `json:"output_tokens"`
	Read     int64 `json:"cache_read_input_tokens"`
	Write    int64 `json:"cache_creation_input_tokens"`
	PiInput  int64 `json:"input"`
	PiOutput int64 `json:"output"`
	PiRead   int64 `json:"cacheRead"`
	PiWrite  int64 `json:"cacheWrite"`
	Prompt   int64 `json:"prompt_tokens"`
	Complete int64 `json:"completion_tokens"`
}

// Status fields are decoded as raw values next to the message fields, so a
// differently typed metadata field never hides a conversation message.
func rawString(raw json.RawMessage) string {
	var s string
	if len(raw) > 0 && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func rawUsage(raw json.RawMessage) *chatUsage {
	var u *chatUsage
	if len(raw) == 0 || json.Unmarshal(raw, &u) != nil {
		return nil
	}
	return u
}

// assistant applies a main-thread Claude Code or Pi reply. Claude writes
// API failures as "<synthetic>" replies with zero usage; they are not a model.
func (s *ChatStatus) assistant(agent string, model, provider, usage json.RawMessage) {
	m := rawString(model)
	if m == "" || m == "<synthetic>" {
		return
	}
	s.Model = m
	if p := rawString(provider); p != "" {
		s.Provider = p
	}
	u := rawUsage(usage)
	if u == nil {
		return
	}
	s.HasUsage = true
	s.Used = max(0, u.Input) + max(0, u.Output) + max(0, u.Read) + max(0, u.Write)
	if agent == "Pi" {
		s.Used = max(0, u.PiInput) + max(0, u.PiOutput) + max(0, u.PiRead) + max(0, u.PiWrite)
	}
}

func (s *ChatStatus) piChange(kind string, model, provider, thinking json.RawMessage) {
	switch kind {
	case "model_change":
		s.Model, s.Provider = rawString(model), rawString(provider)
		s.Used, s.Capacity, s.HasUsage = 0, 0, false
	case "thinking_level_change":
		s.Effort = rawString(thinking)
	}
}

// codex reads the small session, turn and token records; response items
// never carry model state, so their payloads are not decoded twice.
func (s *ChatStatus) codex(kind string, payload json.RawMessage) {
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

func (s *ChatStatus) codeBuddy(model, raw, message json.RawMessage) {
	if m := rawString(model); m != "" {
		s.Model = m
	}
	if u := rawUsage(raw); u != nil {
		s.Used, s.HasUsage = max(0, u.Prompt)+max(0, u.Complete), true
		return
	}
	if len(message) == 0 || !bytes.Contains(message, []byte(`"usage"`)) {
		return
	}
	var m struct{ Usage json.RawMessage }
	if json.Unmarshal(message, &m) == nil {
		if u := rawUsage(m.Usage); u != nil {
			s.Used, s.HasUsage = max(0, u.Input)+max(0, u.Output), true
		}
	}
}
