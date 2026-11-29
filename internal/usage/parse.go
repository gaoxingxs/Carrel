package usage

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

type parser agentapi.UsageState
type counters = agentapi.Counters

func hash(s string) string { return format.Hash(s) }
func (p *parser) line(data []byte, offset int64) (*Event, error) {
	a := agentregistry.Get(p.Agent)
	if a == nil || a.Usage == nil || a.Usage.Decode == nil {
		return nil, nil
	}
	return a.Usage.Decode((*agentapi.UsageState)(p), data, offset)
}
func merge(a, b Event) Event {
	if a.Key == "" {
		return b
	}
	a.Sources |= b.Sources
	if a.DisplayModel == "" {
		a.DisplayModel = b.DisplayModel
	}
	a.TTFT = max(a.TTFT, b.TTFT)
	a.Streaming = max(a.Streaming, b.Streaming)
	a.Tokens = Tokens{Input: max(a.Tokens.Input, b.Tokens.Input), Output: max(a.Tokens.Output, b.Tokens.Output), CacheRead: max(a.Tokens.CacheRead, b.Tokens.CacheRead), CacheWrite: max(a.Tokens.CacheWrite, b.Tokens.CacheWrite), Reasoning: max(a.Tokens.Reasoning, b.Tokens.Reasoning)}
	if b.HasCost {
		a.HasCost = true
		a.Cost = max(a.Cost, b.Cost)
	}
	if b.Model != "Unknown" {
		a.Model = b.Model
	}
	if a.Cwd == "" {
		a.Cwd = b.Cwd
	}
	if b.Time.Before(a.Time) {
		a.Time = b.Time
	}
	return a
}
