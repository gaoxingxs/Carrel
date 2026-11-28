package claude

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func children() *agentapi.Children {
	return &agentapi.Children{Observe: observeChildren, Directory: format.ChildDirectory, Header: format.ChildHeader, Resolve: format.ResolveSibling}
}
func observeChildren(record agentapi.ChildRecord) []agentapi.ChildEvent {
	line := record.Line
	if !(bytes.Contains(line, []byte("toolUseResult")) || bytes.Contains(line, []byte("agent_progress")) || bytes.Contains(line, []byte("<task-notification>"))) {
		return nil
	}
	var r format.ChildRecord
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !strings.HasPrefix(filepath.Base(record.Path), "agent-") {
		return nil
	}
	var out []agentapi.ChildEvent
	emit := func(e agentapi.ChildEvent) { out = append(out, e) }
	format.ChildNotifications(r, record.Messages, emit)
	return out
}
