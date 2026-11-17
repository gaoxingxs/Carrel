package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatPreservesTextAndToolResults(t *testing.T) {
	for agent, lines := range conversationFixtures {
		var messages []ChatMessage
		for _, line := range lines {
			messages = append(messages, ChatLine(agent, []byte(line))...)
		}
		if len(messages) < 4 || messages[0].Kind != "user" || messages[len(messages)-1].Kind != "agent" {
			t.Fatalf("%s: %+v", agent, messages)
		}
		found := false
		for _, m := range messages {
			if m.Kind == "result" && strings.Contains(m.Text, "ok") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s lost tool output", agent)
		}
	}
	long := strings.Repeat("多行正文\n", 6000)
	b, _ := json.Marshal(map[string]any{"type": "user", "uuid": "u1", "message": map[string]any{"content": long}})
	m := ChatLine("Claude Code", b)
	if len(m) != 1 || m[0].Text != strings.TrimSpace(long) || m[0].ID != "u1:0" {
		t.Fatal("long user message truncated")
	}
	m = ChatLine("Claude Code", []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"call-1","content":[{"type":"text","text":"失败"}],"is_error":true}]}}`))
	if len(m) != 1 || m[0].CallID != "call-1" || !m[0].Error || m[0].Text != "失败" {
		t.Fatalf("result identity: %+v", m)
	}
}

func TestChatIndexPartialAppendRewriteAndLazyBody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.jsonl")
	line := func(id, text string) string {
		b, _ := json.Marshal(map[string]any{"type": "user", "uuid": id, "message": map[string]any{"content": text}})
		return string(b) + "\n"
	}
	one, two := line("u1", "第一问"), line("u2", strings.Repeat("完整内容", 8000))
	if err := os.WriteFile(path, []byte(one+two[:33]), 0600); err != nil {
		t.Fatal(err)
	}
	r := ChatIndex{Agent: "Claude Code", Path: path}
	refs, reset, more, err := r.Scan(context.Background())
	if err != nil || !reset || more || len(refs) != 1 || r.Offset != int64(len(one)) {
		t.Fatalf("partial: %+v %v %v %v", refs, reset, more, err)
	}
	before := r.BytesRead
	if got, _, _, _ := r.Scan(context.Background()); len(got) != 0 || before != r.BytesRead {
		t.Fatal("idle scan rereads")
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	_, _ = f.WriteString(two[33:])
	f.Close()
	refs, reset, _, err = r.Scan(context.Background())
	if err != nil || reset || len(refs) != 1 || len(refs[0].Preview) > 330 {
		t.Fatalf("append: %+v %v", refs, err)
	}
	body, err := r.Read(refs[0])
	if err != nil || len(body.Text) != len(strings.Repeat("完整内容", 8000)) {
		t.Fatal("lazy body lost text", err)
	}
	if err := os.WriteFile(path, []byte(line("u3", "重新写入")), 0600); err != nil {
		t.Fatal(err)
	}
	refs, reset, _, err = r.Scan(context.Background())
	if err != nil || !reset || len(refs) != 1 || refs[0].ID != "u3:0" {
		t.Fatal("rewrite not reset", err)
	}
}

func TestChatIndexBatchLimitAndCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.jsonl")
	var b strings.Builder
	for i := range 1200 {
		fmt.Fprintf(&b, "{\"type\":\"user\",\"uuid\":\"%d\",\"message\":{\"content\":\"question\"}}\n", i)
	}
	_ = os.WriteFile(path, []byte(b.String()), 0600)
	r := ChatIndex{Agent: "Claude Code", Path: path}
	count := 0
	for {
		refs, _, more, err := r.Scan(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(refs) > 512 {
			t.Fatal("unbounded batch")
		}
		count += len(refs)
		if !more {
			break
		}
	}
	if count != 1200 {
		t.Fatal("lost records", count)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = ChatIndex{Agent: "Claude Code", Path: path}
	if _, _, _, err := r.Scan(ctx); err == nil {
		t.Fatal("scan ignored cancellation")
	}
}

func BenchmarkChatIndexIdle(b *testing.B) {
	path := filepath.Join(b.TempDir(), "idle.jsonl")
	_ = os.WriteFile(path, []byte("{}\n"), 0600)
	r := ChatIndex{Agent: "Claude Code", Path: path}
	_, _, _, _ = r.Scan(context.Background())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _, _, _ = r.Scan(context.Background())
	}
}
