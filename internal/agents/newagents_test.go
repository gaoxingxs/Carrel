package agents

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCatalogReadsCodeBuddyTranscripts(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	roots := Roots{CodeBuddy: filepath.Join(root, "codebuddy")}
	esc := strings.ReplaceAll(cwd, `\`, `\\`)
	lines := []string{
		// A slash command's output names nothing; the summary of the
		// first message is that message cut short.
		`{"timestamp":1794792379000,"type":"message","role":"user","content":[{"type":"input_text","text":"<local-command-stdout>ok</local-command-stdout>"}],"providerData":{"skipRun":true},"sessionId":"cb-1","cwd":"` + esc + `"}`,
		`{"timestamp":1794792379100,"type":"summary","summary":"部署方…","providerData":{"source":"initial-user-message"},"sessionId":"cb-1"}`,
		`{"timestamp":1794792379609,"type":"message","role":"user","content":[{"type":"input_text","text":"看下这个项目怎么部署"}],"sessionId":"cb-1","cwd":"` + esc + `"}`,
	}
	path := filepath.Join(roots.CodeBuddy, "projects", "project", "cb-1.jsonl")
	writeFixture(t, path, strings.Join(lines, "\n")+"\n")
	writeFixture(t, filepath.Join(roots.CodeBuddy, "projects", "project", "cb-1", "subagents", "agent-x.jsonl"), lines[2]+"\n")
	// A session that only ran a slash command is not listed.
	writeFixture(t, filepath.Join(roots.CodeBuddy, "projects", "project", "cb-2.jsonl"), strings.ReplaceAll(lines[0], "cb-1", "cb-2")+"\n")
	c := New(roots, "")
	items, err := c.Scan(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("catalog %+v %v", items, err)
	}
	r := items[0]
	if r.Agent != "CodeBuddy Code" || r.ID != "cb-1" || r.Cwd != cwd || r.Title != "看下这个项目怎么部署" || !r.Created.Equal(time.UnixMilli(1794792379000)) {
		t.Fatalf("record %+v", r)
	}
	// A subagent's session named in a line, or another that comes later,
	// does not make the transcript another conversation.
	writeFixture(t, path, strings.Join(lines, "\n")+"\n"+`{"type":"message","role":"assistant","sessionId":"agent-7dd1","cwd":"`+esc+`"}`+"\n"+`{"type":"message","role":"assistant","sessionId":"cb-other","cwd":"`+esc+`"}`+"\n")
	if items, _ = c.Scan(context.Background()); len(items) != 1 || items[0].ID != "cb-1" {
		t.Fatalf("session changed: %+v", items)
	}
	// The title the agent gives it, appended later, replaces the message.
	writeFixture(t, path, strings.Join(lines, "\n")+"\n"+`{"type":"ai-title","aiTitle":"查看部署方式","sessionId":"cb-1","cwd":"`+esc+`"}`+"\n")
	if items, _ = c.Scan(context.Background()); len(items) != 1 || items[0].Title != "查看部署方式" {
		t.Fatalf("ai title: %+v", items)
	}
}

func TestCatalogReadsAntigravityIndex(t *testing.T) {
	root := t.TempDir()
	agy := filepath.Join(root, "antigravity-cli")
	work := filepath.Join(root, "work")
	uri := "file:///" + strings.TrimPrefix(filepath.ToSlash(work), "/")
	writeFixture(t, filepath.Join(agy, "cache", "conversation_metadata.json"), `{"conversations":{
		"c-named":{"summary":{"ID":"c-named","Title":"","Preview":"改一下讲稿","NumSteps":2,"UpdatedAt":"2026-11-11T02:09:43Z","WorkspaceURIs":["`+uri+`"]},"last_modified_time":"2026-11-11T10:11:41+08:00"},
		"c-empty":{"summary":{"ID":"c-empty","NumSteps":0,"WorkspaceURIs":["`+uri+`"]}},
		"c-gone":{"summary":{"ID":"c-gone","Preview":"已删除","NumSteps":3,"WorkspaceURIs":["`+uri+`"]}},
		"c-internal":{"summary":{"ID":"c-internal","Preview":"x","NumSteps":1,"WorkspaceURIs":["`+uri+`"]},"is_internal":true}}}`)
	for _, id := range []string{"c-named", "c-empty", "c-internal", "c-late"} {
		writeFixture(t, filepath.Join(agy, "conversations", id+".db"), "SQLite format 3")
	}
	// A conversation the index has yet to list: its folder from the last
	// opened, its words from its transcript.
	writeFixture(t, filepath.Join(agy, "cache", "last_conversations.json"), `{"`+strings.ReplaceAll(work, `\`, `\\`)+`":"c-late"}`)
	writeFixture(t, filepath.Join(agy, "brain", "c-late", ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"type":"USER_INPUT","created_at":"2026-11-11T02:12:49Z","content":"<USER_REQUEST>\n看下这个 PPT\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nlocal time\n</ADDITIONAL_METADATA>"}`+"\n")
	c := New(Roots{Antigravity: agy}, "")
	items, err := c.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Record{}
	for _, r := range items {
		got[r.ID] = r
	}
	if len(got) != 2 {
		t.Fatalf("conversations %+v", items)
	}
	if r := got["c-named"]; r.Agent != "Antigravity CLI" || r.Cwd != work || r.Title != "改一下讲稿" || r.Path != "" {
		t.Fatalf("indexed %+v", r)
	}
	if r := got["c-late"]; r.Cwd != work || r.Title != "看下这个 PPT" || !r.Created.Equal(time.Date(2026, 11, 11, 2, 12, 49, 0, time.UTC)) {
		t.Fatalf("not yet indexed %+v", r)
	}
	full := filepath.Join(agy, "brain", "c-late", ".system_generated", "logs", "transcript_full.jsonl")
	writeFixture(t, full, `{"step_index":0,"type":"USER_INPUT","content":"full request"}`+"\n")
	items, _ = c.Scan(context.Background())
	for _, r := range items {
		if r.ID == "c-late" && r.Path != full {
			t.Fatalf("full transcript not preferred: %+v", r)
		}
	}
	if !(Roots{Antigravity: agy}).antigravityFile(filepath.Join(agy, "conversations", "c-named.db-wal")) || (Roots{Antigravity: agy}).antigravityFile(filepath.Join(agy, "brain", "x")) {
		t.Fatal("antigravity changes misread")
	}
}

func TestWorkspacePath(t *testing.T) {
	if p := workspacePath([]string{"not a uri", "https://x/y"}); p != "" {
		t.Fatalf("non-file uri gave %q", p)
	}
	if filepath.Separator == '\\' {
		if p := workspacePath([]string{"file:///D:/dev/code/DevLens"}); p != `D:\dev\code\DevLens` {
			t.Fatalf("drive: %q", p)
		}
		if p := workspacePath([]string{"file:///D:/dev/%E4%B8%AD%E6%96%87"}); p != `D:\dev\中文` {
			t.Fatalf("escaped: %q", p)
		}
	} else if p := workspacePath([]string{"file:///home/me/x"}); p != "/home/me/x" {
		t.Fatalf("unix: %q", p)
	}
}
