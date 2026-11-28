package claude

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
		return []agentapi.Source{{Path: filepath.Join(root, "projects"), Depth: 6}}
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
	if o.SessionID != "" && p.Session == "" {
		p.Session = o.SessionID
	}
	e := agentapi.UsageEvent{Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: p.Model, Time: o.Timestamp}
	identity := ""
	if o.Type != "assistant" || o.Message.Usage == nil {
		return nil, nil
	}
	u := o.Message.Usage
	e.Tokens = agentapi.Tokens{Input: max(0, u.Input), Output: max(0, u.Output), CacheRead: max(0, u.Read), CacheWrite: max(0, u.Write), Reasoning: min(max(0, u.Output), max(0, u.Details.Thinking))}
	e.Model = o.Message.Model
	if o.Message.ID != "" {
		identity = "message:" + o.Message.ID + ":" + o.RequestID
	} else if o.UUID != "" {
		identity = "uuid:" + o.UUID
	} else {
		identity = format.UsageFallback(p, o.Timestamp, offset, "assistant")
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
