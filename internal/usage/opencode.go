package usage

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

	_ "modernc.org/sqlite"
)

var errMissingTime = errors.New("usage record has no valid timestamp")

func sqliteURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)", "busy_timeout(200)", "cache_size(-2048)"}}
	u.RawQuery = q.Encode()
	return u.String()
}

func dbFingerprint(path string) (string, error) {
	var b strings.Builder
	for _, suffix := range []string{"", "-wal"} {
		st, err := os.Stat(path + suffix)
		if err != nil {
			if suffix != "" && os.IsNotExist(err) {
				b.WriteString("/absent")
				continue
			}
			return "", err
		}
		fmt.Fprintf(&b, "/%d:%d", st.Size(), st.ModTime().UnixNano())
	}
	return b.String(), nil
}

func (i *Index) scanOpenCode(ctx context.Context, s *Snapshot, seen map[string]bool) {
	if i.Roots.OpenCode == "" {
		return
	}
	path := filepath.Join(i.Roots.OpenCode, "opencode.db")
	stamp, err := dbFingerprint(path)
	if os.IsNotExist(err) {
		return
	}
	seen[path] = true
	if err != nil {
		s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
		return
	}
	s.Stats.Files++
	st := i.files[path]
	if st == nil {
		st = i.load(path, "OpenCode")
		i.files[path] = st
	}
	if st.DBStamp == stamp {
		return
	}
	s.Stats.Changed++
	if err = i.readOpenCode(ctx, st, &s.Stats); err != nil {
		s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
		return
	}
	st.DBStamp = stamp
	if err = i.save(st); err != nil {
		st.DBStamp = ""
		s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
	}
}

// Query only the fields needed for accounting; never select the complete JSON
// body. The read-only handle is closed after each pass and never checkpoints WAL.
func (i *Index) readOpenCode(ctx context.Context, st *fileState, stats *ScanStats) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := sql.Open("sqlite", sqliteURI(st.Path))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var v2 int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('session_v2','session_message')`).Scan(&v2); err != nil {
		return err
	}
	sessions, messages := "session", "message"
	role, roleFilter := "''", ""
	if v2 == 2 {
		sessions, messages, role = "session_v2", "session_message", "m.type"
		roleFilter = " AND m.type IN ('assistant','compaction')"
	}
	// A restored older database can move its update clock backwards. Rebuild
	// then, or after V1 -> V2 migration, committing only a complete snapshot.
	var latest int64
	if err = tx.QueryRowContext(ctx, fmt.Sprintf("SELECT COALESCE(MAX(m.time_updated),0) FROM %s m WHERE 1=1 %s", messages, roleFilter)).Scan(&latest); err != nil {
		return err
	}
	reset := st.Parser.Model != messages || latest < st.Watermark
	watermark := st.Watermark
	if reset {
		watermark = 0
	}
	query := fmt.Sprintf(`SELECT m.id,m.session_id,s.directory,m.time_created,m.time_updated,%s,
json_extract(m.data,'$.role','$.modelID','$.model','$.tokens','$.cost','$.time','$.status')
FROM %s m JOIN %s s ON s.id=m.session_id
WHERE m.time_updated >= ? %s
ORDER BY m.time_updated,m.id`, role, messages, sessions, roleFilter)
	rows, err := tx.QueryContext(ctx, query, max(0, watermark-1000))
	if err != nil {
		return err
	}
	defer rows.Close()
	updates := map[string]Event{}
	for rows.Next() {
		var id, session, cwd, data, messageRole string
		var created, updated int64
		if err = rows.Scan(&id, &session, &cwd, &created, &updated, &messageRole, &data); err != nil {
			return err
		}
		stats.Bytes += int64(len(data))
		watermark = max(watermark, updated)
		// Multiple paths in one json_extract parse the source JSON once. This
		// avoids repeatedly walking megabyte-sized assistant records in SQLite.
		var fields []json.RawMessage
		if err = json.Unmarshal([]byte(data), &fields); err != nil {
			return err
		}
		if len(fields) != 7 {
			return errors.New("unexpected OpenCode metadata projection")
		}
		obj := map[string]json.RawMessage{}
		for j, name := range []string{"role", "modelID", "model", "tokens", "cost", "time", "status"} {
			obj[name] = fields[j]
		}
		if messageRole != "" {
			obj["role"], _ = json.Marshal(messageRole)
		}
		body, _ := json.Marshal(obj)
		e, err := openCodeEvent(id, session, cwd, created, body)
		if err != nil {
			return err
		}
		if e != nil {
			updates[e.Key] = *e
		} else {
			// A correction can clear counters or make a record incomplete.
			updates[hash("OpenCode:"+id)] = Event{}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	// Drop deleted records and sessions. A key-only scan is bounded by metadata,
	// not the size of conversation bodies; it also catches source-side pruning.
	ids, err := tx.QueryContext(ctx, fmt.Sprintf("SELECT m.id FROM %s m JOIN %s s ON s.id=m.session_id", messages, sessions))
	if err != nil {
		return err
	}
	valid := map[string]bool{}
	for ids.Next() {
		var id string
		if err = ids.Scan(&id); err != nil {
			ids.Close()
			return err
		}
		valid[hash("OpenCode:"+id)] = true
	}
	err = ids.Err()
	ids.Close()
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if reset {
		st.Events = map[string]Event{}
	}
	for key := range st.Events {
		if !valid[key] {
			delete(st.Events, key)
		}
	}
	for key, e := range updates {
		if e.Key == "" {
			delete(st.Events, key)
		} else {
			st.Events[key] = e
		}
	}
	st.Watermark = watermark
	st.Parser.Model = messages
	return nil
}

func openCodeEvent(id, session, cwd string, created int64, data []byte) (*Event, error) {
	var o struct {
		Role, ModelID, Status string
		Model                 json.RawMessage
		Cost                  *float64
		Time                  struct{ Created, Completed int64 }
		Tokens                *struct {
			Input, Output, Reasoning int64
			Cache                    struct{ Read, Write int64 }
		}
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, err
	}
	if o.Tokens == nil || o.Role != "assistant" && o.Role != "compaction" {
		return nil, nil
	}
	if o.Role == "compaction" {
		if o.Status != "completed" && o.Status != "failed" {
			return nil, nil
		}
	} else if o.Time.Completed == 0 {
		return nil, nil
	}
	model := o.ModelID
	if model == "" {
		var name string
		if json.Unmarshal(o.Model, &name) == nil {
			model = name
		} else {
			var obj struct{ ID string }
			_ = json.Unmarshal(o.Model, &obj)
			model = obj.ID
		}
	}
	if model == "" {
		model = "Unknown"
	}
	u := o.Tokens
	// OpenCode persists visible output separately from reasoning, unlike
	// Codex/Claude. Normalize it to the inclusive output bucket used by Carrel.
	t := Tokens{max(0, u.Input), max(0, u.Output) + max(0, u.Reasoning), max(0, u.Cache.Read), max(0, u.Cache.Write), max(0, u.Reasoning)}
	if t.Total() == 0 {
		return nil, nil
	}
	if o.Time.Created > 0 {
		created = o.Time.Created
	}
	if created <= 0 {
		return nil, errMissingTime
	}
	e := &Event{Key: hash("OpenCode:" + id), Agent: "OpenCode", Session: session, Cwd: cwd, Model: model, Time: time.UnixMilli(created), Tokens: t}
	if o.Cost != nil && *o.Cost > 0 {
		e.HasCost = true
		e.Cost = *o.Cost
	}
	return e, nil
}
