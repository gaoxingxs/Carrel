package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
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
func NativeAgentTool(tool string) bool {
	if strings.HasPrefix(strings.ToLower(tool), "mcp__") {
		return false
	}
	switch nativeToolName(tool) {
	case "agent", "task", "subagent", "spawn_agent":
		return true
	}
	return false
}

func nativeToolName(tool string) string {
	tool = strings.ToLower(tool)
	if i := strings.LastIndexByte(tool, '.'); i >= 0 {
		tool = tool[i+1:]
	}
	return tool
}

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
	for _, m := range messages {
		if s.Agent == "Codex" && m.Kind == "tool" && !strings.HasPrefix(strings.ToLower(m.Tool), "mcp__") {
			switch nativeToolName(m.Tool) {
			case "wait", "wait_agent", "send_input", "send_message", "resume_agent", "close_agent", "followup_task", "interrupt_agent":
				s.controls[m.CallID] = true
			}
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
			if s.controls[m.CallID] {
				var result struct{ Status map[string]json.RawMessage }
				if json.Unmarshal([]byte(m.Text), &result) == nil {
					for id, state := range result.Status {
						if _, exists := s.items[id]; exists {
							s.put(Subagent{ID: id, State: codexAgentState(state)})
						}
					}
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
	// Most records have no native metadata; avoid a second JSON decode.
	if !bytes.Contains(line, []byte("toolUseResult")) && !bytes.Contains(line, []byte("agent_progress")) &&
		!bytes.Contains(line, []byte("collab_")) && !bytes.Contains(line, []byte("<task-notification>")) &&
		!(s.Agent == "Pi" && bytes.Contains(line, []byte(`"details"`))) &&
		!(s.Agent == "CodeBuddy Code" && bytes.Contains(line, []byte(`"subAgent"`))) {
		return
	}
	var r struct {
		Type            string
		IsSidechain     bool
		ParentToolUseID string
		ToolUseResult   struct {
			AgentID, Description, Status string
			IsAsync                      bool
		}
		Data         struct{ Type, AgentID string }
		Payload      json.RawMessage
		CallID       string `json:"callId"`
		ProviderData struct {
			ToolResult struct {
				ReplPresentation struct {
					Calls []struct {
						SubAgent struct {
							SessionID  string
							Descriptor struct {
								Role, Description, Status string
								CreatedAt                 int64
							}
						}
					}
				}
			}
		}
		Message struct {
			Role, ToolName, ToolCallID string
			Content                    json.RawMessage
			Details                    struct{ Results []piChild }
		}
	}
	if json.Unmarshal(line, &r) != nil || r.IsSidechain && !strings.HasPrefix(filepath.Base(s.Path), "agent-") {
		return
	}
	if r.ToolUseResult.AgentID != "" {
		callID := ""
		failed := false
		for _, m := range messages {
			if m.Kind == "result" {
				callID = m.CallID
				failed = m.Error
				break
			}
		}
		state := nativeState(r.ToolUseResult.Status)
		if r.ToolUseResult.IsAsync {
			state = "running"
		}
		if state == "" && callID != "" {
			state = "completed"
		}
		if failed {
			state = "failed"
		}
		s.put(Subagent{ID: r.ToolUseResult.AgentID, CallID: callID, Task: targetLine(r.ToolUseResult.Description), State: state})
	}
	if r.Data.Type == "agent_progress" && r.Data.AgentID != "" {
		s.put(Subagent{ID: r.Data.AgentID, CallID: r.ParentToolUseID, State: "running"})
	}
	if s.Agent == "Codex" && r.Type == "event_msg" {
		s.codexEvent(r.Payload)
	}
	if s.Agent == "CodeBuddy Code" {
		for _, call := range r.ProviderData.ToolResult.ReplPresentation.Calls {
			x := call.SubAgent
			if x.SessionID == "" {
				continue
			}
			s.put(Subagent{ID: strings.TrimPrefix(x.SessionID, "agent-"), CallID: r.CallID,
				Name: x.Descriptor.Role, Task: targetLine(x.Descriptor.Description), State: nativeState(x.Descriptor.Status), At: x.Descriptor.CreatedAt})
		}
	}
	if s.Agent == "Pi" && r.Message.Role == "toolResult" && nativeToolName(r.Message.ToolName) == "subagent" {
		for i, result := range r.Message.Details.Results {
			state := nativeState(result.Status)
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
			s.put(Subagent{ID: fmt.Sprintf("pi:%s:%d", r.Message.ToolCallID, i), CallID: r.Message.ToolCallID,
				Name: result.Agent, Task: targetLine(result.Task), State: state, Path: s.Path,
				Embedded: true, RawMessage: s.Embedded, Offset: offset, Length: length, Result: i})
		}
	}
	// Notifications are intentionally excluded from main chat prose but still
	// carry the background task's explicit completion state.
	for _, block := range chatBlocks(r.Message.Content) {
		if !strings.HasPrefix(strings.TrimSpace(block.Text), "<task-notification>") {
			continue
		}
		id, state := xmlField(block.Text, "task-id"), nativeState(xmlField(block.Text, "status"))
		if _, exists := s.items[id]; exists && state != "" {
			s.put(Subagent{ID: id, State: state})
		}
	}
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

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

func nativeState(raw string) string {
	switch strings.ToLower(raw) {
	case "running", "in_progress", "async_launched", "pending_init", "pending":
		return "running"
	case "completed", "done", "success":
		return "completed"
	case "failed", "errored", "error":
		return "failed"
	case "shutdown", "interrupted", "cancelled", "canceled", "aborted":
		return "stopped"
	}
	return ""
}

func xmlField(text, field string) string {
	_, after, ok := strings.Cut(text, "<"+field+">")
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(after, "</"+field+">")
	return strings.TrimSpace(value)
}

func (s *SubagentIndex) codexEvent(raw json.RawMessage) {
	var p struct {
		Type             string
		CallID           string `json:"call_id"`
		NewThreadID      string `json:"new_thread_id"`
		ReceiverThreadID string `json:"receiver_thread_id"`
		Nickname         string `json:"new_agent_nickname"`
		Prompt           string
		Status           json.RawMessage
		Statuses         map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	status := codexAgentState
	if p.Type == "collab_agent_spawn_end" && p.NewThreadID != "" {
		s.put(Subagent{ID: p.NewThreadID, CallID: p.CallID, Name: p.Nickname, Task: targetLine(p.Prompt), State: status(p.Status)})
	}
	if strings.HasPrefix(p.Type, "collab_") {
		for id, value := range p.Statuses {
			if _, ok := s.items[id]; ok {
				s.put(Subagent{ID: id, State: status(value)})
			}
		}
		if _, ok := s.items[p.ReceiverThreadID]; ok {
			s.put(Subagent{ID: p.ReceiverThreadID, State: status(p.Status)})
		}
	}
}

// Discover covers provider work hidden inside REPL as well as older records
// without a tool link. Only the currently visible main session's directory is
// enumerated, at most once per two seconds; known files are never reread.
func (s *SubagentIndex) Discover(ctx context.Context, now time.Time) {
	if s.Agent != "Claude Code" && s.Agent != "CodeBuddy Code" {
		return
	}
	if strings.HasPrefix(filepath.Base(s.Path), "agent-") || now.Before(s.nextDirectory) {
		return
	}
	s.nextDirectory = now.Add(2 * time.Second)
	if s.items == nil {
		s.Reset()
		s.nextDirectory = now.Add(2 * time.Second)
	}
	dir := strings.TrimSuffix(s.Path, filepath.Ext(s.Path)) + string(filepath.Separator) + "subagents"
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
		v, ok := childHeader(path)
		if !ok {
			continue
		} // A newly created empty/partial file is retried.
		s.dirSeen[name] = true
		v.ID, v.Path = strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".jsonl"), path
		s.put(v)
	}
	s.dirCursor = 0
}

func childHeader(path string) (Subagent, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Subagent{}, false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		var r struct {
			Timestamp    json.RawMessage
			ProviderData struct{ Agent string }
			Message      struct{ Content json.RawMessage }
			Content      json.RawMessage
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		text := firstText(messageText(r.Message.Content), messageText(r.Content))
		return Subagent{Name: r.ProviderData.Agent, Task: targetLine(text), At: chatTime(r.Timestamp)}, true
	}
	return Subagent{}, false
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
	if agent == "Claude Code" || agent == "CodeBuddy Code" {
		return filepath.Join(strings.TrimSuffix(rootPath, filepath.Ext(rootPath)), "subagents", "agent-"+child.ID+".jsonl"), nil
	}
	if agent != "Codex" {
		return "", os.ErrNotExist
	}
	root := filepath.Dir(rootPath)
	for dir := root; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "sessions" {
			root = dir
			break
		}
	}
	var found string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator)) > 4 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), "-"+child.ID+".jsonl") {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", os.ErrNotExist
	}
	return found, nil
}

