package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func children() *agentapi.Children {
	return &agentapi.Children{Observe: observeChildren, EmbeddedRecords: embeddedRecords, Wrap: wrap}
}
func observeChildren(record agentapi.ChildRecord) []agentapi.ChildEvent {
	line := record.Line
	if !(bytes.Contains(line, []byte(`"details"`))) {
		return nil
	}
	var r format.ChildRecord
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !strings.HasPrefix(filepath.Base(record.Path), "agent-") {
		return nil
	}
	var out []agentapi.ChildEvent
	emit := func(e agentapi.ChildEvent) { out = append(out, e) }
	put := func(child agentapi.Child) { emit(agentapi.ChildEvent{Child: child}) }
	if r.Message.Role == "toolResult" && format.NativeToolName(r.Message.ToolName) == "subagent" {
		for i, result := range r.Message.Details.Results {
			state := format.ChildState(result.Status)
			if state == "" && result.ExitCode != nil {
				if *result.ExitCode == 0 {
					state = "completed"
				} else {
					state = "failed"
				}
			}
			if result.StopReason == "error" {
				state = "failed"
			}
			if result.StopReason == "aborted" {
				state = "stopped"
			}
			put(agentapi.Child{ID: fmt.Sprintf("pi:%s:%d", r.Message.ToolCallID, i), CallID: r.Message.ToolCallID,
				Name: result.Agent, Task: format.TargetLine(result.Task), State: state, Path: record.Path,
				Embedded: true, RawMessage: record.Embedded, Offset: record.Offset, Length: record.Length, Result: i})
		}
	}
	return out
}
func embeddedRecords(child agentapi.Child) ([]json.RawMessage, []int64, error) {
	if child.Length <= 0 || child.Length > 16<<20 {
		return nil, nil, errors.New("record exceeds the display limit")
	}
	f, err := os.Open(child.Path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	b := make([]byte, child.Length)
	if _, err := f.ReadAt(b, child.Offset); err != nil {
		return nil, nil, err
	}
	offset := child.Offset
	keys := []any{"message", "details", "results", child.Result, "messages"}
	if child.RawMessage {
		keys = keys[1:]
	}
	for _, key := range keys {
		raw, start, err := jsonPart(b, key)
		if err != nil {
			return nil, nil, err
		}
		offset += start
		b = raw
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if token, err := d.Token(); err != nil || token != json.Delim('[') {
		return nil, nil, errors.New("conversation changed")
	}
	var records []json.RawMessage
	var offsets []int64
	for d.More() {
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, nil, err
		}
		records = append(records, raw)
		offsets = append(offsets, offset+d.InputOffset()-int64(len(raw)))
	}
	return records, offsets, nil
}
func jsonPart(b []byte, key any) (json.RawMessage, int64, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	token, err := d.Token()
	if err != nil {
		return nil, 0, err
	}
	for i := 0; d.More(); i++ {
		var current any = i
		if token == json.Delim('{') {
			current, err = d.Token()
			if err != nil {
				return nil, 0, err
			}
		}
		var raw json.RawMessage
		if err = d.Decode(&raw); err != nil {
			return nil, 0, err
		}
		if current == key {
			return raw, d.InputOffset() - int64(len(raw)), nil
		}
	}
	return nil, 0, errors.New("conversation changed")
}
func wrap(raw []byte) []byte {
	line := append([]byte(`{"type":"message","message":`), raw...)
	line = append(line, '}')
	return line
}
