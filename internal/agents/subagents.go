package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

// Subagent describes provider-owned work, never a terminal or a resumable
// Carrel session. Bodies remain in the provider's files. Empty State is unknown.
type Subagent struct {
	ID, CallID, Name, Task, State, Path string
	At                                  int64
	// Pi extensions can persist child messages inside a tool result instead
	// of a separate transcript. Keep its location, not its message bodies.
	Embedded bool
	// Nested Pi results are stored as a message object without a JSONL wrapper.
	RawMessage     bool
	Offset         int64
	Length, Result int
}

func (s Subagent) Key() string {
	if s.ID != "" {
		return s.ID
	}
	return "call:" + s.CallID
}

func (s Subagent) Label() string {
	if s.Name != "" {
		return s.Name
	}
	if s.Task != "" {
		return targetLine(s.Task)
	}
	return s.ID
}

type nativeCall struct {
	Name, Task string
	At         int64
}

// SubagentIndex belongs to the existing transcript reader goroutine. It does
// not launch processes, read databases, or watch a provider's whole data tree.
type SubagentIndex struct {
	Agent, Path   string
	Embedded      bool
	items         map[string]Subagent
	calls         map[string]nativeCall
	controls      map[string]bool
	dirSeen       map[string]bool
	dirCursor     int
	nextDirectory time.Time
	Revision      uint64
}

func (s *SubagentIndex) Reset() {
	s.items = map[string]Subagent{}
	s.calls = map[string]nativeCall{}
	s.controls = map[string]bool{}
	s.dirSeen = map[string]bool{}
	s.dirCursor = 0
	s.nextDirectory = time.Time{}
	s.Revision++
}

// NativeAgentTool deliberately excludes MCP tools even if their last segment
// happens to be called Agent. Codex also records namespace-qualified names.
func NativeAgentTool(tool string) bool { return format.NativeAgentTool(tool) }

func nativeToolName(tool string) string { return format.NativeToolName(tool) }

func (s *SubagentIndex) put(v Subagent) {
	v.Name, v.Task = targetLine(v.Name), targetLine(v.Task)
	if s.items == nil {
		s.Reset()
	}
	if v.ID == "" && v.CallID == "" {
		return
	}
	key := v.Key()
	old, exists := s.items[key]
	if v.ID != "" && v.CallID != "" {
		placeholder := "call:" + v.CallID
		if p, ok := s.items[placeholder]; ok {
			if !exists {
				old = p
			}
			delete(s.items, placeholder)
			s.Revision++
		}
	}
	if v.CallID == "" {
		v.CallID = old.CallID
	}
	if v.Name == "" {
		v.Name = old.Name
	}
	if v.Task == "" {
		v.Task = old.Task
	}
	if v.State == "" {
		v.State = old.State
	}
	if v.Path == "" {
		v.Path = old.Path
	}
	if v.At == 0 {
		v.At = old.At
	}
	if call, ok := s.calls[v.CallID]; ok {
		if v.Name == "" {
			v.Name = call.Name
		}
		if v.Task == "" {
			v.Task = call.Task
		}
		if v.At == 0 {
			v.At = call.At
		}
	}
	if !exists || old != v {
		s.items[key] = v
		s.Revision++
	}
}

func (s *SubagentIndex) Snapshot() []Subagent {
	out := make([]Subagent, 0, len(s.items))
	for _, v := range s.items {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Key() < out[j].Key()
	})
	return out
}

