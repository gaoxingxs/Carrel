package pi

import (
	"encoding/json"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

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

func rawUsage(raw json.RawMessage) *chatUsage {
	var u *chatUsage
	if len(raw) == 0 || json.Unmarshal(raw, &u) != nil {
		return nil
	}
	return u
}

// assistant applies a main-thread Claude Code or Pi reply. Claude writes
// API failures as "<synthetic>" replies with zero usage; they are not a model.
func assistant(s *agentapi.Context, model, provider, usage json.RawMessage) {
	m := format.RawString(model)
	if m == "" || m == "<synthetic>" {
		return
	}
	s.Model = m
	if p := format.RawString(provider); p != "" {
		s.Provider = p
	}
	u := rawUsage(usage)
	if u == nil {
		return
	}
	s.HasUsage = true
	s.Used = max(0, u.Input) + max(0, u.Output) + max(0, u.Read) + max(0, u.Write)
	{
		s.Used = max(0, u.PiInput) + max(0, u.PiOutput) + max(0, u.PiRead) + max(0, u.PiWrite)
	}
}

func piChange(s *agentapi.Context, kind string, model, provider, thinking json.RawMessage) {
	switch kind {
	case "model_change":
		s.Model, s.Provider = format.RawString(model), format.RawString(provider)
		s.Used, s.Capacity, s.HasUsage = 0, 0, false
	case "thinking_level_change":
		s.Effort = format.RawString(thinking)
	}
}
