package usage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

type counters struct {
	Input     int64 `json:"input_tokens"`
	Output    int64 `json:"output_tokens"`
	Cached    int64 `json:"cached_input_tokens"`
	Write     int64 `json:"cache_write_input_tokens"`
	Reasoning int64 `json:"reasoning_output_tokens"`
}

func (u counters) tokens() Tokens {
	i, o := max(0, u.Input), max(0, u.Output)
	r := min(i, max(0, u.Cached))
	w := min(i-r, max(0, u.Write))
	return Tokens{i - r - w, o, r, w, min(o, max(0, u.Reasoning))}
}
func (u counters) sub(v counters) counters {
	return counters{max(0, u.Input-v.Input), max(0, u.Output-v.Output), max(0, u.Cached-v.Cached), max(0, u.Write-v.Write), max(0, u.Reasoning-v.Reasoning)}
}
func (u counters) add(v counters) counters {
	return counters{u.Input + v.Input, u.Output + v.Output, u.Cached + v.Cached, u.Write + v.Write, u.Reasoning + v.Reasoning}
}

type parser struct {
	Agent, Session, Cwd, Model, Turn string
	Previous                         *counters
	Pending                          counters
	PendingRecords                   map[string]counters
	// A fork may copy a prefix. Its original turn IDs and timestamps form
	// stable identities; explicit response IDs are preferred when available.
	InheritedUntil int64
}

type wire struct {
	Type, ID, Cwd, SessionID, RequestID, UUID string
	Timestamp                                 time.Time
	Ordinal                                   int64
	Payload                                   struct {
		Type, ID, Cwd, Model, TurnID, ResponseID, ThreadID string
		HistoryBase                                        struct {
			EndOrdinal int64 `json:"end_ordinal_exclusive"`
		} `json:"history_base"`
		Usage *counters
		Info  *struct {
			Total *counters `json:"total_token_usage"`
			Last  *counters `json:"last_token_usage"`
		}
	} `json:"payload"`
	Message struct {
		ID, Role, Model, StopReason string
		Usage                       *struct {
			Input   int64 `json:"input_tokens"`
			Output  int64 `json:"output_tokens"`
			Read    int64 `json:"cache_read_input_tokens"`
			Write   int64 `json:"cache_creation_input_tokens"`
			Details struct {
				Thinking int64 `json:"thinking_tokens"`
			} `json:"output_tokens_details"`
			PiInput     int64 `json:"input"`
			PiOutput    int64 `json:"output"`
			PiRead      int64 `json:"cacheRead"`
			PiWrite     int64 `json:"cacheWrite"`
			PiReasoning int64 `json:"reasoning"`
			Cost        struct {
				Total        *float64
				FromProvider bool `json:"totalFromProvider"`
			}
		}
	}
}

// Unmarshal's case folding handles sessionId/requestId, but underscores need
// explicit tags. Keep all content fields out of this wire representation.
type payloadIDs struct {
	Turn     string `json:"turn_id"`
	Response string `json:"response_id"`
	Thread   string `json:"thread_id"`
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:16]) }

