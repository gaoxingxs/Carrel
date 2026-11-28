package pi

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
		return []agentapi.Source{{Path: filepath.Join(root, "sessions"), Depth: 2}}
	}, Match: func(path string) bool { name := filepath.Base(path); return strings.HasSuffix(name, ".jsonl") }, Update: update}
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
			// A header, then a tree of entries; /name adds session_info.
			switch obj.Type {
			case "session":
				r.ID, r.Cwd, r.Created = obj.ID, obj.Cwd, obj.Timestamp
			case "session_info":
				name(format.TitleSet, obj.Name)
			case "message":
				if obj.Message.Role == "user" {
					name(format.TitleFirst, format.MessageText(obj.Message.Content))
				}
			}
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
}
