package usage

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func (i *Index) antigravityFolders() map[string]string {
	folders := map[string]string{}
	if i.Roots.Antigravity == "" {
		return folders
	}
	var recent map[string]string
	if b, err := os.ReadFile(filepath.Join(i.Roots.Antigravity, "cache", "last_conversations.json")); err == nil && json.Unmarshal(b, &recent) == nil {
		for path, id := range recent {
			folders[id] = path
		}
	}
	var index struct {
		Conversations map[string]struct {
			Summary struct{ WorkspaceURIs []string }
		}
	}
	if b, err := os.ReadFile(filepath.Join(i.Roots.Antigravity, "cache", "conversation_metadata.json")); err == nil && json.Unmarshal(b, &index) == nil {
		for id, c := range index.Conversations {
			for _, raw := range c.Summary.WorkspaceURIs {
				u, err := url.Parse(raw)
				if err != nil || u.Scheme != "file" {
					continue
				}
				path := u.Path
				if runtime.GOOS == "windows" {
					if len(path) > 2 && path[0] == '/' && path[2] == ':' {
						path = path[1:]
					} else if u.Host != "" {
						path = "//" + u.Host + path
					}
				}
				if strings.TrimSpace(path) != "" {
					folders[id] = filepath.Clean(filepath.FromSlash(path))
					break
				}
			}
		}
	}
	return folders
}

func (p *parser) codeBuddy(data []byte, offset int64) (*Event, error) {
	// Every message/reasoning/tool-call record can carry a model response's
	// counters. providerData.messageId links its blocks; conversationRequestId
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
	var u counters
	if r := o.ProviderData.RawUsage; r != nil {
		u = counters{Input: r.Input, Output: r.Output, Cached: max(r.CacheHit, r.Read, r.PromptDetails.Cached), Write: max(r.CacheWrite, r.Write), Reasoning: r.OutputDetails.Reasoning}
	} else if r := o.Message.Usage; r != nil {
		u = counters{Input: r.Input, Output: r.Output, Cached: r.Read, Write: r.Write}
	} else {
		return nil, nil
	}
	if u.tokens().Total() == 0 || o.Timestamp <= 0 {
		return nil, nil
	}
	identity := o.ProviderData.MessageID
	if identity == "" {
		identity = o.ID
	}
	if identity == "" {
		identity = p.fallback(time.UnixMilli(o.Timestamp), offset, o.Type)
	}
	model := o.ProviderData.Model
	if model == "" {
		model = "Unknown"
	}
	return &Event{Key: hash(p.Agent + ":" + identity), Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: model, Time: time.UnixMilli(o.Timestamp), Tokens: u.tokens()}, nil
}

func (p *parser) antigravity(data []byte) (*Event, error) {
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
	t := Tokens{max(0, o.Input), max(0, o.Output), max(0, o.Read), max(0, o.Write), min(max(0, o.Output), max(0, o.Reasoning))}
	if t.Total() == 0 {
		return nil, nil
	}
	if o.At.IsZero() {
		return nil, errMissingTime
	}
	if o.Model == "" {
		o.Model = "Unknown"
	}
	return &Event{Key: hash(p.Agent + ":" + p.Session + ":" + strconv.FormatInt(*o.Step, 10)), Agent: p.Agent, Session: p.Session, Cwd: p.Cwd, Model: o.Model, Time: o.At, Tokens: t}, nil
}
