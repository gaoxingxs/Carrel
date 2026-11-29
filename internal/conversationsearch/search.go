// Package conversationsearch indexes local transcripts on demand. Workers
// share SQLite in bounded batches; no transcript bodies stay in the UI heap.
package conversationsearch

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"carrel/internal/agents"
	_ "modernc.org/sqlite"
)

type Source struct {
	ID, Agent, Path string
	// Version is a caller's change notification. Nonzero versions let a burst
	// of keystrokes reuse file validation for at most two seconds. Zero always stats.
	Version uint64
}
type Hit struct {
	Source     string
	Ref        agents.ChatRef
	Start, End int // UTF-8 byte offsets in the decoded full message
	Snippet    string
	Ordinal    int // occurrence within its source, for opening the right chat page
}
type Result struct {
	Hits                      []Hit
	More                      bool
	Indexed, Sources, Skipped int
}
type Index struct {
	path      string
	gate      chan struct{}
	db        *sql.DB
	BytesRead atomic.Int64
	stamps    map[string]sourceStamp
	checked   map[string]time.Time
	versions  map[string]uint64
	catalog   atomic.Pointer[map[string]bool]
	closed    bool
}
type sourceStamp struct {
	agent, path string
	fingerprint string
}

func New(path string) *Index {
	return &Index{path: path, gate: make(chan struct{}, 1), stamps: map[string]sourceStamp{}, checked: map[string]time.Time{}, versions: map[string]uint64{}}
}
func (s *Index) acquire(ctx context.Context) error {
	select {
	case s.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *Index) Close() error {
	s.gate <- struct{}{}
	defer func() { <-s.gate }()
	s.closed = true
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}
func (s *Index) open(ctx context.Context) error {
	if s.closed {
		return errors.New("conversation index is closed")
	}
	if s.db != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", s.path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA cache_size=-4096;
PRAGMA temp_store=FILE;
PRAGMA busy_timeout=1000;
PRAGMA secure_delete=ON;
CREATE TABLE IF NOT EXISTS sources(id TEXT PRIMARY KEY, agent TEXT, path TEXT, checkpoint BLOB);
CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY, source TEXT, mid TEXT, ref BLOB, UNIQUE(source,mid));
CREATE TABLE IF NOT EXISTS chunks(id INTEGER PRIMARY KEY, message INTEGER, start INTEGER, body TEXT);
CREATE INDEX IF NOT EXISTS chunk_message ON chunks(message);
CREATE VIRTUAL TABLE IF NOT EXISTS grams USING fts5(tokens, content='', tokenize='ascii', detail=none, columnsize=0);`)
	if err != nil {
		db.Close()
		return err
	}
	s.db = db
	return nil
}

// grams indexes unique single runes and adjacent rune pairs. This makes even
// one/two-character Chinese queries index lookups. Exact matching below rejects
// candidates that contain the pairs in another order. Chunks bound allocations.
func grams(text string, singles bool) string {
	seen := make(map[uint64]bool)
	var out strings.Builder
	var prev rune
	first := true
	var buf [17]byte
	add := func(token uint64) {
		if seen[token] {
			return
		}
		seen[token] = true
		out.WriteByte('g')
		out.Write(strconv.AppendUint(buf[:0], token, 16))
		out.WriteByte(' ')
	}
	for _, r := range text {
		r = foldedRune(r)
		if singles {
			add(uint64(r) | 1<<63)
		}
		if !first {
			add(uint64(prev)<<21 | uint64(r))
		}
		prev, first = r, false
	}
	return out.String()
}

func sourceToken(source string) string {
	h := sha256.Sum256([]byte(source))
	return "s" + strconv.FormatUint(uint64(h[0])<<56|uint64(h[1])<<48|uint64(h[2])<<40|uint64(h[3])<<32|uint64(h[4])<<24|uint64(h[5])<<16|uint64(h[6])<<8|uint64(h[7]), 16)
}

func foldedRune(r rune) rune {
	if r < utf8.RuneSelf {
		return unicode.ToLower(r)
	}
	small := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < small {
			small = f
		}
	}
	return unicode.ToLower(small)
}

func matchExpression(query string) string {
	tokens := strings.Fields(grams(query, utf8.RuneCountInString(query) == 1))
	// A long paste must not make an unbounded FTS expression.
	if len(tokens) > 16 {
		selected := make([]string, 16)
		for i := range selected {
			selected[i] = tokens[i*(len(tokens)-1)/15]
		}
		tokens = selected
	}
	return strings.Join(tokens, " AND ")
}

func (s *Index) deleteMessages(ctx context.Context, tx *sql.Tx, source, mid string) error {
	where := "source=?"
	args := []any{source}
	if mid != "" {
		where += " AND mid=?"
		args = append(args, mid)
	}
	rows, err := tx.QueryContext(ctx, "SELECT c.id,c.body FROM chunks c JOIN messages m ON m.id=c.message WHERE "+where, args...)
	if err != nil {
		return err
	}
	type oldChunk struct {
		id   int64
		body string
	}
	// Bound deletion memory to one chunk at a time. SQLite permits statements
	// on the same transaction while these read rows are open.
	for rows.Next() {
		var c oldChunk
		if err = rows.Scan(&c.id, &c.body); err != nil {
			break
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO grams(grams,rowid,tokens) VALUES('delete',?,?)", c.id, grams(c.body, true)+sourceToken(source))
		if err != nil {
			break
		}
	}
	readErr := rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM chunks WHERE message IN (SELECT id FROM messages WHERE "+where+")", args...); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM messages WHERE "+where, args...)
	return err
}

const chunkBytes = 8192
const overlapBytes = 1028

func (s *Index) syncSource(ctx context.Context, src Source, batchDone func() error) error {
	for {
		more, err := s.syncBatch(ctx, src)
		if err != nil {
			return err
		}
		if batchDone != nil {
			if err := batchDone(); err != nil {
				return err
			}
		}
		if !more {
			return nil
		}
	}
}

func (s *Index) syncBatch(ctx context.Context, src Source) (more bool, retErr error) {
	if err := s.acquire(ctx); err != nil {
		return false, err
	}
	defer func() { <-s.gate }()
	if err := s.open(ctx); err != nil {
		return false, err
	}
	if !s.retained(src.ID) {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if old, ok := s.stamps[src.ID]; ok && old.agent == src.Agent && old.path == src.Path && src.Version != 0 && s.versions[src.ID] == src.Version && time.Since(s.checked[src.ID]) < 2*time.Second {
		return false, nil
	}
	fingerprint, err := agents.ConversationFingerprint(src.Agent, src.Path)
	if err != nil {
		delete(s.stamps, src.ID)
		return false, err
	}
	stamp := sourceStamp{src.Agent, src.Path, fingerprint}
	defer func() {
		if retErr == nil && !more {
			s.checked[src.ID], s.versions[src.ID] = time.Now(), src.Version
		}
	}()
	if old, ok := s.stamps[src.ID]; ok && old == stamp {
		return false, nil
	}
	reader := agents.ChatIndex{Agent: src.Agent, Path: src.Path}
	var agent, path string
	var data []byte
	err = s.db.QueryRowContext(ctx, "SELECT agent,path,checkpoint FROM sources WHERE id=?", src.ID).Scan(&agent, &path, &data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if agent == src.Agent && path == src.Path {
		var cp agents.ChatCheckpoint
		if json.Unmarshal(data, &cp) == nil {
			reader.Restore(cp)
		}
	}
	{
		type record struct {
			ref  agents.ChatRef
			text string
		}
		var batch []record
		reader.Visit = func(ref agents.ChatRef, m agents.ChatMessage) {
			if m.Kind != "attachment" && m.Text != "" {
				batch = append(batch, record{ref, m.Text})
			}
		}
		before := reader.BytesRead
		_, reset, more, err := reader.Scan(ctx)
		s.BytesRead.Add(reader.BytesRead - before)
		if err != nil {
			return false, err
		}
		if !reset && len(batch) == 0 && reader.BytesRead == before {
			s.stamps[src.ID] = stamp
			return false, nil
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		err = func() error {
			if reset {
				if err := s.deleteMessages(ctx, tx, src.ID, ""); err != nil {
					return err
				}
			}
			for _, r := range batch {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := s.deleteMessages(ctx, tx, src.ID, r.ref.ID); err != nil {
					return err
				}
				ref, _ := json.Marshal(r.ref)
				res, err := tx.ExecContext(ctx, "INSERT INTO messages(source,mid,ref) VALUES(?,?,?)", src.ID, r.ref.ID, ref)
				if err != nil {
					return err
				}
				mid, err := res.LastInsertId()
				if err != nil {
					return err
				}
				for start := 0; start < len(r.text); {
					end := min(len(r.text), start+chunkBytes)
					for end < len(r.text) && !utf8.RuneStart(r.text[end]) {
						end--
					}
					body := r.text[start:end]
					res, err := tx.ExecContext(ctx, "INSERT INTO chunks(message,start,body) VALUES(?,?,?)", mid, start, body)
					if err != nil {
						return err
					}
					cid, err := res.LastInsertId()
					if err != nil {
						return err
					}
					if _, err = tx.ExecContext(ctx, "INSERT INTO grams(rowid,tokens) VALUES(?,?)", cid, grams(body, true)+sourceToken(src.ID)); err != nil {
						return err
					}
					if end == len(r.text) {
						break
					}
					start = end - overlapBytes
					for !utf8.RuneStart(r.text[start]) {
						start++
					}
				}
			}
			cp, _ := json.Marshal(reader.Checkpoint())
			_, err := tx.ExecContext(ctx, "INSERT INTO sources VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET agent=excluded.agent,path=excluded.path,checkpoint=excluded.checkpoint", src.ID, src.Agent, src.Path, cp)
			return err
		}()
		if err != nil {
			tx.Rollback()
			return false, err
		}
		if err = tx.Commit(); err != nil {
			return false, err
		}
		if !more {
			s.stamps[src.ID] = stamp
		}
		return more, nil
	}
}

// Search updates only supplied sources, yielding partial results while the
// first index is built. Callers debounce, cancel stale work and bound limit.
// offset counts occurrences, so pagination never loses repeated hits in a row.
func (s *Index) Search(ctx context.Context, sources []Source, query string, offset, limit int, progress func(Result)) (Result, error) {
	result := Result{Sources: len(sources)}
	if strings.TrimSpace(query) == "" {
		return result, nil
	}
	if len(query) > 1024 {
		return result, errors.New("search text exceeds 1024 bytes")
	}
	last := time.Now()
	report := func() error {
		if progress == nil || time.Since(last) < 150*time.Millisecond {
			return nil
		}
		partial, err := s.find(ctx, sources, query, offset, limit)
		if err != nil {
			return err
		}
		partial.Indexed, partial.Sources, partial.Skipped = result.Indexed, result.Sources, result.Skipped
		progress(partial)
		last = time.Now()
		return nil
	}
	for i, src := range sources {
		if err := s.syncSource(ctx, src, report); err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			var pathErr *os.PathError
			if !errors.As(err, &pathErr) {
				return result, err
			}
			// A missing/unreadable source must not publish old cached results.
			result.Skipped++
			sources = append([]Source(nil), sources...)
			sources[i].Path = ""
		}
		result.Indexed = i + 1
		if err := report(); err != nil {
			return result, err
		}
	}
	final, err := s.find(ctx, sources, query, offset, limit)
	final.Indexed, final.Sources, final.Skipped = result.Indexed, result.Sources, result.Skipped
	return final, err
}

func (s *Index) find(ctx context.Context, sources []Source, query string, offset, limit int) (Result, error) {
	if err := s.acquire(ctx); err != nil {
		return Result{}, err
	}
	defer func() { <-s.gate }()
	if err := s.open(ctx); err != nil {
		return Result{}, err
	}
	out := Result{}
	allowed := make(map[string]bool, len(sources))
	for _, src := range sources {
		if src.Path != "" && s.retained(src.ID) {
			allowed[src.ID] = true
		}
	}
	if len(allowed) == 0 {
		return out, nil
	}
	// Restrict on source in SQL for a single conversation; global candidates
	// are checked against the current catalog to exclude removed sessions.
	sqlQuery := `SELECT m.source,m.ref,c.start,c.body FROM grams JOIN chunks c ON c.id=grams.rowid JOIN messages m ON m.id=c.message WHERE grams MATCH ?`
	args := []any{matchExpression(query)}
	if len(sources) == 1 {
		args[0] = args[0].(string) + " AND " + sourceToken(sources[0].ID)
		sqlQuery += " AND m.source=?"
		args = append(args, sources[0].ID)
	}
	sqlQuery += " ORDER BY grams.rowid"
	rows, err := s.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	lastID, lastSource, lastEnd := "", "", 0
	ordinals := map[string]int{}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		var source, body string
		var data []byte
		var base int
		if err := rows.Scan(&source, &data, &base, &body); err != nil {
			return out, err
		}
		if !allowed[source] {
			continue
		}
		var ref agents.ChatRef
		if err := json.Unmarshal(data, &ref); err != nil {
			return out, err
		}
		if ref.ID != lastID || source != lastSource {
			lastID, lastSource, lastEnd = ref.ID, source, 0
		}
		scanStart := max(0, lastEnd-base)
		if scanStart >= len(body) {
			continue
		}
		for _, pos := range re.FindAllStringIndex(body[scanStart:], -1) {
			pos[0] += scanStart
			pos[1] += scanStart
			start, end := base+pos[0], base+pos[1]
			lastEnd = end
			ordinal := ordinals[source]
			ordinals[source]++
			if offset > 0 {
				offset--
				continue
			}
			if len(out.Hits) >= limit {
				out.More = true
				return out, nil
			}
			out.Hits = append(out.Hits, Hit{Source: source, Ref: ref, Start: start, End: end, Snippet: Excerpt(body, pos[0], pos[1], 90), Ordinal: ordinal})
		}
	}
	return out, rows.Err()
}

// Excerpt cuts around the hit on rune boundaries and preserves its text.
func Excerpt(text string, start, end, radius int) string {
	a, b := max(0, start-radius), min(len(text), end+radius)
	for a > 0 && !utf8.RuneStart(text[a]) {
		a--
	}
	for b < len(text) && !utf8.RuneStart(text[b]) {
		b++
	}
	out := strings.Join(strings.Fields(text[a:b]), " ")
	if a > 0 {
		out = "…" + out
	}
	if b < len(text) {
		out += "…"
	}
	return out
}
