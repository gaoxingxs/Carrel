package opencode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/agentapi"
)

const locatorSeparator = "#carrel-session="
const recordLimit = 16 << 20

func locator(path, version, id string) string {
	return path + locatorSeparator + version + ":" + url.QueryEscape(id)
}
func location(path string) (db, version, id string, err error) {
	i := strings.LastIndex(path, locatorSeparator)
	if i < 0 {
		return "", "", "", errors.New("invalid OpenCode conversation locator")
	}
	db = path[:i]
	version, encoded, ok := strings.Cut(path[i+len(locatorSeparator):], ":")
	id, err = url.QueryUnescape(encoded)
	if !ok || id == "" || (version != "v1" && version != "v2") {
		err = errors.New("invalid OpenCode conversation locator")
	}
	return
}
func tables(version string) (string, string) {
	if version == "v2" {
		return "session_v2", "session_message"
	}
	return "session", "message"
}
func openTranscript(ctx context.Context, path string) (*sql.DB, context.Context, context.CancelFunc, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	db, err := sql.Open("sqlite", SQLiteURI(path))
	if err != nil {
		cancel()
		return nil, ctx, func() {}, err
	}
	db.SetMaxOpenConns(1)
	return db, ctx, func() { db.Close(); cancel() }, nil
}
func transcript() *agentapi.Transcript {
	return &agentapi.Transcript{Fingerprint: func(path string) (string, error) {
		db, _, _, err := location(path)
		if err != nil {
			return "", err
		}
		return dbFingerprint(db)
	}, Index: transcriptIndex, Read: transcriptRead, Mark: transcriptMark, Receipt: transcriptReceipt}
}
func transcriptIndex(ctx context.Context, path string) (out []agentapi.TranscriptRecord, err error) {
	file, version, id, err := location(path)
	if err != nil {
		return nil, err
	}
	db, ctx, close, err := openTranscript(ctx, file)
	if err != nil {
		return nil, err
	}
	defer close()
	sessions, messages := tables(version)
	var exists int
	if err = db.QueryRowContext(ctx, "SELECT 1 FROM "+sessions+" WHERE id=?", id).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	query := "SELECT m.id, CAST(m.time_updated AS TEXT) FROM " + messages + " m WHERE m.session_id=? ORDER BY m.seq,m.id"
	if version == "v1" {
		query = `SELECT m.id, CAST(m.time_updated AS TEXT)||':'||COALESCE((SELECT group_concat(p.id||':'||p.time_updated) FROM part p WHERE p.message_id=m.id),'') FROM message m WHERE m.session_id=? ORDER BY m.time_created,m.id`
	}
	rows, err := db.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r agentapi.TranscriptRecord
		if err = rows.Scan(&r.Key, &r.Version); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type envelope struct {
	ID, Role string
	At       int64
	V2       bool
	Data     json.RawMessage
	Parts    []json.RawMessage
}

func transcriptRead(ctx context.Context, path, key string) ([]byte, error) {
	file, version, id, err := location(path)
	if err != nil {
		return nil, err
	}
	db, ctx, close, err := openTranscript(ctx, file)
	if err != nil {
		return nil, err
	}
	defer close()
	_, messages := tables(version)
	role := "json_extract(data,'$.role')"
	if version == "v2" {
		role = "type"
	}
	e := envelope{ID: key, V2: version == "v2"}
	var data string
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, "SELECT "+role+",time_created,substr(CAST(data AS BLOB),1,?) FROM "+messages+" WHERE session_id=? AND id=?", recordLimit+1, id, key).Scan(&e.Role, &e.At, &data); err != nil {
		return nil, err
	}
	if len(data) > recordLimit {
		return nil, agentapi.ErrTranscriptTooLarge
	}
	e.Data = json.RawMessage(data)
	if version == "v1" {
		rows, err := tx.QueryContext(ctx, "SELECT substr(CAST(data AS BLOB),1,?) FROM part WHERE session_id=? AND message_id=? ORDER BY time_created,id", recordLimit+1, id, key)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		size := len(data)
		for rows.Next() {
			if err = rows.Scan(&data); err != nil {
				return nil, err
			}
			size += len(data)
			if size > recordLimit {
				return nil, agentapi.ErrTranscriptTooLarge
			}
			e.Parts = append(e.Parts, json.RawMessage(data))
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return json.Marshal(e)
}
func transcriptMark(ctx context.Context, path string) (int64, error) {
	file, version, id, err := location(path)
	if err != nil {
		return 0, err
	}
	db, ctx, close, err := openTranscript(ctx, file)
	if err != nil {
		return 0, err
	}
	defer close()
	_, messages := tables(version)
	var mark int64
	err = db.QueryRowContext(ctx, "SELECT COALESCE(MAX(rowid),0) FROM "+messages+" WHERE session_id=?", id).Scan(&mark)
	return mark, err
}
func transcriptReceipt(ctx context.Context, path string, mark int64, want string) (bool, error) {
	file, version, id, err := location(path)
	if err != nil {
		return false, err
	}
	db, ctx, close, err := openTranscript(ctx, file)
	if err != nil {
		return false, err
	}
	defer close()
	_, messages := tables(version)
	role := "json_extract(data,'$.role')"
	if version == "v2" {
		role = "type"
	}
	rows, err := db.QueryContext(ctx, "SELECT id FROM "+messages+" WHERE session_id=? AND rowid>? AND "+role+"='user' ORDER BY rowid LIMIT 64", id, mark)
	if err != nil {
		return false, err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return false, err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	for _, key := range keys {
		b, err := transcriptRead(ctx, path, key)
		if err != nil {
			return false, err
		}
		var texts []string
		for _, m := range decode(b, nil, false) {
			if m.Kind == "user" {
				texts = append(texts, m.Text)
			}
		}
		if strings.Join(strings.Fields(strings.Join(texts, "\n")), " ") == want {
			return true, nil
		}
	}
	return false, nil
}

func sessions() *agentapi.Sessions {
	return &agentapi.Sessions{Index: sessionIndex, Watch: func(root string) []string { return []string{root} }, IndexFile: func(root, path string) bool {
		return path == filepath.Join(root, "opencode.db") || path == filepath.Join(root, "opencode.db-wal")
	}}
}
func sessionIndex(root string) ([]agentapi.Record, error) {
	file := filepath.Join(root, "opencode.db")
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return nil, nil
	}
	db, ctx, close, err := openTranscript(context.Background(), file)
	if err != nil {
		return nil, err
	}
	defer close()
	var out []agentapi.Record
	for _, version := range []string{"v2", "v1"} {
		sessions, messages := tables(version)
		var exists int
		if err = db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN (?,?)", sessions, messages).Scan(&exists); err != nil {
			return nil, err
		}
		if exists != 2 {
			continue
		}
		rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT s.id,s.directory,COALESCE(s.title,''),s.time_created,s.time_updated FROM %s s WHERE s.parent_id IS NULL AND EXISTS(SELECT 1 FROM %s m WHERE m.session_id=s.id)`, sessions, messages))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			r := agentapi.Record{Agent: "OpenCode"}
			var created, updated int64
			if err = rows.Scan(&r.ID, &r.Cwd, &r.Title, &created, &updated); err != nil {
				rows.Close()
				return nil, err
			}
			r.Created = time.UnixMilli(created)
			r.Updated = time.UnixMilli(updated)
			r.Path = locator(file, version, r.ID)
			out = append(out, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	// Migration can leave the same ID in both schemas. Prefer V2 only for
	// that ID; V1-only history remains visible and resumable.
	seen := map[string]bool{}
	unique := out[:0]
	for _, r := range out {
		if !seen[r.ID] {
			unique = append(unique, r)
			seen[r.ID] = true
		}
	}
	return unique, nil
}
