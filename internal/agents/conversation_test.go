package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lines in the shapes each agent writes, cut to what the reader looks at.
var conversationFixtures = map[string][]string{
	"Claude Code": {
		`{"type":"permission-mode","permissionMode":"auto","sessionId":"s1"}`,
		`{"type":"user","isSidechain":false,"timestamp":"2026-11-16T01:02:40.022Z","message":{"role":"user","content":"Fix the sign-in redirect"}}`,
		`{"type":"attachment","attachment":{"type":"environment"}}`,
		`{"type":"assistant","timestamp":"2026-11-16T01:02:41Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"}]}}`,
		`{"type":"assistant","timestamp":"2026-11-16T01:02:42Z","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./...\nmore"}}]}}`,
		`{"type":"user","timestamp":"2026-11-16T01:02:43Z","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"api-request-blob","message":{"role":"user","content":[{"type":"text","text":"not shown"}]}}`,
		`{"type":"user","isSidechain":true,"message":{"role":"user","content":"a subagent's"}}`,
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"meta"}}`,
		`{"type":"user","message":{"role":"user","content":"<task-notification>done</task-notification>"}}`,
		`{"type":"user","message":{"role":"user","content":"<command-message>review</command-message>\n<command-name>/review</command-name>"}}`,
		`{"type":"assistant","timestamp":"2026-11-16T01:02:50Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed: the redirect keeps the query."}]}}`,
	},
	"Codex": {
		`{"timestamp":"2026-11-13T00:46:43.475Z","type":"session_meta","payload":{"id":"c1","cwd":"D:\\x"}}`,
		`{"timestamp":"2026-11-13T00:46:44Z","type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex"}]}}`,
		`{"timestamp":"2026-11-13T00:46:44Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"},{"type":"input_text","text":"Fix the sign-in redirect"}]}}`,
		`{"timestamp":"2026-11-13T00:46:45Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"go test ./...\"}"}}`,
		`{"timestamp":"2026-11-13T00:46:46Z","type":"response_item","payload":{"type":"function_call_output","output":"ok"}}`,
		`{"timestamp":"2026-11-13T00:46:47Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch\n*** Update File: a.go"}}`,
		`{"timestamp":"2026-11-13T00:46:48Z","type":"event_msg","payload":{"type":"agent_message","message":"not read twice"}}`,
		`{"timestamp":"2026-11-13T00:46:50Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Fixed: the redirect keeps the query."}]}}`,
	},
	"Pi": {
		`{"type":"session","version":3,"id":"p1","timestamp":"2026-11-13T01:46:34.151Z","cwd":"E:\\x"}`,
		`{"type":"message","timestamp":"2026-11-13T01:47:05Z","message":{"role":"system","content":""}}`,
		`{"type":"message","timestamp":"2026-11-13T01:47:05Z","message":{"role":"user","content":[{"type":"text","text":"Fix the sign-in redirect"}]}}`,
		`{"type":"message","timestamp":"2026-11-13T01:47:13Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"toolCall","name":"bash","arguments":{"command":"go test ./..."}}]}}`,
		`{"type":"message","timestamp":"2026-11-13T01:47:16Z","message":{"role":"toolResult","content":[{"type":"text","text":"ok"}]}}`,
		`{"type":"custom_message","customType":"x","content":"hidden","display":false}`,
		`{"type":"message","timestamp":"2026-11-13T01:49:11Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed: the redirect keeps the query."}]}}`,
	},
	"CodeBuddy Code": {
		`{"timestamp":1794789995546,"type":"message","role":"user","content":[{"type":"input_text","text":"Fix the sign-in redirect"}]}`,
		`{"timestamp":1794789996479,"type":"message","role":"assistant","content":[{"type":"output_text","text":"Interrupted by user"}],"providerData":{"skipRun":true}}`,
		`{"timestamp":1794790308154,"type":"function_call","name":"Bash","arguments":"{\"command\": \"go test ./...\"}"}`,
		`{"timestamp":1794790311296,"type":"function_call_result","name":"Bash","output":{"type":"text","text":"ok"}}`,
		`{"timestamp":1794790314823,"type":"turn-metrics","durationMs":13782}`,
		`{"timestamp":1794790315000,"type":"message","role":"assistant","content":[{"type":"output_text","text":"Fixed: the redirect keeps the query."}]}`,
	},
}

func TestConversationOfEachAgent(t *testing.T) {
	for agent, lines := range conversationFixtures {
		var got []Entry
		for _, l := range lines {
			got = append(got, ConversationLine(agent, []byte(l))...)
		}
		if !HasConversation(agent) {
			t.Errorf("%s: not offered", agent)
		}
		if len(got) < 3 || got[0].Kind != "user" || got[0].Text != "Fix the sign-in redirect" {
			t.Fatalf("%s: first %+v", agent, got)
		}
		if got[1].Kind != "tool" || !strings.HasPrefix(got[1].Text, "go test ./...") {
			t.Errorf("%s: tool %+v", agent, got[1])
		}
		last := got[len(got)-1]
		if last.Kind != "agent" || last.Text != "Fixed: the redirect keeps the query." || last.At == 0 {
			t.Errorf("%s: last %+v", agent, last)
		}
		for _, e := range got {
			if strings.Contains(e.Text, "not shown") || strings.Contains(e.Text, "subagent") || strings.Contains(e.Text, "notification") ||
				strings.Contains(e.Text, "Interrupted") || strings.Contains(e.Text, "You are") || strings.Contains(e.Text, "twice") || e.Text == "ok" {
				t.Errorf("%s: shows %+v", agent, e)
			}
		}
	}
	// A slash command shows as itself; a multi-line command as its first line.
	cc := []Entry{}
	for _, l := range conversationFixtures["Claude Code"] {
		cc = append(cc, ConversationLine("Claude Code", []byte(l))...)
	}
	if cc[1].Text != "go test ./... …" || cc[2].Text != "/review" {
		t.Fatalf("claude: %+v", cc)
	}
	if !HasConversation("Claude Code") || !HasConversation("Antigravity CLI") || !HasConversation("OpenCode") || HasConversation("Gemini CLI") {
		t.Fatal("offered for the wrong agents")
	}
}

func TestReadConversationFollows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	lines := conversationFixtures["Pi"]
	write := func(s string) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(s)
		f.Close()
	}
	write(strings.Join(lines[:4], "\n") + "\n" + lines[4][:10]) // the last line half written
	got, at, err := ReadConversation("Pi", path, 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("first read %+v %v", got, err)
	}
	write(lines[4][10:] + "\n" + lines[6] + "\n")
	more, at2, err := ReadConversation("Pi", path, at)
	if err != nil || len(more) != 1 || more[0].Kind != "agent" || at2 <= at {
		t.Fatalf("followed %+v %d %v", more, at2, err)
	}
	if none, at3, _ := ReadConversation("Pi", path, at2); len(none) != 0 || at3 != at2 {
		t.Fatal("read again what was read")
	}
	// The end alone: from the first whole line within the last bytes.
	tail, _, err := ReadConversation("Pi", path, -int64(len(lines[6])+5))
	if err != nil || len(tail) != 1 || tail[0].Kind != "agent" {
		t.Fatalf("tail %+v %v", tail, err)
	}
	// A transcript written anew, shorter, is read from its start.
	_ = os.WriteFile(path, []byte(lines[2]+"\n"), 0o600)
	if again, _, _ := ReadConversation("Pi", path, at2); len(again) != 1 || again[0].Kind != "user" {
		t.Fatalf("rewritten %+v", again)
	}
}