func (s *SubagentIndex) Observe(line []byte, offset int64, length int, messages []ChatMessage) {
	if s.items == nil {
		s.Reset()
	}
	adapter := agentregistry.Get(s.Agent)
	if adapter == nil || adapter.Children == nil {
		return
	}
	cap := adapter.Children
	for _, m := range messages {
		if m.Kind == "tool" && cap.ControlTool != nil && cap.ControlTool(m.Tool) {
			s.controls[m.CallID] = true
		}
		if m.Kind == "tool" && NativeAgentTool(m.Tool) {
			var args struct{ Description, Prompt, Task, Message, Agent, Name, SubagentType, TaskName string }
			// Underscore spellings are not matched by encoding/json.
			var extra struct {
				SubagentType string `json:"subagent_type"`
				TaskName     string `json:"task_name"`
			}
			_ = json.Unmarshal([]byte(m.Text), &args)
			_ = json.Unmarshal([]byte(m.Text), &extra)
			name := firstText(args.Name, args.Agent, extra.TaskName, extra.SubagentType, args.Description)
			task := targetLine(firstText(args.Description, args.Task, args.Prompt, args.Message))
			s.calls[m.CallID] = nativeCall{name, task, m.At}
			s.put(Subagent{CallID: m.CallID, Name: name, Task: task, At: m.At})
		}
		if m.Kind == "result" {
			if s.controls[m.CallID] && cap.ControlResult != nil {
				for _, e := range cap.ControlResult(m.Text) {
					s.observeEvent(e)
				}
			}
			if _, ok := s.calls[m.CallID]; ok {
				id, name, state := nativeResult(m.Text)
				if m.Error {
					state = "failed"
				}
				s.put(Subagent{ID: id, CallID: m.CallID, Name: name, State: state})
			}
		}
	}
	if cap.Observe != nil {
		for _, e := range cap.Observe(agentapi.ChildRecord{Line: line, Offset: offset, Length: length, Path: s.Path, Embedded: s.Embedded, Messages: messages}) {
			s.observeEvent(e)
		}
	}
}

func firstText(values ...string) string { return format.FirstText(values...) }

var nativeIDText = regexp.MustCompile(`(?i)\bagent(?:Id|_id)\s*[:=]\s*([a-z0-9][a-z0-9_-]{2,127})`)

func nativeResult(text string) (id, name, state string) {
	var r struct {
		AgentID          string `json:"agent_id"`
		AgentIDCamel     string `json:"agentId"`
		Nickname, Status string
		Result           json.RawMessage
	}
	if json.Unmarshal([]byte(text), &r) == nil {
		id, name, state = firstText(r.AgentID, r.AgentIDCamel), r.Nickname, nativeState(r.Status)
		if id != "" {
			return
		}
		if len(r.Result) > 0 { // One wrapper only; arbitrary output trees are not traversed.
			var inner string
			if json.Unmarshal(r.Result, &inner) == nil {
				text = inner
			}
		}
	}
	if m := nativeIDText.FindStringSubmatch(text); m != nil {
		id = m[1]
	}
	return
}

func nativeState(raw string) string { return format.ChildState(raw) }

func xmlField(text, field string) string { return format.XMLField(text, field) }

// Discover covers provider work hidden inside REPL as well as older records
// without a tool link. Only the currently visible main session's directory is
// enumerated, at most once per two seconds; known files are never reread.
func (s *SubagentIndex) Discover(ctx context.Context, now time.Time) {
	a := agentregistry.Get(s.Agent)
	if a == nil || a.Children == nil || a.Children.Directory == nil || a.Children.Header == nil {
		return
	}
	if now.Before(s.nextDirectory) {
		return
	}
	dir := a.Children.Directory(s.Path)
	if dir == "" {
		return
	}
	s.nextDirectory = now.Add(2 * time.Second)
	if s.items == nil {
		s.Reset()
		s.nextDirectory = now.Add(2 * time.Second)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	read := 0
	if s.dirCursor >= len(entries) {
		s.dirCursor = 0
	}
	for i := s.dirCursor; i < len(entries); i++ {
		entry := entries[i]
		if ctx.Err() != nil {
			return
		}
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".jsonl") || s.dirSeen[name] {
			continue
		}
		path := filepath.Join(dir, name)
		if read >= 32 {
			s.dirCursor = i
			s.nextDirectory = now.Add(250 * time.Millisecond)
			return
		}
		read++
		v, ok := childHeader(a.Children, path)
		if !ok {
			continue
		} // A newly created empty/partial file is retried.
		s.dirSeen[name] = true
		v.ID, v.Path = strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".jsonl"), path
		s.put(v)
	}
	s.dirCursor = 0
}

func childHeader(cap *agentapi.Children, path string) (Subagent, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Subagent{}, false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	v, ok := cap.Header(b)
	return Subagent(v), ok
}

func safeChildID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ChildWorkingDirectory is read once when opening the selected transcript.
// A provider may run the child in a different checkout from its parent.
func ChildWorkingDirectory(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	var r struct {
		Cwd     string
		Payload struct{ Cwd string }
	}
	if json.NewDecoder(io.LimitReader(f, 4<<20)).Decode(&r) != nil {
		return "", false
	}
	return firstText(r.Payload.Cwd, r.Cwd), true
}

