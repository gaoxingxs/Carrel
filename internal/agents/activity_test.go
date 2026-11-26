package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func activityFixture(t testing.TB, agent string) (*ActivityReader, func(string)) {
	t.Helper()
	r := &ActivityReader{Agent: agent, Path: filepath.Join(t.TempDir(), "session.jsonl")}
	appendLine := func(line string) {
		t.Helper()
		f, err := os.OpenFile(r.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(line)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return r, appendLine
}

func activityJSON(kind string, payload any) string {
	b, _ := json.Marshal(map[string]any{"type": kind, "timestamp": "2026-11-25T09:30:00Z", "payload": payload})
	return string(b) + "\n"
}

// Captured from the installed Codex JSONL, with message/IDs sanitized.
func TestActivityCodexRecordedFinalAnswer(t *testing.T) {
	data, err := os.ReadFile("testdata/codex-final-answer.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, completionOnly := range []bool{false, true} {
		r, feed := activityFixture(t, "Codex")
		feed(activityToolLine("pending", "exec_command", `{"cmd":"test"}`))
		if !completionOnly {
			feed(lines[0] + "\n")
		}
		feed(lines[1] + "\n")
		if r.Value.State != "finished" || r.Value.Text != "Regression fixture: task finished." || r.Value.Tool != "" || len(r.pending) != 0 {
			t.Fatalf("completionOnly=%v: %+v", completionOnly, r.Value)
		}
		feed(activityJSON("event_msg", map[string]string{"type": "task_started"}))
		feed(activityJSON("event_msg", map[string]string{"type": "task_complete"}))
		if r.Value.Text != "" {
			t.Fatal("a new empty turn reused the previous answer")
		}
	}
}

func activityToolLine(id, tool, input string) string {
	return activityJSON("response_item", map[string]string{"type": "function_call", "call_id": id, "name": tool, "arguments": input})
}

func activityResultLine(id, output string) string {
	return activityJSON("response_item", map[string]string{"type": "function_call_output", "call_id": id, "output": output})
}

func TestActivityTracksParallelToolsAndTurnEnd(t *testing.T) {
	r, feed := activityFixture(t, "Codex")
	feed(activityToolLine("read", "functions.read_file", `{"path":"internal/main.go"}`))
	if r.Value.State != "running" || r.Value.Tool != "read_file" || r.Value.Target != "internal/main.go" {
		t.Fatalf("read: %+v", r.Value)
	}
	feed(activityToolLine("test", "functions.exec_command", `{"cmd":"go test ./..."}`))
	feed(activityResultLine("unrelated", "Exit code: 0"))
	if r.Value.Target != "go test ./..." {
		t.Fatal("unrelated result replaced current command")
	}
	feed(activityResultLine("test", "Process exited with code 0\nOutput:\nok"))
	if r.Value.State != "running" || r.Value.Tool != "read_file" {
		t.Fatalf("a parallel read is still running: %+v", r.Value)
	}
	feed(activityResultLine("read", "content"))
	if r.Value.State != "completed" || len(r.pending) != 0 {
		t.Fatalf("completed tool kept running: %+v", r.Value)
	}
	feed(activityToolLine("broken", "exec_command", `{"cmd":"go test"}`))
	feed(activityResultLine("broken", "Exit code: 1\nOutput:\nFAIL"))
	if r.Value.State != "failed" {
		t.Fatalf("failure: %+v", r.Value)
	}
	feed(activityJSON("response_item", map[string]any{"type": "message", "role": "assistant", "phase": "final", "content": []map[string]string{{"type": "output_text", "text": "检查完成"}}}))
	if r.Value.State != "finished" || r.Value.Text != "检查完成" || r.Value.Tool != "" {
		t.Fatalf("final reply: %+v", r.Value)
	}
	feed(activityJSON("event_msg", map[string]string{"type": "task_complete"}))
	if r.Value.Text != "检查完成" {
		t.Fatal("turn completion discarded the reply")
	}
	feed(activityToolLine("later", "exec_command", `{"cmd":"next"}`))
	feed(activityJSON("event_msg", map[string]string{"type": "turn_aborted"}))
	if r.Value.State != "interrupted" || len(r.pending) != 0 {
		t.Fatal("interrupted tool kept running")
	}
}

func TestActivityCodeModeAndYieldedCommands(t *testing.T) {
	r, feed := activityFixture(t, "Codex")
	feed(activityJSON("response_item", map[string]string{"type": "custom_tool_call", "call_id": "script", "name": "exec", "input": `text(await tools.exec_command({cmd:"go test ./..."}));`}))
	if r.Value.Tool != "exec_command" || r.Value.Target != "go test ./..." {
		t.Fatalf("script wrapper: %+v", r.Value)
	}
	feed(activityResultLine("script", `[{"type":"text","text":"{\"session_id\":123,\"output\":\"waiting\"}"}]`))
	if r.Value.State != "running" {
		t.Fatal("yielded command marked complete")
	}
	feed(activityToolLine("poll", "write_stdin", `{"session_id":123,"chars":""}`))
	if len(r.pending) != 1 || r.Value.Target != "go test ./..." {
		t.Fatalf("poll lost the command: %+v", r.Value)
	}
	feed(activityResultLine("poll", `{"exit_code":0,"output":"ok"}`))
	if r.Value.State != "completed" || len(r.pending) != 0 {
		t.Fatalf("yielded command never finished: %+v", r.Value)
	}
	patch, _ := json.Marshal("*** Begin Patch\n*** Update File: internal/main.go\n@@\n-old\n+new\n*** End Patch")
	feed(activityJSON("response_item", map[string]string{"type": "custom_tool_call", "call_id": "patch", "name": "exec", "input": "text(await tools.apply_patch(" + string(patch) + "));"}))
	if r.Value.Tool != "apply_patch" || r.Value.Target != "internal/main.go" {
		t.Fatalf("patch script: %+v", r.Value)
	}
	feed(activityResultLine("patch", `[{"type":"text","text":"{\"exit_code\":1}"}]`))
	if r.Value.State != "failed" {
		t.Fatal("wrapped tool failure missed")
	}
	feed(activityJSON("response_item", map[string]string{"type": "custom_tool_call", "call_id": "cell", "name": "exec", "input": `text(await tools.exec_command({cmd:"go build ./..."}));`}))
	feed(activityResultLine("cell", "Script running with cell ID build_1"))
	feed(activityToolLine("wait", "functions.wait", `{"cell_id":"build_1"}`))
	if len(r.pending) != 1 || r.Value.Target != "go build ./..." {
		t.Fatalf("cell poll lost the command: %+v", r.Value)
	}
	feed(activityResultLine("wait", "Script completed\nExit code: 0"))
	if r.Value.State != "completed" || len(r.pending) != 0 {
		t.Fatalf("cell never finished: %+v", r.Value)
	}
}

func TestActivityFinalReplyClearsPendingTools(t *testing.T) {
	for _, test := range []struct{ agent, call, final string }{
		{"Codex", activityToolLine("a", "exec_command", `{"cmd":"go test"}`), activityJSON("response_item", map[string]any{"type": "message", "role": "assistant", "phase": "final", "content": []map[string]string{{"type": "output_text", "text": "检查完成"}}})},
		{"Claude Code", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"go test"}}]}}`, `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"检查完成"}]}}`},
		{"Pi", `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","id":"a","name":"bash","arguments":{"command":"go test"}}]}}`, `{"type":"message","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"检查完成"}]}}`},
	} {
		t.Run(test.agent, func(t *testing.T) {
			r, feed := activityFixture(t, test.agent)
			feed(test.call + "\n")
			feed(test.final + "\n")
			if r.Value.State != "finished" || r.Value.Text != "检查完成" || r.Value.Tool != "" || len(r.pending) != 0 {
				t.Fatalf("final reply retained pending tools: %+v", r.Value)
			}
		})
	}
}

func TestActivityProviderResults(t *testing.T) {
	for _, test := range []struct{ agent, call, result string }{
		{"Claude Code", `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Edit","input":{"file_path":"main.go"}}]}}`, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","is_error":true,"content":"failed"}]}}`},
		{"Pi", `{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","id":"a","name":"edit","arguments":{"path":"main.go"}}]}}`, `{"type":"message","message":{"role":"toolResult","toolCallId":"a","toolName":"edit","isError":true,"content":"failed"}}`},
		{"CodeBuddy Code", `{"type":"function_call","id":"a","name":"edit","arguments":"{\"path\":\"main.go\"}"}`, `{"type":"function_call_result","id":"a","output":"Exit code: 1"}`},
	} {
		t.Run(test.agent, func(t *testing.T) {
			r, feed := activityFixture(t, test.agent)
			feed(test.call + "\n")
			if r.Value.State != "running" || r.Value.Target != "main.go" {
				t.Fatalf("tool start: %+v", r.Value)
			}
			feed(test.result + "\n")
			if r.Value.State != "failed" {
				t.Fatalf("tool result: %+v", r.Value)
			}
		})
	}
}

