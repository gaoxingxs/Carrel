package codex

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func sessions() *agentapi.Sessions {
	return &agentapi.Sessions{Titles: titles, TitleFile: func(root, path string) bool {
		return filepath.Clean(path) == filepath.Join(root, "session_index.jsonl")
	}, Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "sessions"), Depth: 5}}
	}, Match: func(path string) bool {
		name := filepath.Base(path)
		return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
	}, Update: update, Metadata: Session}
}
func update(r agentapi.Record, modified time.Time, chunks ...[]byte) agentapi.Record {
	r.Updated = modified
	name := func(rank int, text string) { format.SetTitle(&r, rank, text) }
	for _, data := range chunks {
		for _, line := range bytes.Split(data, []byte{'\n'}) {
			var obj format.SessionRecord
			if json.Unmarshal(line, &obj) != nil {
				continue
			}
			if obj.Type == "session_meta" {
				if bytes.Contains(obj.Payload.Source, []byte("subagent")) {
					return agentapi.Record{}
				}
				r.ID = obj.Payload.ID
				r.Cwd = obj.Payload.Cwd
				r.Created = obj.Payload.Timestamp
			}
			if obj.Type == "event_msg" && obj.Payload.Type == "user_message" {
				name(format.TitleFirst, obj.Payload.Message)
			}
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
}
