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

func sessions() *agentapi.Sessions {
	return &agentapi.Sessions{Visible: func(r agentapi.Record) bool { return r.TitleRank > 0 }, Sources: func(root string) []agentapi.Source {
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
			codeBuddyLine(&r, line, name)
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
}
func codeBuddyLine(r *agentapi.Record, line []byte, name func(int, string)) {
	var obj struct {
		Type        string          `json:"type"`
		Role        string          `json:"role"`
		SessionID   string          `json:"sessionId"`
		Cwd         string          `json:"cwd"`
		Timestamp   int64           `json:"timestamp"`
		IsSidechain bool            `json:"isSidechain"`
		IsMeta      bool            `json:"isMeta"`
		Summary     string          `json:"summary"`
		CustomTitle string          `json:"customTitle"`
		AITitle     string          `json:"aiTitle"`
		Content     json.RawMessage `json:"content"`
		Provider    struct {
			Source string `json:"source"`
			// SkipRun marks a slash command's own output, not a request.
			SkipRun bool `json:"skipRun"`
		} `json:"providerData"`
	}
	if json.Unmarshal(line, &obj) != nil || obj.IsSidechain {
		return
	}
	// The transcript's session is its first; a subagent's (agent-…) is
	// not, nor is any that comes later, which would make it another.
	if r.ID == "" && obj.SessionID != "" && !strings.HasPrefix(obj.SessionID, "agent-") {
		r.ID = obj.SessionID
	}
	if obj.Cwd != "" {
		r.Cwd = obj.Cwd
	}
	if r.Created.IsZero() && obj.Timestamp > 0 {
		r.Created = time.UnixMilli(obj.Timestamp)
	}
	switch {
	case obj.CustomTitle != "":
		name(format.TitleSet, obj.CustomTitle)
	case obj.AITitle != "":
		name(format.TitleAI, obj.AITitle)
	case obj.Type == "summary" && obj.Provider.Source != "initial-user-message":
		// The summary of the first message is that message cut short.
		name(format.TitleSummary, obj.Summary)
	case obj.Type == "message" && obj.Role == "user" && !obj.IsMeta && !obj.Provider.SkipRun:
		name(format.TitleFirst, format.MessageText(obj.Content))
	}
}
