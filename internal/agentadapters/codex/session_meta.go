package codex

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"carrel/internal/agentapi"
)

// CodexSession reads only the first metadata record of a process-owned file.
// A bounded decoder handles a large base_instructions field without reading
// the conversation. Empty/partial files and built-in subagents aren't sessions.
func Session(path string) (agentapi.Record, bool) {
	f, err := os.Open(path)
	if err != nil {
		return agentapi.Record{}, false
	}
	defer f.Close()
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			ID, Cwd   string
			Timestamp time.Time       `json:"timestamp"`
			Source    json.RawMessage `json:"source"`
		} `json:"payload"`
	}
	if json.NewDecoder(io.LimitReader(f, 4<<20)).Decode(&meta) != nil || meta.Type != "session_meta" || meta.Payload.ID == "" || meta.Payload.Cwd == "" || strings.Contains(string(meta.Payload.Source), "subagent") {
		return agentapi.Record{}, false
	}
	r := agentapi.Record{Agent: "Codex", ID: meta.Payload.ID, Cwd: meta.Payload.Cwd, Path: path, Created: meta.Payload.Timestamp}
	if info, err := f.Stat(); err == nil {
		r.Updated = info.ModTime()
	}
	if r.Created.IsZero() {
		r.Created = r.Updated
	}
	r.Title = "Codex · " + r.Created.Local().Format("01/02 15:04")
	return r, true
}
