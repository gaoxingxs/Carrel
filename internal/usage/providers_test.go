package usage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agents"
)

func TestCodeBuddyInclusiveCacheAndSharedResponseID(t *testing.T) {
	root := t.TempDir()
	i := New(agents.Roots{CodeBuddy: root}, "")
	line := `{"type":"function_call","id":"block","timestamp":1794889124363,"sessionId":"session","cwd":"/project","providerData":{"messageId":"response","model":"hy4-flash-free","rawUsage":{"prompt_tokens":100,"completion_tokens":20,"prompt_cache_hit_tokens":70,"prompt_cache_write_tokens":10,"completion_tokens_details":{"reasoning_tokens":5}}},"message":{"usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":70}}}` + "\n"
	write(t, filepath.Join(root, "projects", "p", "s.jsonl"), line+line)
	s := i.Scan(context.Background())
	if len(s.Events) != 1 || s.Events[0].Tokens != (Tokens{Input: 20, Output: 20, CacheRead: 70, CacheWrite: 10, Reasoning: 5}) {
		t.Fatalf("CodeBuddy normalization: %+v", s)
	}
}

func TestAntigravityFullTranscriptOnlyAndMissingModel(t *testing.T) {
	root := t.TempDir()
	i := New(agents.Roots{Antigravity: root}, "")
	line := `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-17T00:00:00Z","input_tokens":80,"output_tokens":12,"cache_read_tokens":20}` + "\n"
	path := filepath.Join(root, "brain", "s", ".system_generated", "logs")
	write(t, filepath.Join(path, "transcript_full.jsonl"), line+line)
	write(t, filepath.Join(path, "transcript.jsonl"), line)
	write(t, filepath.Join(root, "cache", "last_conversations.json"), `{"/project":"s"}`)
	s := i.Scan(context.Background())
	if len(s.Events) != 1 || s.Events[0].Tokens.Total() != 112 || s.Events[0].Model != "Unknown" || s.Events[0].Cwd != "/project" {
		t.Fatalf("Antigravity: %+v", s)
	}
}

func openCodeFixture(t testing.TB, v2 bool) (*Index, *sql.DB, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;
CREATE TABLE session(id TEXT PRIMARY KEY,directory TEXT);
CREATE TABLE message(id TEXT PRIMARY KEY,session_id TEXT,time_created INTEGER,time_updated INTEGER,data TEXT);
INSERT INTO session VALUES('s','/project');`)
	if err != nil {
		t.Fatal(err)
	}
	if v2 {
		_, err = db.Exec(`CREATE TABLE session_v2(id TEXT PRIMARY KEY,directory TEXT);CREATE TABLE session_message(id TEXT PRIMARY KEY,session_id TEXT,type TEXT,time_created INTEGER,time_updated INTEGER,data TEXT);INSERT INTO session_v2 VALUES('s','/project');`)
		if err != nil {
			t.Fatal(err)
		}
	}
	return New(agents.Roots{OpenCode: root}, t.TempDir()), db, path
}

func ocData(input int) string {
	return fmt.Sprintf(`{"role":"assistant","model":{"id":"local/model"},"tokens":{"input":%d,"output":10,"reasoning":5,"cache":{"read":70,"write":20}},"time":{"created":1794873600000,"completed":1794873601000},"cost":0.05}`, input)
}
func TestOpenCodeV2WALIncrementalCompletionAndDeletion(t *testing.T) {
	i, db, path := openCodeFixture(t, true)
	_, err := db.Exec(`INSERT INTO message VALUES('legacy','s',1,1,?)`, ocData(999))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO session_message VALUES('a','s','assistant',1,1000,?)`, ocData(10))
	if err != nil {
		t.Fatal(err)
	}
	s := i.Scan(context.Background())
	if len(s.Diagnostics) != 0 || len(s.Events) != 1 || s.Events[0].Tokens != (Tokens{Input: 10, Output: 15, CacheRead: 70, CacheWrite: 20, Reasoning: 5}) {
		t.Fatalf("v2: %+v", s)
	}
	i = New(i.Roots, i.CacheDir)
	s = i.Scan(context.Background())
	if s.Stats.Bytes != 0 {
		t.Fatal("unchanged db was queried")
	}
	// New row is still incomplete; a later update with the same timestamp
	// must be reconsidered. The overlap protects cursor ties.
	_, err = db.Exec(`INSERT INTO session_message VALUES('b','s','assistant',2,2000,'{"tokens":{"input":20},"time":{"created":1794873600000}}')`)
	if err != nil {
		t.Fatal(err)
	}
	s = i.Scan(context.Background())
	if len(s.Events) != 1 {
		t.Fatal("unfinished response counted")
	}
	_, err = db.Exec(`UPDATE session_message SET data=? WHERE id='b'`, ocData(20))
	if err != nil {
		t.Fatal(err)
	}
	s = i.Scan(context.Background())
	if len(s.Events) != 2 {
		t.Fatalf("WAL update lost: %+v", s)
	}
	_, err = db.Exec(`DELETE FROM session_message WHERE id='a'`)
	if err != nil {
		t.Fatal(err)
	}
	s = i.Scan(context.Background())
	if len(s.Events) != 1 {
		t.Fatal("deleted request retained")
	}
	ro, err := sql.Open("sqlite", sqliteURI(path))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err = ro.Exec(`DELETE FROM session_message`); err == nil {
		t.Fatal("source connection allows writes")
	}
}

func TestOpenCodeV1AndCompactionV2(t *testing.T) {
	i, db, _ := openCodeFixture(t, false)
	if _, err := db.Exec(`INSERT INTO message VALUES('a','s',1,1000,?)`, ocData(10)); err != nil {
		t.Fatal(err)
	}
	s := i.Scan(context.Background())
	if len(s.Events) != 1 {
		t.Fatalf("v1: %+v", s)
	}
	e, err := openCodeEvent("compaction", "s", "/project", time.Now().UnixMilli(), []byte(`{"role":"compaction","status":"completed","modelID":"m","tokens":{"input":10,"output":3,"reasoning":2}}`))
	if err != nil || e == nil || e.Tokens.Total() != 15 {
		t.Fatal(e, err)
	}
}

func TestOpenCodeRestoredClockAndCorrectedUsage(t *testing.T) {
	i, db, _ := openCodeFixture(t, true)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(input int64, count int) {
		t.Helper()
		s := i.Scan(context.Background())
		if len(s.Diagnostics) != 0 || len(s.Events) != count || count > 0 && s.Events[0].Tokens.Input != input {
			t.Fatalf("incorrect database snapshot: %+v", s)
		}
	}
	exec(`INSERT INTO session_message VALUES('a','s','assistant',1,10000,?)`, ocData(10))
	check(10, 1)
	// Restore an older backup while retaining the same message identity.
	exec(`UPDATE session_message SET time_updated=1000,data=?`, ocData(25))
	check(25, 1)
	exec(`UPDATE session_message SET time_updated=2000,data='{"tokens":{"input":0},"time":{"completed":1}}'`)
	check(0, 0)
	exec(`UPDATE session_message SET time_updated=3000,data=?`, ocData(30))
	check(30, 1)
	// An orphaned message must not retain usage after its session is removed.
	exec(`DELETE FROM session_v2`)
	check(0, 0)
}

func TestReadOnlyDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.db")
	db, err := sql.Open("sqlite", sqliteURI(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Ping(); err == nil {
		t.Fatal("missing source created")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("source path created")
	}
}
