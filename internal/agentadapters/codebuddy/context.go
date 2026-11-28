package codebuddy

import (
	"bytes"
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

func contextRecord(s *agentapi.Context, model, raw, message json.RawMessage) {
	if m := format.RawString(model); m != "" {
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
