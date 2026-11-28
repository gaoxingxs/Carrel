package agents

import (
	"encoding/json"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentregistry"
)

const (
	titleFirst   = format.TitleFirst
	titleSummary = format.TitleSummary
	titleAI      = format.TitleAI
	titleSet     = format.TitleSet
)

func compact(s string) string                { return format.Compact(s) }
func messageText(raw json.RawMessage) string { return format.MessageText(raw) }
func parse(agent, path string, head, tail []byte, modified time.Time) Record {
	return update(Record{Agent: agent, Path: path}, modified, head, tail)
}
func update(r Record, modified time.Time, chunks ...[]byte) Record {
	if a := agentregistry.Get(r.Agent); a != nil && a.Sessions != nil && a.Sessions.Update != nil {
		return a.Sessions.Update(r, modified, chunks...)
	}
	return r
}