func codexAgentState(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return nativeState(name)
	}
	var variants map[string]json.RawMessage
	if json.Unmarshal(raw, &variants) == nil {
		for _, name := range []string{"completed", "errored", "shutdown", "running", "interrupted"} {
			if _, ok := variants[name]; ok {
				return nativeState(name)
			}
		}
	}
	return ""
}

func subagentOrdinal(line []byte, fallback int64) int64 {
	var record struct{ Ordinal *int64 }
	if json.Unmarshal(line, &record) == nil && record.Ordinal != nil {
		return *record.Ordinal
	}
	return fallback
}

func subagentHistoryStart(line []byte) int64 {
	var r struct {
		Payload struct {
			Start *int64 `json:"subagent_history_start_ordinal"`
		}
	}
	if json.Unmarshal(line, &r) == nil && r.Payload.Start != nil {
		return max(0, *r.Payload.Start)
	}
	return 0
}

type piChild struct {
	Agent, Task, Status, StopReason string
	ExitCode                        *int
	Messages                        json.RawMessage
}

func embeddedRecords(child Subagent) ([]json.RawMessage, []int64, error) {
	if child.Length <= 0 || child.Length > chatRecordLimit {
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

// Locate exact byte ranges, so each visible embedded message can be read
// without repeatedly decoding the whole tool result.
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

func piEmbeddedLine(raw []byte) []ChatMessage {
	return chatLineMode("Pi", piWrappedLine(raw), nil, true)
}

func piWrappedLine(raw []byte) []byte {
	line := append([]byte(`{"type":"message","message":`), raw...)
	line = append(line, '}')
	return line
}

func (s *ChatIndex) scanEmbedded(ctx context.Context) ([]ChatRef, bool, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, false, err
	}
	if s.embeddedRead {
		return nil, false, false, nil
	}
	records, offsets, err := embeddedRecords(*s.Embedded)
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
		messages := piEmbeddedLine(records[i])
		if s.Native != nil {
			s.Native.Observe(piWrappedLine(records[i]), offsets[i], len(records[i]), messages)
		}
		for part, m := range messages {
			refs = append(refs, ChatRef{ID: fmt.Sprintf("%s:%d:%d", s.Embedded.ID, offsets[i], part), Kind: m.Kind, Tool: m.Tool, CallID: m.CallID, Target: ToolTarget(m.Text), Preview: targetLine(m.Text), At: m.At, Offset: offsets[i], Length: len(records[i]), Part: part, Error: m.Error})
		}
	}
	s.Offset, s.embeddedRead = int64(end), end == len(records)
	return refs, start == 0, !s.embeddedRead, nil
}

func readEmbeddedMessage(child Subagent, ref ChatRef) (ChatMessage, error) {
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
	messages := piEmbeddedLine(b)
	if ref.Part < 0 || ref.Part >= len(messages) {
		return ChatMessage{}, errors.New("conversation changed")
	}
	m := messages[ref.Part]
	m.ID = ref.ID
	return m, nil
}
