package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"carrel/internal/agentadapters/opencode"
	"carrel/internal/agentadapters/opencode/testfixture"
)

func scanStored(t *testing.T, r *ChatIndex) []ChatRef {
	t.Helper()
	var out []ChatRef
	for {
		refs, _, more, err := r.Scan(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, refs...)
		if !more {
			return out
		}
	}
}
func TestOpenCodeMutableChatAndReceipts(t *testing.T) {
	db, root, path := testfixture.New(t)
	ctx := context.Background()
	r := ChatIndex{Agent: "OpenCode", Path: path}
	refs := scanStored(t, &r)
	if len(refs) != 2 || refs[0].Kind != "user" || refs[1].Kind != "agent" || r.Status.Model != "fixture-model" {
		t.Fatalf("refs/context: %+v %+v", refs, r.Status)
	}
	if m, err := r.Read(refs[1]); err != nil || m.Text != "first answer" {
		t.Fatalf("lazy read: %+v %v", m, err)
	}
	before := r.BytesRead
	if refs, reset, more, err := r.Scan(ctx); err != nil || len(refs) != 0 || reset || more || r.BytesRead != before {
		t.Fatalf("idle: %v %v %v %v", refs, reset, more, err)
	}
	phone := ConversationReader{Agent: r.Agent, Path: path}
	if entries, reset, err := phone.Scan(256 << 10); err != nil || !reset || len(entries) != 2 {
		t.Fatalf("phone: %v %v %v", entries, reset, err)
	}
	receipt := ChatReceipt{Agent: r.Agent, Path: path}
	if err := receipt.Mark(); err != nil {
		t.Fatal(err)
	}
	if ok, err := receipt.Find("first question"); ok || err != nil {
		t.Fatal("old user confirmed", ok, err)
	}
	testfixture.V2(t, db, "u2", 3, "user", map[string]string{"text": "first question"})
	if ok, err := receipt.Find("first question"); !ok || err != nil {
		t.Fatal("new user unconfirmed", ok, err)
	}
	testfixture.Exec(t, db, `UPDATE session_message SET data='{"content":[{"type":"text","text":"corrected answer"}]}',time_updated=4000 WHERE id='a'`)
	refs = scanStored(t, &r)
	if len(refs) != 3 {
		t.Fatal(refs)
	}
	if m, err := r.Read(refs[1]); err != nil || m.Text != "corrected answer" {
		t.Fatal(m, err)
	}
	if r.BytesRead-before > 1500 {
		t.Fatalf("unchanged bodies reread: %d", r.BytesRead-before)
	}
	if entries, reset, err := phone.Scan(256 << 10); err != nil || !reset || len(entries) != 3 || entries[1].Text != "corrected answer" {
		t.Fatalf("phone rewrite: %+v %v %v", entries, reset, err)
	}
	checkpoint := r.Checkpoint()
	// Another conversation's WAL update must not invalidate this checkpoint.
	testfixture.Exec(t, db, `INSERT INTO session_message VALUES('elsewhere','other','user',1,1,1,'{"text":"unrelated"}')`)
	if entries, reset, err := phone.Scan(256 << 10); err != nil || reset || len(entries) != 0 {
		t.Fatalf("unrelated WAL reread: %v %v %v", entries, reset, err)
	}
	restored := ChatIndex{Agent: r.Agent, Path: path}
	restored.Restore(checkpoint)
	if refs, reset, more, err := restored.Scan(ctx); err != nil || reset || more || len(refs) > 0 {
		t.Fatalf("restore: %v %v %v %v", refs, reset, more, err)
	}
	testfixture.Exec(t, db, "DELETE FROM session_message WHERE id='a'")
	if refs := scanStored(t, &r); len(refs) != 2 {
		t.Fatalf("deletion: %+v", refs)
	}
	// A V1-only session remains discoverable next to the V2 copy of s.
	testfixture.Exec(t, db, "INSERT INTO session VALUES('legacy',?,'legacy',NULL,1,2)", root)
	testfixture.Exec(t, db, `INSERT INTO message VALUES('legacy-user','legacy',1,1,'{"role":"user"}')`)
	testfixture.Exec(t, db, `INSERT INTO part VALUES('p','legacy-user','legacy',1,1,'{"type":"text","text":"legacy question"}')`)
	records, err := opencode.Adapter().Sessions.Index(root)
	if err != nil || len(records) != 2 {
		t.Fatalf("coexistence: %v %v", records, err)
	}
	legacy := ChatIndex{Agent: r.Agent, Path: records[1].Path}
	if refs := scanStored(t, &legacy); len(refs) != 1 || refs[0].Preview != "legacy question" {
		t.Fatal(refs)
	}
	testfixture.Exec(t, db, `UPDATE part SET data='{"type":"text","text":"revised legacy"}',time_updated=2 WHERE id='p'`)
	if refs := scanStored(t, &legacy); len(refs) != 1 || refs[0].Preview != "revised legacy" {
		t.Fatal(refs)
	}
}

