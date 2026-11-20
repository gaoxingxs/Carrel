package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestChatStatusIncrementalAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	data := `{"type":"session_meta","payload":{"model_provider":"local"}}
{"type":"turn_context","payload":{"model":"gpt-test","effort":"high"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":200000,"total_token_usage":{"total_tokens":900000},"last_token_usage":{"input_tokens":34000,"output_tokens":6000,"total_tokens":40000}}}}
`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	r := ChatIndex{Agent: "Codex", Path: path}
	if _, _, _, err := r.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.Status != (ChatStatus{Model: "gpt-test", Provider: "local", Effort: "high", Used: 40000, Capacity: 200000, HasUsage: true}) {
		t.Fatalf("status %+v", r.Status)
	}
	n := r.BytesRead
	_, _, _, _ = r.Scan(context.Background())
	if r.BytesRead != n {
		t.Fatal("unchanged status rescanned transcript")
	}
	if err := os.WriteFile(path, []byte("{\"type\":\"turn_context\",\"payload\":{\"model\":\"new\",\"reasoning_effort\":\"low\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, reset, _, err := r.Scan(context.Background())
	if err != nil || !reset || r.Status.Model != "new" || r.Status.Effort != "low" || r.Status.HasUsage {
		t.Fatalf("reset %+v %v", r.Status, err)
	}
}

func TestChatStatusProviders(t *testing.T) {
	var s ChatStatus
	read := func(agent, line string) { chatLine(agent, []byte(line), &s) }
	read("Pi", `{"type":"model_change","modelId":"model-p","provider":"provider-p"}`)
	read("Pi", `{"type":"thinking_level_change","thinkingLevel":"medium"}`)
	read("Pi", `{"type":"message","message":{"role":"assistant","model":"model-p","usage":{"input":10,"output":20,"cacheRead":30,"cacheWrite":40}}}`)
	if s.Model != "model-p" || s.Effort != "medium" || s.Used != 100 || s.Capacity != 0 {
		t.Fatalf("Pi %+v", s)
	}
	s = ChatStatus{}
	read("Claude Code", `{"type":"assistant","message":{"role":"assistant","model":"claude-test","content":"hi","usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40}}}}`)
	if s.Model != "claude-test" || s.Used != 100 || !s.HasUsage || s.Capacity != 0 {
		t.Fatalf("Claude %+v", s)
	}
	read("Claude Code", `{"type":"assistant","effort":"xhigh","message":{"role":"assistant","model":"claude-test","content":"hi"}}`)
	if s.Effort != "xhigh" {
		t.Fatalf("Claude effort %+v", s)
	}
	// Subagents, meta records and API-error placeholders do not change the
	// main session's model or context.
	want := s
	read("Claude Code", `{"type":"assistant","isSidechain":true,"message":{"role":"assistant","model":"claude-sub","usage":{"input_tokens":1}}}`)
	read("Claude Code", `{"type":"assistant","isMeta":true,"message":{"role":"assistant","model":"claude-meta","usage":{"input_tokens":1}}}`)
	read("Claude Code", `{"type":"assistant","message":{"role":"assistant","model":"<synthetic>","content":"API Error","usage":{"input_tokens":0,"output_tokens":0}}}`)
	if s != want {
		t.Fatalf("Claude non-session records %+v", s)
	}
	s = ChatStatus{}
	read("CodeBuddy Code", `{"type":"message","role":"assistant","content":"hi","providerData":{"model":"buddy-model","rawUsage":{"prompt_tokens":70,"completion_tokens":30}}}`)
	if s.Model != "buddy-model" || s.Used != 100 || !s.HasUsage {
		t.Fatalf("CodeBuddy %+v", s)
	}
}

func TestChatStatusDoesNotHideMessages(t *testing.T) {
	var s ChatStatus
	// A metadata field with an unexpected type must not drop the message.
	got := chatLine("Claude Code", []byte(`{"type":"assistant","provider":{"name":"x"},"message":{"role":"assistant","model":{"id":"x"},"content":"still shown","usage":"n/a"}}`), &s)
	if len(got) != 1 || got[0].Text != "still shown" {
		t.Fatalf("messages %+v", got)
	}
}