func TestActivityTailPartialRewriteAndBoundedMemory(t *testing.T) {
	r, feed := activityFixture(t, "Codex")
	padding := strings.Repeat("{\"type\":\"ignored\"}\n", 100000)
	writeFixture(t, r.Path, padding+activityToolLine("one", "read_file", `{"path":"one.go"}`))
	if err := r.Scan(context.Background()); err != nil || r.BytesRead > activityWindow || r.Value.Target != "one.go" {
		t.Fatalf("initial read is not bounded: bytes=%d value=%+v err=%v", r.BytesRead, r.Value, err)
	}
	before := r.BytesRead
	for range 5 {
		if err := r.Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if r.BytesRead != before {
		t.Fatal("idle scan reread transcript")
	}
	result := activityResultLine("one", "ok")
	feed(result[:len(result)/2])
	if r.Value.State != "running" {
		t.Fatal("partial result applied")
	}
	feed(result[len(result)/2:])
	if r.Value.State != "completed" || r.BytesRead-before != int64(len(result)) {
		t.Fatal("partial result was lost or reread")
	}
	writeFixture(t, r.Path, activityToolLine("two", "read_file", `{"path":"two.go"}`))
	if err := r.Scan(context.Background()); err != nil || r.Value.Target != "two.go" || len(r.pending) != 1 {
		t.Fatalf("truncate/rewrite: %+v %v", r.Value, err)
	}
	// An enormous record must not keep an earlier action running indefinitely.
	feed(strings.Repeat("x", activityWindow+1))
	feed(strings.Repeat("x", activityWindow+1) + "\n")
	if r.Value != (Activity{}) || len(r.partial) > activityWindow || len(r.pending) != 0 {
		t.Fatal("oversized record retained old activity or unbounded data")
	}
	feed(activityToolLine("three", "read_file", `{"path":"three.go"}`))
	feed(activityJSON("response_item", map[string]string{"type": "reasoning", "text": "must not display"}))
	if r.Value.Target != "three.go" || r.Value.Text != "" {
		t.Fatal("reasoning changed the public activity")
	}
}

func BenchmarkActivityIdle(b *testing.B) {
	r, feed := activityFixture(b, "Codex")
	feed(activityToolLine("one", "read_file", `{"path":"one.go"}`))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := r.Scan(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}

func TestActivityRemovedAndReplacedFile(t *testing.T) {
	r, feed := activityFixture(t, "Codex")
	feed(activityToolLine("one", "read_file", `{"path":"one.go"}`))
	if err := os.Rename(r.Path, r.Path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := r.Scan(context.Background()); !os.IsNotExist(err) || r.Value != (Activity{}) || len(r.pending) != 0 {
		t.Fatalf("missing log retained activity: %+v err=%v", r.Value, err)
	}
	feed(activityToolLine("two", "read_file", `{"path":"two.go"}`))
	if r.Value.Target != "two.go" || len(r.pending) != 1 {
		t.Fatalf("replacement log did not recover: %+v", r.Value)
	}
	if err := os.Rename(r.Path, r.Path+".replaced"); err != nil {
		t.Fatal(err)
	}
	feed(activityToolLine("new", "read_file", `{"path":"new.go"}`))
	if r.Value.Target != "new.go" || len(r.pending) != 1 {
		t.Fatalf("same-size replacement retained old activity: %+v", r.Value)
	}
}

func BenchmarkActivityTail(b *testing.B) {
	r, _ := activityFixture(b, "Codex")
	data := strings.Repeat(activityToolLine("a", "read_file", `{"path":"main.go"}`)+activityResultLine("a", "ok"), 10000)
	writeFixture(b, r.Path, data)
	b.ReportAllocs()
	b.SetBytes(activityWindow)
	b.ResetTimer()
	for range b.N {
		tail := ActivityReader{Agent: r.Agent, Path: r.Path}
		if err := tail.Scan(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
}
