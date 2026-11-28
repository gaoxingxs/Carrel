package codebuddy

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func usage() *agentapi.Usage {
	return &agentapi.Usage{Decode: usageLine, Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "projects"), Depth: 6}}
	}, Match: func(path string) bool { name := filepath.Base(path); return strings.HasSuffix(name, ".jsonl") }}
}
func usageLine(p *agentapi.UsageState, data []byte, offset int64) (*agentapi.UsageEvent, error) {
	// Every message/reasoning/tool-call record can carry a model response's
	// agentapi.Counters. providerData.messageId links its blocks; conversationRequestId
	// spans many model calls and is therefore not a valid deduplication key.
	if !bytes.Contains(data, []byte(`"usage"`)) && !bytes.Contains(data, []byte(`"rawUsage"`)) && !bytes.Contains(data, []byte(`"cwd"`)) {
		return nil, nil
	}
	var o struct {
		Type, ID, Cwd, SessionID string
		Timestamp                int64
		ProviderData             struct {
			MessageID, Model string
			RawUsage         *struct {
				Input         int64 `json:"prompt_tokens"`
				Output        int64 `json:"completion_tokens"`
				CacheHit      int64 `json:"prompt_cache_hit_tokens"`
				CacheWrite    int64 `json:"prompt_cache_write_tokens"`
				Read          int64 `json:"cache_read_input_tokens"`
				Write         int64 `json:"cache_creation_input_tokens"`
				PromptDetails struct {
					Cached int64 `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				OutputDetails struct {
					Reasoning int64 `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
			}
		}
		Message struct {
			Usage *struct {
				Input  int64 `json:"input_tokens"`
				Output int64 `json:"output_tokens"`
				Read   int64 `json:"cache_read_input_tokens"`
				Write  int64 `json:"cache_creation_input_tokens"`
			}
		}
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}
	if o.Cwd != "" {
		p.Cwd = o.Cwd
	}
	if p.Session == "" && o.SessionID != "" {
		p.Session = o.SessionID
	}
	var u agentapi.Counters
	if r := o.ProviderData.RawUsage; r != nil {
		u = agentapi.Counters{Input: r.Input, Output: r.Output, Cached: max(r.CacheHit, r.Read, r.PromptDetails.Cached), Write: max(r.CacheWrite, r.Write), Reasoning: r.OutputDetails.Reasoning}
	} else if r := o.Message.Usage; r != nil {
		u = agentapi.Counters{Input: r.Input, Output: r.Output, Cached: r.Read, Write: r.Write}
	} else {
		return nil, nil
	}
	if u.Tokens().Total() == 0 || o.Timestamp <= 0 {
		return nil, nil
	}
	identity := o.ProviderData.MessageID
	if identity == "" {
		identity = o.ID
	}
	if identity == "" {
		identity = format.UsageFallback(p, time.UnixMilli(o.Timestamp), offset, o.Type)
	}
	model := o.ProviderData.Model
	if model == "" {
		model = "Unknown"
	}
	return &agentapi.UsageEvent{Key: format.Hash(p.Agent + ":" + identity), Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: model, Time: time.UnixMilli(o.Timestamp), Tokens: u.Tokens()}, nil
}
