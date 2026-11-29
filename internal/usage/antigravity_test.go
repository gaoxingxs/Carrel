package usage

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
)

func pv(k, n uint64) []byte { b := binary.AppendUvarint(nil, k<<3); return binary.AppendUvarint(b, n) }
func pb(k uint64, b []byte) []byte {
	out := binary.AppendUvarint(nil, k<<3|2)
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}
func join(b ...[]byte) []byte {
	var out []byte
	for _, v := range b {
		out = append(out, v...)
	}
	return out
}
func fixtureCall(id string, step uint64) []byte {
	u := join(pv(2, 100), pv(3, 120), pv(9, 30), pv(10, 100), pb(11, []byte(id)))
	cm := join(pb(4, u), pb(19, []byte("test-model")), pb(11, pv(1, 1)), pb(12, pv(1, 2)))
	return join(pb(1, cm), pb(2, binary.AppendUvarint(nil, step)), pb(4, []byte("execution")))
}
func fixtureDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{`PRAGMA journal_mode=WAL`, `CREATE TABLE steps(idx INTEGER,metadata BLOB)`, `CREATE TABLE gen_metadata(data BLOB)`} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func insertCall(t *testing.T, db *sql.DB, id string, idx uint64, at time.Time) {
	t.Helper()
	meta := join(pb(1, pv(1, uint64(at.Unix()))), pb(12, []byte("execution")))
	if _, err := db.Exec(`INSERT INTO steps VALUES(?,?)`, idx, meta); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO gen_metadata VALUES(?)`, fixtureCall(id, idx)); err != nil {
		t.Fatal(err)
	}
}
func TestAntigravityDBMidnightDedupAndWAL(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "antigravity-cli")
	desk := filepath.Join(root, "antigravity")
	db := fixtureDB(t, filepath.Join(cli, "conversations", "one.db"))
	other := fixtureDB(t, filepath.Join(desk, "conversations", "copy.db"))
	at := time.Date(2026, 11, 27, 23, 59, 0, 0, time.UTC)
	insertCall(t, db, "first", 1, at)
	insertCall(t, other, "first", 1, at)
	i := NewAntigravity(cli, t.TempDir())
	s := i.Scan(t.Context())
	if len(s.Events) != 1 || len(s.Diagnostics) != 0 {
		t.Fatalf("snapshot: %+v", s)
	}
	if s.Events[0].Sources != SourceCLI|SourceDesktop || s.Events[0].Tokens.Output != 130 {
		t.Fatal(s.Events)
	}
	warm := i.Scan(t.Context())
	if warm.Stats.Bytes != 0 || warm.Stats.Changed != 0 {
		t.Fatalf("warm read: %+v", warm.Stats)
	}
	insertCall(t, db, "second", 2, at.Add(2*time.Minute))
	s = i.Scan(t.Context())
	if len(s.Events) != 2 {
		t.Fatal(s)
	}
	r := Daily(s.Events, at.AddDate(0, 0, 1), SourceCLI)
	if r.Total.Requests != 1 || r.Timing.Samples != 1 || r.Total.Tokens.Output != 130 {
		t.Fatal(r)
	}
	// Malformed updates never replace the last valid snapshot.
	if _, err := db.Exec(`INSERT INTO gen_metadata VALUES(?)`, []byte{0xff}); err != nil {
		t.Fatal(err)
	}
	s = i.Scan(t.Context())
	if len(s.Events) != 2 || len(s.Diagnostics) == 0 {
		t.Fatal(s)
	}
}
func TestAntigravityDBPrecedesTranscript(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "antigravity-cli")
	db := fixtureDB(t, filepath.Join(cli, "conversations", "one.db"))
	at := time.Now()
	insertCall(t, db, "first", 1, at)
	p := filepath.Join(cli, "brain", "one", "transcript_full.jsonl")
	os.MkdirAll(filepath.Dir(p), 0700)
	os.WriteFile(p, []byte(`{"type":"PLANNER_RESPONSE","status":"DONE","step_index":1,"created_at":"2026-11-27T01:00:00Z","input_tokens":300,"output_tokens":100}`+"\n"), 0600)
	s := NewAntigravity(cli, "").Scan(t.Context())
	if len(s.Events) != 1 || s.Events[0].Tokens.Input != 100 {
		t.Fatal(s)
	}
}

// The adapter-backed transcript and the new database accounting must keep the
// same session attribution, including after restoring the shared usage cache.
func TestAntigravityAdapterCacheAndDatabaseHandoff(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "antigravity-cli")
	cache := t.TempDir()
	write(t, filepath.Join(cli, "brain", "one", "transcript_full.jsonl"), `{"type":"PLANNER_RESPONSE","status":"DONE","step_index":1,"created_at":"2026-11-27T01:00:00Z","input_tokens":300,"output_tokens":100}`+"\n")
	write(t, filepath.Join(cli, "cache", "last_conversations.json"), `{"/project":"one"}`)
	roots := agents.Roots{Antigravity: cli}
	index := New(roots, cache)
	check := func(s Snapshot, input int64, cached bool) {
		t.Helper()
		if len(s.Diagnostics) != 0 || len(s.Events) != 1 {
			t.Fatalf("snapshot: %+v", s)
		}
		e := s.Events[0]
		if e.Sources != SourceCLI || e.Session != "one" || e.Cwd != "/project" || e.Tokens.Input != input {
			t.Fatalf("attribution changed: %+v", e)
		}
		if cached && (s.Stats.Bytes != 0 || s.Stats.Changed != 0) {
			t.Fatalf("cached source reread: %+v", s.Stats)
		}
	}
	check(index.Scan(t.Context()), 300, false)
	index = New(roots, cache)
	check(index.Scan(t.Context()), 300, true)
	db := fixtureDB(t, filepath.Join(cli, "conversations", "one.db"))
	insertCall(t, db, "first", 1, time.Date(2026, 11, 27, 1, 0, 0, 0, time.UTC))
	check(index.Scan(t.Context()), 100, false)
	s := New(roots, cache).Scan(t.Context())
	check(s, 100, true)
	if s.Events[0].TTFT != time.Second || s.Events[0].Streaming != 2*time.Second {
		t.Fatalf("cached timing lost: %+v", s.Events[0])
	}
}

func TestAntigravityMalformedAndMissingTime(t *testing.T) {
	for _, b := range [][]byte{{0}, {10, 255}, {8, 255}, {15}, {10, 9, 1}} {
		if _, err := parsePB(b); err == nil {
			t.Fatalf("accepted %x", b)
		}
	}
	if _, err := antigravityEvent(fixtureCall("a", 1), "s", nil, nil); err == nil {
		t.Fatal("missing timestamp accepted")
	}
	steps := map[uint64]time.Time{1: time.Now()}
	a, err := antigravityEvent(fixtureCall("", 1), "s", steps, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := antigravityEvent(fixtureCall("", 1), "another", steps, nil)
	if err != nil || a.Key == b.Key {
		t.Fatal("fallback collides across sessions")
	}
}

func TestDailySourceAndTiming(t *testing.T) {
	at := time.Now()
	events := []Event{
		{Time: at, Tokens: Tokens{Output: 200}, Sources: SourceCLI, TTFT: time.Second, Streaming: time.Second, Session: "a"},
		{Time: at, Tokens: Tokens{Output: 400}, Sources: SourceDesktop, TTFT: time.Second, Streaming: time.Second, Session: "b"},
		{Time: at, Tokens: Tokens{Output: 20}, Sources: SourceCLI, Streaming: time.Millisecond, Session: "a"},
	}
	r := Daily(events, at, SourceCLI)
	if r.Total.Requests != 2 || r.Sessions != 1 || r.Timing.Median != 100 || r.Timing.Samples != 1 || len(r.Trend) != 7 {
		t.Fatal(r)
	}
}

func TestLiveAntigravityAccounting(t *testing.T) {
	if os.Getenv("CARREL_TEST_LOCAL_USAGE") != "1" {
		t.Skip("opt-in local accounting only")
	}
	root, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	i := NewAntigravity(filepath.Join(root, ".gemini", "antigravity-cli"), t.TempDir())
	s := i.Scan(t.Context())
	t.Logf("cold=%s files=%d calls=%d bytes=%d diagnostics=%d", s.Stats.Elapsed, s.Stats.Files, len(s.Events), s.Stats.Bytes, len(s.Diagnostics))
	for _, d := range s.Diagnostics {
		t.Log(d.Message)
	}
	for p, st := range i.files {
		if strings.HasSuffix(p, ".db") {
			stamp, _ := dbFingerprint(p)
			if stamp != st.DBStamp {
				t.Logf("fingerprint changed: %s -> %s", st.DBStamp, stamp)
			}
		}
	}
	if len(s.Events) == 0 {
		t.Fatal("no local calls")
	}
	s = i.Scan(t.Context())
	t.Logf("warm=%s changed=%d bytes=%d diagnostics=%d", s.Stats.Elapsed, s.Stats.Changed, s.Stats.Bytes, len(s.Diagnostics))
	s = i.Scan(t.Context())
	t.Logf("warm2=%s changed=%d bytes=%d", s.Stats.Elapsed, s.Stats.Changed, s.Stats.Bytes)
}
