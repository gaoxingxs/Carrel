package pi

import (
	"bytes"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func usage() *agentapi.Usage {
	return &agentapi.Usage{Decode: usageLine, Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "sessions"), Depth: 3}}
	}, Match: func(path string) bool { name := filepath.Base(path); return strings.HasSuffix(name, ".jsonl") }}
}
func usageLine(p *agentapi.UsageState, data []byte, offset int64) (*agentapi.UsageEvent, error) {
	if !bytes.Contains(data, []byte(`"usage"`)) && !bytes.Contains(data, []byte(`"token_count"`)) && !bytes.Contains(data, []byte(`"session_meta"`)) && !bytes.Contains(data, []byte(`"turn_context"`)) && !bytes.Contains(data, []byte(`"session"`)) {
		return nil, nil
	}
	var o format.UsageWire
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}

	if o.Cwd != "" {
		p.Cwd = o.Cwd
	}
	e := agentapi.UsageEvent{Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: p.Model, Time: o.Timestamp}
	identity := ""
	if o.Type == "session" {
		p.Session, p.Cwd = o.ID, o.Cwd
		return nil, nil
	}
	if o.Type != "message" || o.Message.Role != "assistant" || o.Message.Usage == nil {
		return nil, nil
	}
	u := o.Message.Usage
	e.Tokens = agentapi.Tokens{Input: max(0, u.PiInput), Output: max(0, u.PiOutput), CacheRead: max(0, u.PiRead), CacheWrite: max(0, u.PiWrite), Reasoning: min(max(0, u.PiOutput), max(0, u.PiReasoning))}
	e.Model = o.Message.Model
	identity = "entry:" + p.Session + ":" + o.ID
	if o.ID == "" {
		identity = format.UsageFallback(p, o.Timestamp, offset, "message")
	}
	if u.Cost.Total != nil && !math.IsNaN(*u.Cost.Total) && !math.IsInf(*u.Cost.Total, 0) && (*u.Cost.Total > 0 || *u.Cost.Total == 0 && u.Cost.FromProvider) {
		e.HasCost = true
		e.Cost = *u.Cost.Total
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
