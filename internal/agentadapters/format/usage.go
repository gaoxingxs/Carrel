package format

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"

	"carrel/internal/agentapi"
)

type UsageWire struct {
	Type, ID, Cwd, SessionID, RequestID, UUID string
	Timestamp                                 time.Time
	Ordinal                                   int64
	Payload                                   struct {
		Type, ID, Cwd, Model, TurnID, ResponseID, ThreadID string
		HistoryBase                                        struct {
			EndOrdinal int64 `json:"end_ordinal_exclusive"`
		} `json:"history_base"`
		Usage *agentapi.Counters
		Info  *struct {
			Total *agentapi.Counters `json:"total_token_usage"`
			Last  *agentapi.Counters `json:"last_token_usage"`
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
type PayloadIDs struct {
	Turn     string `json:"turn_id"`
	Response string `json:"response_id"`
	Thread   string `json:"thread_id"`
}

func Hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:16]) }
func UsageFallback(p *agentapi.UsageState, at time.Time, offset int64, kind string) string {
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
