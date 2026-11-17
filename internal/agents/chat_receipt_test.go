package agents

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChatReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	old := `{"type":"user","message":{"role":"user","content":"same text"}}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	r := ChatReceipt{Agent: "Claude Code", Path: path, Offset: int64(len(old))}
	if ok, err := r.Find("same text"); ok || err != nil {
		t.Fatal("matched a message written before the send", ok, err)
	}
	appendLine := func(s string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err = f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	// A record is read only once it is complete.
	queued := `{"type":"queue-operation","operation":"enqueue","content":"same text\n"}`
	appendLine(queued[:20])
	if ok, _ := r.Find("same text"); ok {
		t.Fatal("matched a partial record")
	}
	appendLine(queued[20:] + "\n")
	if ok, err := r.Find("same text"); !ok || err != nil {
		t.Fatal("queued input not accepted as a receipt", err)
	}
	appendLine(`{"type":"user","isSidechain":true,"message":{"role":"user","content":"next"}}` + "\n")
	if ok, _ := r.Find("next"); ok {
		t.Fatal("subagent prompt accepted")
	}
	appendLine(`{"type":"user","message":{"role":"user","content":"next"}}` + "\n")
	if ok, _ := r.Find("next"); !ok {
		t.Fatal("user message not accepted")
	}
	missing := ChatReceipt{Agent: "Codex", Path: filepath.Join(t.TempDir(), "new.jsonl")}
	if ok, err := missing.Find("x"); ok || err != nil {
		t.Fatal("missing transcript", ok, err)
	}
}
