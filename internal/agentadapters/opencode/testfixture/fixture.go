// Package testfixture builds anonymous local storage fixtures, never a CLI.
package testfixture

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"carrel/internal/agentadapters/opencode"
)

func New(t testing.TB) (*sql.DB, string, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	Exec(t, db, `PRAGMA journal_mode=WAL`)
	for _, table := range []string{"session", "session_v2"} {
		Exec(t, db, "CREATE TABLE "+table+"(id TEXT PRIMARY KEY,directory TEXT,title TEXT,parent_id TEXT,time_created INTEGER,time_updated INTEGER)")
		Exec(t, db, "INSERT INTO "+table+" VALUES('s',?,'fixture',NULL,1000,2000)", root)
	}
	Exec(t, db, `CREATE TABLE session_message(id TEXT PRIMARY KEY,session_id TEXT,type TEXT,seq INTEGER,time_created INTEGER,time_updated INTEGER,data TEXT)`)
	Exec(t, db, `CREATE TABLE message(id TEXT PRIMARY KEY,session_id TEXT,time_created INTEGER,time_updated INTEGER,data TEXT)`)
	Exec(t, db, `CREATE TABLE part(id TEXT PRIMARY KEY,message_id TEXT,session_id TEXT,time_created INTEGER,time_updated INTEGER,data TEXT)`)
	V2(t, db, "u", 1, "user", map[string]any{"text": "first question"})
	V2(t, db, "a", 2, "assistant", map[string]any{"content": []any{map[string]any{"type": "text", "text": "first answer"}}, "model": map[string]any{"id": "fixture-model", "providerID": "fixture-provider"}})
	records, err := opencode.Adapter().Sessions.Index(root)
	if err != nil || len(records) != 1 {
		t.Fatalf("fixture catalog: %v %v", records, err)
	}
	return db, root, records[0].Path
}
func Exec(t testing.TB, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
func V2(t testing.TB, db *sql.DB, id string, seq int, role string, data any) {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	Exec(t, db, "INSERT INTO session_message VALUES(?,'s',?,?,?, ?,?)", id, role, seq, seq*1000, seq*1000, string(b))
}
func Users(t testing.TB, texts ...string) (*sql.DB, string) {
	t.Helper()
	db, _, path := New(t)
	Exec(t, db, "DELETE FROM session_message")
	for i, text := range texts {
		V2(t, db, fmt.Sprint(i), i+1, "user", map[string]string{"text": text})
	}
	return db, path
}
