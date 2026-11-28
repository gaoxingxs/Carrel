package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestChatErrorsAcrossProviders(t *testing.T) {
	for _, tc := range []struct{ agent, line, want string }{
		{"Codex", `{"type":"event_msg","timestamp":"2026-11-26T06:00:00Z","payload":{"type":"error","message":"Selected model is at capacity. Please try a different model.","codex_error_info":"server_overloaded"}}`, "Selected model is at capacity. Please try a different model."},
		{"Claude Code", `{"type":"assistant","uuid":"failure","isApiErrorMessage":true,"message":{"role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"API Error: 429 rate limit"}]}}`, "API Error: 429 rate limit"},
		{"Claude Code", `{"type":"assistant","uuid":"failure","message":{"role":"assistant","model":"<synthetic>","content":"API Error: 401 invalid key"}}`, "API Error: 401 invalid key"},
		{"Pi", `{"type":"message","id":"failure","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"429 capacity exhausted"}}`, "429 capacity exhausted"},
		{"CodeBuddy Code", `{"type":"message","id":"failure","role":"assistant","content":[{"type":"output_text","text":"Request failed: rate limit"}],"providerData":{"skipRun":true,"error":{"message":"rate limit"}}}`, "Request failed: rate limit"},
		{"CodeBuddy Code", `{"type":"message","id":"failure","role":"assistant","providerData":{"error":{"message":"Request failed: network unavailable"}}}`, "Request failed: network unavailable"},
		{"CodeBuddy Code", `{"type":"message","id":"failure","role":"assistant","content":[],"providerData":{"skipRun":true,"error":{"message":"Request failed: empty response"}}}`, "Request failed: empty response"},
	} {
		t.Run(tc.agent+tc.want, func(t *testing.T) {
			got := ChatLine(tc.agent, []byte(tc.line))
			if len(got) != 1 || got[0].Kind != "error" || !got[0].Error || got[0].Text != tc.want {
				t.Fatalf("missing error: %+v", got)
			}
			phone := ConversationLine(tc.agent, []byte(tc.line))
			if len(phone) != 1 || phone[0].Kind != "error" || phone[0].Text != tc.want || phone[0].At != got[0].At {
				t.Fatalf("phone missing error: %+v", phone)
			}
			path := filepath.Join(t.TempDir(), "errors.jsonl")
			if err := os.WriteFile(path, []byte(tc.line+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			reader := ChatIndex{Agent: tc.agent, Path: path}
			refs, _, _, err := reader.Scan(context.Background())
			if err != nil || len(refs) != 1 || refs[0].Kind != "error" || !refs[0].Error {
				t.Fatalf("index: %+v %v", refs, err)
			}
			body, err := reader.Read(refs[0])
			if err != nil || body.Text != tc.want {
				t.Fatalf("lazy read: %+v %v", body, err)
			}
			read := reader.BytesRead
			refs, _, _, err = reader.Scan(context.Background())
			if err != nil || len(refs) != 0 || reader.BytesRead != read {
				t.Fatal("idle error reread")
			}
		})
	}
}

func TestChatErrorsPreservePartialReplyAndMetadataFilters(t *testing.T) {
	notice := ChatLine("Claude Code", []byte(`{"type":"assistant","message":{"role":"assistant","model":"<synthetic>","content":"No response requested."}}`))
	if len(notice) != 1 || notice[0].Kind != "agent" || notice[0].Error {
		t.Fatalf("synthetic notice became API error: %+v", notice)
	}
	got := ChatLine("Pi", []byte(`{"type":"message","id":"partial","message":{"role":"assistant","content":[{"type":"text","text":"Partial answer"}],"stopReason":"error","errorMessage":"Stream disconnected"}}`))
	if len(got) != 2 || got[0].Text != "Partial answer" || got[1].Kind != "error" || got[0].ID == got[1].ID {
		t.Fatalf("partial answer: %+v", got)
	}
	for _, tc := range []struct{ agent, line string }{
		{"Codex", `{"type":"event_msg","payload":{"type":"agent_message","message":"Not a duplicate reply"}}`},
		{"Codex", `{"type":"event_msg","payload":{"type":"error","message":""}}`},
		{"Claude Code", `{"type":"assistant","isSidechain":true,"isApiErrorMessage":true,"message":{"content":"child error"}}`},
		{"Claude Code", `{"type":"assistant","isMeta":true,"isApiErrorMessage":true,"message":{"content":"meta error"}}`},
		{"CodeBuddy Code", `{"type":"message","role":"user","content":"hidden instructions","providerData":{"skipRun":true}}`},
		{"CodeBuddy Code", `{"type":"message","role":"assistant","content":"Interrupted by user","providerData":{"skipRun":true,"error":{"message":"Interrupted by user"}}}`},
		{"Pi", `{"type":"message","message":{"role":"assistant","content":[],"stopReason":"aborted","errorMessage":"Operation aborted"}}`},
	} {
		if got := ChatLine(tc.agent, []byte(tc.line)); len(got) != 0 {
			t.Fatalf("unrelated record became error: %+v", got)
		}
		if got := ConversationLine(tc.agent, []byte(tc.line)); len(got) != 0 {
			t.Fatalf("unrelated phone record became error: %+v", got)
		}
	}
}