func BenchmarkOpenCodeIdle(b *testing.B) {
	_, _, path := testfixture.New(b)
	r := ChatIndex{Agent: "OpenCode", Path: path}
	_, _, _, err := r.Scan(context.Background())
	if err != nil {
		b.Fatal(err)
	}
	before := r.BytesRead
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, _, _, err := r.Scan(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if r.BytesRead != before {
		b.Fatal("idle read bodies")
	}
}

func TestOpenCodeReadOnlyLimitsAndCancellation(t *testing.T) {
	db, root, path := testfixture.New(t)
	readOnly, err := sql.Open("sqlite", opencode.SQLiteURI(filepath.Join(root, "opencode.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	if _, err = readOnly.Exec("DELETE FROM session_message"); err == nil {
		t.Fatal("provider connection was writable")
	}
	testfixture.V2(t, db, "large", 3, "assistant", map[string]string{"text": strings.Repeat("x", chatRecordLimit+1)})
	testfixture.V2(t, db, "after", 4, "user", map[string]string{"text": "after oversized record"})
	r := ChatIndex{Agent: "OpenCode", Path: path}
	refs := scanStored(t, &r)
	if len(refs) != 4 || refs[2].Kind != "large" || refs[3].Preview != "after oversized record" {
		t.Fatalf("oversized record blocked later messages: %+v", refs)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fresh := ChatIndex{Agent: "OpenCode", Path: path}
	if _, _, _, err := fresh.Scan(ctx); err == nil {
		t.Fatal("ignored cancellation")
	}
}
func TestOpenCodeToolContextAndPrivateRecords(t *testing.T) {
	db, _, path := testfixture.New(t)
	tool := map[string]any{"type": "tool", "id": "call-1", "name": "shell", "state": map[string]any{"status": "completed", "input": map[string]string{"command": "go test ./..."}, "content": []any{map[string]string{"type": "text", "text": "passed"}}}}
	testfixture.V2(t, db, "tool", 3, "assistant", map[string]any{"content": []any{map[string]string{"type": "reasoning", "text": "private reasoning"}, tool}, "tokens": map[string]any{"input": 100, "cache": map[string]int{"read": 50}}, "time": map[string]int{"completed": 4000}, "finish": "tool-calls"})
	testfixture.V2(t, db, "sys", 4, "system", map[string]string{"text": "private system"})
	testfixture.V2(t, db, "idle", 5, "idle", map[string]string{"outcome": "succeeded"})
	r := ChatIndex{Agent: "OpenCode", Path: path}
	refs := scanStored(t, &r)
	if len(refs) != 4 || refs[2].CallID != "call-1" || refs[3].CallID != "call-1" || r.Status.Used != 150 {
		t.Fatalf("tools: %+v %+v", refs, r.Status)
	}
	activity := ActivityReader{Agent: r.Agent, Path: path}
	if err := activity.Scan(context.Background()); err != nil || activity.Value.State != "finished" {
		t.Fatal(activity.Value, err)
	}
	before := activity.BytesRead
	if err := activity.Scan(context.Background()); err != nil || activity.BytesRead != before {
		t.Fatal("activity reread", err)
	}
}
func TestAntigravityChatAndReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	lines := []string{
		`{"step_index":0,"type":"USER_INPUT","source":"USER_EXPLICIT","content":"<USER_REQUEST>你好\nworld</USER_REQUEST><ADDITIONAL_METADATA>private</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"type":"SYSTEM_MESSAGE","content":"private system"}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","status":"DONE","model":"fixture","input_tokens":20,"cache_read_tokens":10,"thinking":"private thinking","content":"reply","tool_calls":[{"name":"run_command","args":{"CommandLine":"go test"}}]}`,
		`{"step_index":3,"type":"GENERIC","status":"ERROR","content":"output","error":"failed"}`,
	}
	writeFixture(t, path, strings.Join(lines, "\n")+"\n")
	r := ChatIndex{Agent: "Antigravity CLI", Path: path}
	refs := scanStored(t, &r)
	if len(refs) != 4 || refs[0].Preview != "你好 world" || refs[2].CallID != "" || refs[3].Kind != "result" || !refs[3].Error || r.Status.Used != 30 {
		t.Fatalf("agy: %+v %+v", refs, r.Status)
	}
	for _, ref := range refs {
		m, err := r.Read(ref)
		if err != nil || strings.Contains(m.Text, "private") {
			t.Fatalf("leak: %+v %v", m, err)
		}
	}
	receipt := ChatReceipt{Agent: r.Agent, Path: path}
	if err := receipt.Mark(); err != nil {
		t.Fatal(err)
	}
	if ok, err := receipt.Find("你好 world"); ok || err != nil {
		t.Fatal(ok, err)
	}
	var u map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &u)
	u["step_index"] = 4
	b, _ := json.Marshal(u)
	writeFixture(t, path, strings.Join(lines, "\n")+"\n"+string(b)+"\n")
	if ok, err := receipt.Find("你好 world"); !ok || err != nil {
		t.Fatal(ok, err)
	}
}
