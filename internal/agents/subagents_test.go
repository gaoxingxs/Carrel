package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func nativeFixture(t testing.TB, agent, data string) (*ChatIndex, *SubagentIndex) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "parent.jsonl")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	native := &SubagentIndex{Agent: agent, Path: path}
	return &ChatIndex{Agent: agent, Path: path, Native: native}, native
}

func scanNative(t testing.TB, reader *ChatIndex) []ChatRef {
	t.Helper()
	var all []ChatRef
	for {
		refs, _, more, err := reader.Scan(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, refs...)
		if !more {
			return all
		}
	}
}

func appendNative(t testing.TB, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(data)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeSubagentsClaude(t *testing.T) {
	r, n := nativeFixture(t, "Claude Code", `{"type":"assistant","uuid":"spawn","message":{"content":[{"type":"tool_use","id":"call-1","name":"Agent","input":{"description":"Review parser","subagent_type":"Explore","prompt":"Check parser"}}]}}
{"type":"user","uuid":"out","toolUseResult":{"isAsync":true,"status":"async_launched","agentId":"a123","description":"Review parser"},"message":{"content":[{"type":"tool_result","tool_use_id":"call-1","content":"Async agent launched. agentId: a123"}]}}
`)
	scanNative(t, r)
	children := n.Snapshot()
	if len(children) != 1 || children[0].ID != "a123" || children[0].State != "running" || children[0].Name != "Explore" || children[0].CallID != "call-1" {
		t.Fatalf("children %+v", children)
	}
	childPath, err := ResolveSubagent(context.Background(), r.Agent, r.Path, children[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(childPath), 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"type":"user","isSidechain":true,"agentId":"a123","sessionId":"parent","message":{"content":"Child task"}}
{"type":"assistant","uuid":"child-answer","isSidechain":true,"message":{"content":"Child-only answer"}}
`
	if err = os.WriteFile(childPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	childReader := &ChatIndex{Agent: r.Agent, Path: childPath, Child: true}
	refs := scanNative(t, childReader)
	if len(refs) != 2 {
		t.Fatalf("child rows %+v", refs)
	}
	msg, err := childReader.Read(refs[1])
	if err != nil || msg.Text != "Child-only answer" {
		t.Fatalf("read %+v %v", msg, err)
	}
	mainReader := &ChatIndex{Agent: r.Agent, Path: childPath}
	if len(scanNative(t, mainReader)) != 0 {
		t.Fatal("sidechain leaked into main chat")
	}
	appendNative(t, r.Path, `{"type":"user","message":{"content":"<task-notification><task-id>a123</task-id><status>completed</status></task-notification>"}}
`)
	if refs := scanNative(t, r); len(refs) != 0 {
		t.Fatal("notification leaked into prose", refs)
	}
	if n.Snapshot()[0].State != "completed" {
		t.Fatal(n.Snapshot())
	}
	n.Discover(context.Background(), time.Now())
	if len(n.Snapshot()) != 1 {
		t.Fatal("directory discovery duplicated child", n.Snapshot())
	}
	before, rev := r.BytesRead, n.Revision
	scanNative(t, r)
	if r.BytesRead != before || n.Revision != rev {
		t.Fatal("idle reader did work")
	}
	if err = os.WriteFile(r.Path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	scanNative(t, r)
	if len(n.Snapshot()) != 0 {
		t.Fatal("rewrite retained prior tasks")
	}
}

func TestNativeSubagentsCodex(t *testing.T) {
	r, n := nativeFixture(t, "Codex", `{"type":"response_item","payload":{"type":"function_call","name":"collaboration.spawn_agent","call_id":"spawn1","arguments":"{\"message\":\"Review code\",\"task_name\":\"review\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"spawn1","output":"{\"agent_id\":\"child-123\",\"nickname\":\"Ada\"}"}}
`)
	scanNative(t, r)
	if children := n.Snapshot(); len(children) != 1 || children[0].State != "" || children[0].Name != "Ada" {
		t.Fatalf("spawn is not completion: %+v", children)
	}
	appendNative(t, r.Path, `{"type":"event_msg","payload":{"type":"collab_agent_spawn_end","call_id":"spawn1","new_thread_id":"child-123","status":"running","new_agent_nickname":"Ada"}}
{"type":"response_item","payload":{"type":"function_call","name":"wait","call_id":"wait1","arguments":"{}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"wait1","output":"{\"status\":{\"child-123\":{\"completed\":\"Done\"}},\"timed_out\":false}"}}
`)
	scanNative(t, r)
	if children := n.Snapshot(); len(children) != 1 || children[0].State != "completed" {
		t.Fatal(children)
	}
	appendNative(t, r.Path, `{"type":"event_msg","payload":{"type":"collab_agent_interaction_end","receiver_thread_id":"child-123","status":"running"}}
{"type":"event_msg","payload":{"type":"collab_waiting_end","statuses":{"child-123":{"errored":"failed"},"unrelated":{"completed":"do not adopt"}}}}
`)
	scanNative(t, r)
	if children := n.Snapshot(); len(children) != 1 || children[0].State != "failed" {
		t.Fatal(children)
	}
}

func TestNativeSubagentsCodexHistoryBoundary(t *testing.T) {
	r, _ := nativeFixture(t, "Codex", `{"type":"session_meta","payload":{"id":"child","subagent_history_start_ordinal":40}}
{"ordinal":30,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Inherited prompt"}]}}
{"ordinal":40,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Child task"}]}}
{"ordinal":41,"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Child reply"}]}}
`)
	r.Child = true
	refs := scanNative(t, r)
	if len(refs) != 2 {
		t.Fatal(refs)
	}
	for _, ref := range refs {
		msg, err := r.Read(ref)
		if err != nil || strings.Contains(msg.Text, "Inherited") {
			t.Fatal(msg, err)
		}
	}
}

func TestNativeSubagentsCodeBuddyREPL(t *testing.T) {
	r, n := nativeFixture(t, "CodeBuddy Code", `{"type":"function_call","id":"record-call","callId":"container-1","name":"REPL","arguments":"{\"code\":\"await Agent({})\"}"}
{"type":"function_call_result","id":"record-result","callId":"container-1","name":"REPL","output":{"type":"text","text":"Child returned"},"providerData":{"toolResult":{"replPresentation":{"calls":[{"name":"Agent","subAgent":{"sessionId":"agent-child-one","descriptor":{"role":"reviewer","description":"Review implementation","status":"completed","createdAt":50}}},{"name":"Agent","subAgent":{"sessionId":"agent-child-two","descriptor":{"role":"tester","description":"Run checks","status":"running","createdAt":51}}}]}}}}
`)
	refs := scanNative(t, r)
	if len(refs) != 2 || refs[0].CallID != "container-1" || refs[1].CallID != "container-1" {
		t.Fatalf("camel callId lost %+v", refs)
	}
	children := n.Snapshot()
	if len(children) != 2 || children[0].ID != "child-one" || children[0].State != "completed" || children[1].State != "running" {
		t.Fatal(children)
	}
	for _, child := range children {
		if child.CallID != "container-1" {
			t.Fatal(child)
		}
	}
	path, err := ResolveSubagent(context.Background(), r.Agent, r.Path, children[0])
	if err != nil || filepath.Base(path) != "agent-child-one.jsonl" {
		t.Fatal(path, err)
	}
}

func TestNativeSubagentsPiEmbedded(t *testing.T) {
	result := map[string]any{"type": "message", "id": "out", "message": map[string]any{"role": "toolResult", "toolName": "subagent", "toolCallId": "parallel", "content": []any{map[string]any{"type": "text", "text": "Both returned"}}, "details": map[string]any{"mode": "parallel", "results": []any{
		map[string]any{"agent": "reviewer", "task": "Review", "exitCode": 0, "messages": []any{
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "Chinese 中文 reply"}, map[string]any{"type": "toolCall", "id": "read1", "name": "read", "arguments": map[string]string{"path": "a.go"}}}},
			map[string]any{"role": "toolResult", "toolName": "read", "toolCallId": "read1", "content": []any{map[string]any{"type": "text", "text": "package main"}}},
		}},
		map[string]any{"agent": "tester", "task": "Test", "exitCode": 1, "messages": []any{map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "Second child only"}}}}},
	}}}}
	b, _ := json.Marshal(result)
	r, n := nativeFixture(t, "Pi", `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","id":"parallel","name":"subagent","arguments":{"tasks":[{"agent":"reviewer"},{"agent":"tester"}]}}]}}
`+string(b)+"\n")
	scanNative(t, r)
	children := n.Snapshot()
	if len(children) != 2 || children[0].State != "completed" || children[1].State != "failed" {
		t.Fatal(children)
	}
	for i, child := range children {
		cr := &ChatIndex{Agent: "Pi", Path: r.Path, Child: true, Embedded: &child}
		refs := scanNative(t, cr)
		want := 3
		if i == 1 {
			want = 1
		}
		if len(refs) != want {
			t.Fatal(refs)
		}
		for _, ref := range refs {
			msg, err := cr.Read(ref)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 && strings.Contains(msg.Text, "Second child") || i == 1 && msg.Text != "Second child only" {
				t.Fatal("child contamination", msg)
			}
			if ref.Length >= child.Length {
				t.Fatal("message read is not bounded to its range")
			}
		}
		if got, reset, more, err := cr.Scan(context.Background()); len(got) != 0 || reset || more || err != nil {
			t.Fatal("embedded record reread", got, reset, more, err)
		}
	}
}

func TestNativeSubagentsDiscoveryAndResolution(t *testing.T) {
	r, n := nativeFixture(t, "CodeBuddy Code", "{}\n")
	path, _ := ResolveSubagent(context.Background(), r.Agent, r.Path, Subagent{ID: "orphan"})
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"message","timestamp":50,"role":"user","content":[{"type":"input_text","text":"Background task"}],"providerData":{"agent":"worker"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	n.Discover(context.Background(), time.Now())
	children := n.Snapshot()
	if len(children) != 1 || children[0].ID != "orphan" || children[0].Name != "worker" || children[0].State != "" {
		t.Fatal(children)
	}
	for _, agent := range []string{"Claude Code", "CodeBuddy Code", "Codex", "Pi", "OpenCode", "Antigravity CLI", "Gemini CLI"} {
		for _, id := range []string{"../other", "C:\\other", "/other", "bad/id"} {
			if p, err := ResolveSubagent(context.Background(), agent, r.Path, Subagent{ID: id}); err == nil || p != "" {
				t.Fatal("invalid ID resolved", agent, id, p)
			}
		}
	}
	root := t.TempDir()
	codexPath := filepath.Join(root, "sessions", "2026", "11", "25", "rollout-child-123.jsonl")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	parentPath := filepath.Join(root, "sessions", "2026", "11", "24", "rollout-parent.jsonl")
	if got, err := ResolveSubagent(context.Background(), "Codex", parentPath, Subagent{ID: "child-123"}); err != nil || got != codexPath {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveSubagent(ctx, "Codex", parentPath, Subagent{ID: "child-123"}); err == nil {
		t.Fatal("cancel ignored")
	}
}

func TestNativeSubagentsToolCompatibility(t *testing.T) {
	for _, name := range []string{"Agent", "Task", "subagent", "spawn_agent", "functions.spawn_agent", "collaboration.spawn_agent"} {
		if !NativeAgentTool(name) {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"mcp__example__agent", "Bash", "functions.exec", "REPL", "read"} {
		if NativeAgentTool(name) {
			t.Fatal(name)
		}
	}
}

func TestNativeSubagentsPiNested(t *testing.T) {
	data := `{"type":"message","message":{"role":"toolResult","toolName":"subagent","toolCallId":"outer","details":{"results":[{"agent":"parent","status":"running","exitCode":0,"messages":[{"role":"toolResult","toolName":"subagent","toolCallId":"inner","details":{"results":[{"agent":"child","status":"completed","messages":[{"role":"assistant","content":[{"type":"text","text":"Nested child reply"}]}]}]}}]}]}}}
`
	r, n := nativeFixture(t, "Pi", data)
	scanNative(t, r)
	child := n.Snapshot()[0]
	if child.State != "running" {
		t.Fatal("exit code overrode live state", child)
	}
	nested := &SubagentIndex{Agent: "Pi", Path: r.Path}
	reader := &ChatIndex{Agent: "Pi", Path: r.Path, Embedded: &child, Native: nested}
	scanNative(t, reader)
	children := nested.Snapshot()
	if len(children) != 1 || !children[0].RawMessage {
		t.Fatal(children)
	}
	grandchild := &ChatIndex{Agent: "Pi", Path: r.Path, Embedded: &children[0]}
	refs := scanNative(t, grandchild)
	if len(refs) != 1 {
		t.Fatal(refs)
	}
	msg, err := grandchild.Read(refs[0])
	if err != nil || msg.Text != "Nested child reply" {
		t.Fatal(msg, err)
	}
}

// Opt in to read-only verification against installed CLI records. Only counts
// are printed; provider-owned content is neither copied nor written back.
func TestNativeSubagentsLocalRecords(t *testing.T) {
	for _, sample := range []struct{ agent, env string }{{"Claude Code", "CARREL_NATIVE_CLAUDE_SAMPLE"}, {"CodeBuddy Code", "CARREL_NATIVE_CBC_SAMPLE"}, {"Codex", "CARREL_NATIVE_CODEX_SAMPLE"}, {"Pi", "CARREL_NATIVE_PI_SAMPLE"}} {
		t.Run(sample.agent, func(t *testing.T) {
			path := os.Getenv(sample.env)
			if path == "" {
				t.Skip("no local sample selected")
			}
			n := &SubagentIndex{Agent: sample.agent, Path: path}
			r := &ChatIndex{Agent: sample.agent, Path: path, Native: n}
			scanNative(t, r)
			n.Discover(context.Background(), time.Now())
			children := n.Snapshot()
			if len(children) == 0 {
				t.Fatal("sample has no native children")
			}
			readable := 0
			for _, child := range children {
				if child.ID == "" {
					continue
				}
				childPath, err := ResolveSubagent(context.Background(), sample.agent, path, child)
				if err != nil {
					continue
				}
				if _, err = os.Stat(childPath); err != nil {
					continue
				}
				cr := &ChatIndex{Agent: sample.agent, Path: childPath, Child: true}
				if child.Embedded {
					cr.Embedded = &child
				}
				refs := scanNative(t, cr)
				if len(refs) == 0 {
					t.Fatal("child transcript produced no messages")
				}
				if _, err = cr.Read(refs[len(refs)-1]); err != nil {
					t.Fatal(err)
				}
				readable++
			}
			if readable == 0 {
				t.Fatal("no readable child transcripts")
			}
			t.Logf("%d children; %d readable transcripts", len(children), readable)
		})
	}
}

func BenchmarkNativeSubagentIdle(b *testing.B) {
	r, n := nativeFixture(b, "Claude Code", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Agent","input":{"description":"Review"}}]}}`+"\n")
	scanNative(b, r)
	n.Discover(context.Background(), time.Now())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _, _, _ = r.Scan(context.Background())
		n.Discover(context.Background(), time.Now())
	}
}

func BenchmarkNativeSubagentSnapshot1000(b *testing.B) {
	n := &SubagentIndex{}
	for i := range 1000 {
		n.put(Subagent{ID: fmt.Sprint(i), Name: "Review", At: int64(i)})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = n.Snapshot()
	}
}
