package codex

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func usage() *agentapi.Usage {
	return &agentapi.Usage{Decode: usageLine, Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "sessions"), Depth: 6}, {Path: filepath.Join(root, "archived_sessions"), Depth: 6}}
	}, Match: func(path string) bool {
		name := filepath.Base(path)
		return strings.HasSuffix(name, ".jsonl") && strings.HasPrefix(name, "rollout-")
	}}
}
func usageLine(p *agentapi.UsageState, data []byte, offset int64) (*agentapi.UsageEvent, error) {
	if !bytes.Contains(data, []byte(`"usage"`)) && !bytes.Contains(data, []byte(`"token_count"`)) && !bytes.Contains(data, []byte(`"session_meta"`)) && !bytes.Contains(data, []byte(`"turn_context"`)) && !bytes.Contains(data, []byte(`"session"`)) {
		return nil, nil
	}
	var o format.UsageWire
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}

	var extra struct{ Payload format.PayloadIDs }
	_ = json.Unmarshal(data, &extra)
	if o.Cwd != "" {
		p.Cwd = o.Cwd
	}
	e := agentapi.UsageEvent{Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: p.Model, Time: o.Timestamp}
	identity := ""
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
			p.PendingRecords = map[string]agentapi.Counters{}
		}
		recordID := extra.Payload.Response
		if recordID == "" {
			recordID = format.UsageFallback(p, o.Timestamp, offset, "record")
		}
		old := p.PendingRecords[recordID]
		p.Pending = p.Pending.Add(o.Payload.Usage.Sub(old))
		p.PendingRecords[recordID] = *o.Payload.Usage
		e.Tokens = o.Payload.Usage.Tokens()
		identity = "response:" + extra.Payload.Response
		if extra.Payload.Response == "" {
			identity = format.UsageFallback(p, o.Timestamp, offset, "record")
		}
	case "event_msg":
		if o.Payload.Type != "token_count" || o.Payload.Info == nil {
			return nil, nil
		}
		info := o.Payload.Info
		var delta agentapi.Counters
		if info.Total != nil {
			if p.Previous == nil {
				// The first snapshot can follow a resumed/copied history.
				// A last value describes this call; do not assign all historical
				// agentapi.Counters to this timestamp, model and day.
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
				delta = info.Total.Sub(*p.Previous)
			}
			p.Previous = info.Total
		} else if info.Last != nil {
			delta = *info.Last
		}
		// New Codex emits both response records and cumulative snapshots.
		// Subtract the already-accounted responses before admitting a delta.
		delta = delta.Sub(p.Pending)
		p.Pending = agentapi.Counters{}
		p.PendingRecords = nil
		e.Tokens = delta.Tokens()
		identity = format.UsageFallback(p, o.Timestamp, offset, "snapshot")
	default:
		return nil, nil
	}
	if p.InheritedUntil > 0 && o.Ordinal < p.InheritedUntil {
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
	e.Key = format.Hash(p.Agent + "\x00" + identity)
	return &e, nil
}
