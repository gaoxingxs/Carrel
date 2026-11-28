package claude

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
	return &agentapi.Sessions{Sources: func(root string) []agentapi.Source {
		return []agentapi.Source{{Path: filepath.Join(root, "projects"), Depth: 2}}
	}, Match: func(path string) bool {
		name := filepath.Base(path)
		return strings.HasSuffix(name, ".jsonl") && !strings.HasPrefix(name, "agent-")
	}, Update: update}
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
			if obj.IsSidechain {
				continue
			}
			if obj.SessionID != "" {
				r.ID = obj.SessionID
			}
			if obj.Cwd != "" {
				r.Cwd = obj.Cwd
			}
			if r.Created.IsZero() && !obj.Timestamp.IsZero() {
				r.Created = obj.Timestamp
			}
			switch {
			case obj.CustomTitle != "":
				name(format.TitleSet, obj.CustomTitle)
			case obj.AITitle != "":
				name(format.TitleAI, obj.AITitle)
			case obj.Summary != "":
				name(format.TitleSummary, obj.Summary)
			case obj.Type == "user" && !obj.IsMeta:
				name(format.TitleFirst, format.MessageText(obj.Message.Content))
			}
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
}
