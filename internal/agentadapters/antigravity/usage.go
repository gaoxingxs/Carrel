package antigravity

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strconv"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func usage() *agentapi.Usage {
	return &agentapi.Usage{Decode: usageLine, Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "brain"), Depth: 6}}
	}, Match: func(path string) bool { name := filepath.Base(path); return name == "transcript_full.jsonl" }, Prepare: usageFolders, Init: usageInit, Reset: usageReset}
}
func usageLine(p *agentapi.UsageState, data []byte, offset int64) (*agentapi.UsageEvent, error) {
	if !bytes.Contains(data, []byte(`"PLANNER_RESPONSE"`)) {
		return nil, nil
	}
	var o struct {
		Type, Status, Model string
		Step                *int64    `json:"step_index"`
		At                  time.Time `json:"created_at"`
		Input               int64     `json:"input_tokens"`
		Output              int64     `json:"output_tokens"`
		Read                int64     `json:"cache_read_tokens"`
		Write               int64     `json:"cache_write_tokens"`
		Reasoning           int64     `json:"reasoning_tokens"`
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}
	if o.Status != "DONE" || o.Step == nil {
		return nil, nil
	}
	t := agentapi.Tokens{Input: max(0, o.Input), Output: max(0, o.Output), CacheRead: max(0, o.Read), CacheWrite: max(0, o.Write), Reasoning: min(max(0, o.Output), max(0, o.Reasoning))}
	if t.Total() == 0 {
		return nil, nil
	}
	if o.At.IsZero() {
		return nil, agentapi.ErrMissingTime
	}
	if o.Model == "" {
		o.Model = "Unknown"
	}
	return &agentapi.UsageEvent{Key: format.Hash(p.Agent + ":" + p.Session + ":" + strconv.FormatInt(*o.Step, 10)), Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: o.Model, Time: o.At, Tokens: t, Sources: agentapi.UsageSourceCLI}, nil
}