func (p *parser) line(data []byte, offset int64) (*Event, error) {
	if p.Agent == "CodeBuddy Code" {
		return p.codeBuddy(data, offset)
	}
	if p.Agent == "Antigravity CLI" {
		return p.antigravity(data)
	}
	if !bytes.Contains(data, []byte(`"usage"`)) && !bytes.Contains(data, []byte(`"token_count"`)) && !bytes.Contains(data, []byte(`"session_meta"`)) && !bytes.Contains(data, []byte(`"turn_context"`)) && !bytes.Contains(data, []byte(`"session"`)) {
		return nil, nil
	}
	var o wire
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}
	// Payload identifiers use snake_case in Codex rollouts.
	var extra struct{ Payload payloadIDs }
	if p.Agent == "Codex" {
		_ = json.Unmarshal(data, &extra)
	}
	if o.Cwd != "" {
		p.Cwd = o.Cwd
	}
	if p.Agent == "Claude Code" && o.SessionID != "" && p.Session == "" {
		p.Session = o.SessionID
	}
	e := Event{Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: p.Model, Time: o.Timestamp}
	identity := ""
	switch p.Agent {
	case "Codex":
		switch o.Type {
		case "session_meta":
			p.Session, p.Cwd = o.Payload.ID, o.Payload.Cwd
			p.InheritedUntil = o.Payload.HistoryBase.EndOrdinal
			return nil, nil
		case "turn_context":
			p.Model, p.Turn = o.Payload.Model, extra.Payload.Turn
			return nil, nil
		case "token_usage_record":
			if o.Payload.Usage == nil {
				return nil, nil
			}
			if p.PendingRecords == nil {
				p.PendingRecords = map[string]counters{}
			}
			recordID := extra.Payload.Response
			if recordID == "" {
				recordID = p.fallback(o.Timestamp, offset, "record")
			}
			old := p.PendingRecords[recordID]
			p.Pending = p.Pending.add(o.Payload.Usage.sub(old))
			p.PendingRecords[recordID] = *o.Payload.Usage
			e.Tokens = o.Payload.Usage.tokens()
			identity = "response:" + extra.Payload.Response
			if extra.Payload.Response == "" {
				identity = p.fallback(o.Timestamp, offset, "record")
			}
		case "event_msg":
			if o.Payload.Type != "token_count" || o.Payload.Info == nil {
				return nil, nil
			}
			info := o.Payload.Info
			var delta counters
			if info.Total != nil {
				if p.Previous == nil {
					// The first snapshot can follow a resumed/copied history.
					// A last value describes this call; do not assign all historical
					// counters to this timestamp, model and day.
					if info.Last != nil {
						delta = *info.Last
					} else {
						delta = *info.Total
					}
				} else if info.Total.Input < p.Previous.Input || info.Total.Output < p.Previous.Output {
					// Compaction/reset starts another segment, not a negative call.
					if info.Last != nil {
						delta = *info.Last
					}
				} else {
					delta = info.Total.sub(*p.Previous)
				}
				p.Previous = info.Total
			} else if info.Last != nil {
				delta = *info.Last
			}
			// New Codex emits both response records and cumulative snapshots.
			// Subtract the already-accounted responses before admitting a delta.
			delta = delta.sub(p.Pending)
			p.Pending = counters{}
			p.PendingRecords = nil
			e.Tokens = delta.tokens()
			identity = p.fallback(o.Timestamp, offset, "snapshot")
		default:
			return nil, nil
		}
		if p.InheritedUntil > 0 && o.Ordinal < p.InheritedUntil {
			return nil, nil
		}
	case "Claude Code":
		if o.Type != "assistant" || o.Message.Usage == nil {
			return nil, nil
		}
		u := o.Message.Usage
		e.Tokens = Tokens{max(0, u.Input), max(0, u.Output), max(0, u.Read), max(0, u.Write), min(max(0, u.Output), max(0, u.Details.Thinking))}
		e.Model = o.Message.Model
		if o.Message.ID != "" {
			identity = "message:" + o.Message.ID + ":" + o.RequestID
		} else if o.UUID != "" {
			identity = "uuid:" + o.UUID
		} else {
			identity = p.fallback(o.Timestamp, offset, "assistant")
		}
	case "Pi":
		if o.Type == "session" {
			p.Session, p.Cwd = o.ID, o.Cwd
			return nil, nil
		}
		if o.Type != "message" || o.Message.Role != "assistant" || o.Message.Usage == nil {
			return nil, nil
		}
		u := o.Message.Usage
		e.Tokens = Tokens{max(0, u.PiInput), max(0, u.PiOutput), max(0, u.PiRead), max(0, u.PiWrite), min(max(0, u.PiOutput), max(0, u.PiReasoning))}
		e.Model = o.Message.Model
		identity = "entry:" + p.Session + ":" + o.ID
		if o.ID == "" {
			identity = p.fallback(o.Timestamp, offset, "message")
		}
		if u.Cost.Total != nil && !math.IsNaN(*u.Cost.Total) && !math.IsInf(*u.Cost.Total, 0) && (*u.Cost.Total > 0 || *u.Cost.Total == 0 && u.Cost.FromProvider) {
			e.HasCost = true
			e.Cost = *u.Cost.Total
		}
	default:
		return nil, nil
	}
	if e.Time.IsZero() || e.Tokens.Total() == 0 {
		return nil, nil
	}
	if strings.TrimSpace(e.Model) == "" {
		e.Model = "Unknown"
	}
	if e.Session == "" {
		e.Session = p.Session
	}
	e.Key = hash(p.Agent + "\x00" + identity)
	return &e, nil
}

func (p *parser) fallback(at time.Time, offset int64, kind string) string {
	owner := p.Turn
	if owner == "" {
		owner = p.Session
	}
	// A nonzero timestamp and turn identify copied snapshots across forks.
	// With no timestamp (not billable), retain a position for diagnostics.
	if at.IsZero() {
		return owner + ":" + kind + ":" + strconv.FormatInt(offset, 10)
	}
	return owner + ":" + kind + ":" + at.UTC().Format(time.RFC3339Nano)
}

// A streaming response may be observed several times. Prefer its largest
// counters, preserving its original time, so crossing midnight doesn't move it.
func merge(a, b Event) Event {
	if a.Key == "" {
		return b
	}
	a.Tokens = Tokens{max(a.Tokens.Input, b.Tokens.Input), max(a.Tokens.Output, b.Tokens.Output), max(a.Tokens.CacheRead, b.Tokens.CacheRead), max(a.Tokens.CacheWrite, b.Tokens.CacheWrite), max(a.Tokens.Reasoning, b.Tokens.Reasoning)}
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