// ResolveSubagent is called on opening a child. Paths supplied by tool output
// are ignored: only files under this transcript's provider directory qualify.
func ResolveSubagent(ctx context.Context, agent, rootPath string, child Subagent) (string, error) {
	if child.Embedded {
		return rootPath, nil
	}
	if !safeChildID(child.ID) {
		return "", os.ErrNotExist
	}
	a := agentregistry.Get(agent)
	if a == nil || a.Children == nil || a.Children.Resolve == nil {
		return "", os.ErrNotExist
	}
	return a.Children.Resolve(ctx, rootPath, agentapi.Child(child))
}

func subagentOrdinal(line []byte, fallback int64) int64 {
	var record struct{ Ordinal *int64 }
	if json.Unmarshal(line, &record) == nil && record.Ordinal != nil {
		return *record.Ordinal
	}
	return fallback
}

// Locate exact byte ranges, so each visible embedded message can be read
// without repeatedly decoding the whole tool result.

func (s *ChatIndex) scanEmbedded(ctx context.Context) ([]ChatRef, bool, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, false, err
	}
	if s.embeddedRead {
		return nil, false, false, nil
	}
	a := agentregistry.Get(s.Agent)
	if a == nil || a.Children == nil || a.Children.EmbeddedRecords == nil || a.Children.Wrap == nil {
		return nil, false, false, errors.New("embedded conversation unavailable")
	}
	cap := a.Children
	records, offsets, err := cap.EmbeddedRecords(agentapi.Child(*s.Embedded))
	if err != nil {
		return nil, false, false, err
	}
	start, end := int(s.Offset), min(int(s.Offset)+512, len(records))
	if start > end {
		return nil, false, false, errors.New("conversation changed")
	}
	if start == 0 && s.Native != nil {
		s.Native.Reset()
		s.Native.Embedded = true
	}
	refs := make([]ChatRef, 0, end-start)
	for i := start; i < end; i++ {
		messages := chatLineMode(s.Agent, cap.Wrap(records[i]), nil, true)
		if s.Native != nil {
			s.Native.Observe(cap.Wrap(records[i]), offsets[i], len(records[i]), messages)
		}
		for part, m := range messages {
			refs = append(refs, ChatRef{ID: fmt.Sprintf("%s:%d:%d", s.Embedded.ID, offsets[i], part), Kind: m.Kind, Tool: m.Tool, CallID: m.CallID, Target: ToolTarget(m.Text), Preview: targetLine(m.Text), At: m.At, Offset: offsets[i], Length: len(records[i]), Part: part, Error: m.Error})
		}
	}
	s.Offset, s.embeddedRead = int64(end), end == len(records)
	return refs, start == 0, !s.embeddedRead, nil
}

func readEmbeddedMessage(agent string, child Subagent, ref ChatRef) (ChatMessage, error) {
	if ref.Offset < child.Offset || ref.Length <= 0 || ref.Offset+int64(ref.Length) > child.Offset+int64(child.Length) {
		return ChatMessage{}, errors.New("conversation changed")
	}
	f, err := os.Open(child.Path)
	if err != nil {
		return ChatMessage{}, err
	}
	defer f.Close()
	b := make([]byte, ref.Length)
	if _, err := f.ReadAt(b, ref.Offset); err != nil {
		return ChatMessage{}, err
	}
	a := agentregistry.Get(agent)
	if a == nil || a.Children == nil || a.Children.Wrap == nil {
		return ChatMessage{}, errors.New("embedded conversation unavailable")
	}
	messages := chatLineMode(agent, a.Children.Wrap(b), nil, true)
	if ref.Part < 0 || ref.Part >= len(messages) {
		return ChatMessage{}, errors.New("conversation changed")
	}
	m := messages[ref.Part]
	m.ID = ref.ID
	return m, nil
}

func (s *SubagentIndex) observeEvent(e agentapi.ChildEvent) {
	if e.ExistingOnly {
		if _, ok := s.items[e.ID]; !ok {
			return
		}
	}
	s.put(Subagent(e.Child))
}
