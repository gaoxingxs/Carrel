package agentapi

import (
	"errors"
	"time"
)

var ErrMissingTime = errors.New("usage record has no valid timestamp")

// Tokens are disjoint buckets. Reasoning is a subset of Output, not an extra
// bucket. Providers with inclusive input Counters are normalized by the parser.
type Tokens struct {
	Input, Output, CacheRead, CacheWrite, Reasoning int64
}

func (t Tokens) Total() int64  { return t.Input + t.Output + t.CacheRead + t.CacheWrite }
func (t Tokens) Prompt() int64 { return t.Input + t.CacheRead + t.CacheWrite }
func (t Tokens) Add(v Tokens) Tokens {
	return Tokens{Input: t.Input + v.Input, Output: t.Output + v.Output, CacheRead: t.CacheRead + v.CacheRead, CacheWrite: t.CacheWrite + v.CacheWrite, Reasoning: t.Reasoning + v.Reasoning}
}
func (t Tokens) Sub(v Tokens) Tokens {
	return Tokens{Input: max(0, t.Input-v.Input), Output: max(0, t.Output-v.Output), CacheRead: max(0, t.CacheRead-v.CacheRead), CacheWrite: max(0, t.CacheWrite-v.CacheWrite), Reasoning: max(0, t.Reasoning-v.Reasoning)}
}

type UsageEvent struct {
	Key, Agent, Session, Cwd, Model string
	Time                            time.Time
	Tokens                          Tokens
	// Cost is a CLI-reported USD amount, not proof of an account charge.
	Cost    float64
	HasCost bool
	// Sources is a bit set: a request copied between CLI and desktop counts once.
	Sources         UsageSource
	DisplayModel    string
	TTFT, Streaming time.Duration
}

type UsageSource uint8

const (
	UsageSourceCLI UsageSource = 1 << iota
	UsageSourceDesktop
)

type Counters struct {
	Input     int64 `json:"input_tokens"`
	Output    int64 `json:"output_tokens"`
	Cached    int64 `json:"cached_input_tokens"`
	Write     int64 `json:"cache_write_input_tokens"`
	Reasoning int64 `json:"reasoning_output_tokens"`
}

func (u Counters) Tokens() Tokens {
	i, o := max(0, u.Input), max(0, u.Output)
	r := min(i, max(0, u.Cached))
	w := min(i-r, max(0, u.Write))
	return Tokens{Input: i - r - w, Output: o, CacheRead: r, CacheWrite: w, Reasoning: min(o, max(0, u.Reasoning))}
}
func (u Counters) Sub(v Counters) Counters {
	return Counters{Input: max(0, u.Input-v.Input), Output: max(0, u.Output-v.Output), Cached: max(0, u.Cached-v.Cached), Write: max(0, u.Write-v.Write), Reasoning: max(0, u.Reasoning-v.Reasoning)}
}
func (u Counters) Add(v Counters) Counters {
	return Counters{Input: u.Input + v.Input, Output: u.Output + v.Output, Cached: u.Cached + v.Cached, Write: u.Write + v.Write, Reasoning: u.Reasoning + v.Reasoning}
}
