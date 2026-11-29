package usage

// Accounting field mapping follows agy-zh-pack (MIT, ncdeng, 2026).
// See docs/antigravity-usage.md and THIRD_PARTY_NOTICES.md. Only accounting
// metadata is selected; conversation bodies never enter the index.

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const maxMetadata = 1 << 20
const maxMetadataRows = 200000

var errMetadata = errors.New("invalid or oversized Antigravity accounting metadata")

type pbValue struct {
	wire uint64
	n    uint64
	b    []byte
}
type pbMessage map[uint64][]pbValue

// No recursion, bounded message size and standard varint overflow checks.
func parsePB(b []byte) (pbMessage, error) {
	if len(b) > maxMetadata {
		return nil, errMetadata
	}
	m := pbMessage{}
	fields := 0
	for len(b) > 0 {
		fields++
		if fields > 4096 {
			return nil, errMetadata
		}
		key, n := binary.Uvarint(b)
		if n <= 0 || key>>3 == 0 || key>>3 > (1<<29)-1 {
			return nil, errMetadata
		}
		b = b[n:]
		v := pbValue{wire: key & 7}
		switch v.wire {
		case 0:
			v.n, n = binary.Uvarint(b)
			if n <= 0 {
				return nil, errMetadata
			}
			b = b[n:]
		case 1, 5:
			n = 8
			if v.wire == 5 {
				n = 4
			}
			if len(b) < n {
				return nil, errMetadata
			}
			b = b[n:]
		case 2:
			var size uint64
			size, n = binary.Uvarint(b)
			if n <= 0 || size > uint64(len(b)-n) {
				return nil, errMetadata
			}
			b = b[n:]
			v.b = b[:int(size)]
			b = b[int(size):]
		default:
			return nil, errMetadata
		}
		m[key>>3] = append(m[key>>3], v)
	}
	return m, nil
}
func (m pbMessage) number(k uint64) uint64 {
	for _, v := range m[k] {
		if v.wire == 0 {
			return v.n
		}
	}
	return 0
}
func (m pbMessage) blob(k uint64) []byte {
	for _, v := range m[k] {
		if v.wire == 2 {
			return v.b
		}
	}
	return nil
}
func (m pbMessage) str(k uint64) string {
	b := m.blob(k)
	if len(b) > 512 || !utf8.Valid(b) {
		return ""
	}
	return string(b)
}
func pbTime(b []byte, duration bool) (time.Duration, int64, error) {
	m, err := parsePB(b)
	if err != nil {
		return 0, 0, err
	}
	sec, nano := m.number(1), m.number(2)
	if nano >= 1e9 || duration && sec > 86400 || !duration && sec > 253402300799 {
		return 0, 0, errMetadata
	}
	if duration {
		return time.Duration(sec)*time.Second + time.Duration(nano), 0, nil
	}
	return time.Duration(nano), int64(sec), nil
}

// Include WAL changes without opening a database on an unchanged scan.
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

func (i *Index) scanAntigravity(ctx context.Context, s *Snapshot, seen map[string]bool, folders map[string]string) map[string]bool {
	preferred := map[string]bool{}
	root := i.Roots.For("antigravity")
	if root == "" {
		return preferred
	}
	for _, src := range []struct {
		root   string
		source Source
	}{
		{root, SourceCLI}, {filepath.Join(filepath.Dir(root), "antigravity"), SourceDesktop},
	} {
		dir := filepath.Join(src.root, "conversations")
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				s.Diagnostics = append(s.Diagnostics, Diagnostic{dir, err.Error()})
				// An inaccessible directory does not mean its databases were deleted.
				for p, st := range i.files {
					if filepath.Dir(p) == dir {
						seen[p] = true
						if src.source == SourceCLI && st.DBStamp != "" {
							preferred[st.Parser.Session] = true
						}
					}
				}
			}
			continue
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				for p := range i.files {
					if filepath.Dir(p) == dir {
						seen[p] = true
					}
				}
				break
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(entry.Name(), ".db") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			seen[path] = true
			s.Stats.Files++
			st := i.files[path]
			if st == nil {
				st = i.load(path, "Antigravity CLI")
				st.Parser.Session = strings.TrimSuffix(entry.Name(), ".db")
				i.files[path] = st
			}
			stamp, err := dbFingerprint(path)
			if err == nil && stamp != st.DBStamp {
				s.Stats.Changed++
				err = readAntigravity(ctx, st, src.source, folders[st.Parser.Session], &s.Stats)
				if err == nil {
					st.DBStamp = stamp
					err = i.save(st)
				}
			}
			if err != nil {
				s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
			}
			if src.source == SourceCLI && st.DBStamp != "" {
				preferred[st.Parser.Session] = true
			}
		}
	}
	return preferred
}

func readAntigravity(ctx context.Context, st *fileState, source Source, cwd string, stats *ScanStats) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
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
	steps := map[uint64]time.Time{}
	executions := map[string]time.Time{}
	rows, err := tx.QueryContext(ctx, `SELECT idx, CASE WHEN length(metadata)<=1048576 THEN metadata END FROM steps ORDER BY idx LIMIT 200001`)
	if err != nil {
		return err
	}
	count := 0
	for rows.Next() {
		var idx uint64
		var data []byte
		if err = rows.Scan(&idx, &data); err != nil {
			rows.Close()
			return err
		}
		count++
		if count > maxMetadataRows || data == nil {
			rows.Close()
			return errMetadata
		}
		stats.Bytes += int64(len(data))
		m, e := parsePB(data)
		if e != nil {
			rows.Close()
			return e
		}
		ns, sec, e := pbTime(m.blob(1), false)
		if e != nil {
			rows.Close()
			return e
		}
		if sec == 0 {
			continue
		}
		at := time.Unix(sec, int64(ns))
		steps[idx] = at
		if exec := m.str(12); exec != "" {
			if old := executions[exec]; old.IsZero() || at.Before(old) {
				executions[exec] = at
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT CASE WHEN length(data)<=1048576 THEN data END FROM gen_metadata LIMIT 200001`)
	if err != nil {
		return err
	}
	defer rows.Close()
	events := map[string]Event{}
	count = 0
	for rows.Next() {
		var data []byte
		if err = rows.Scan(&data); err != nil {
			return err
		}
		count++
		if count > maxMetadataRows || data == nil {
			return errMetadata
		}
		stats.Bytes += int64(len(data))
		e, err := antigravityEvent(data, st.Parser.Session, steps, executions)
		if err != nil {
			return err
		}
		if e == nil {
			continue
		}
		e.Sources = source
		e.Cwd = cwd
		events[e.Key] = merge(events[e.Key], *e)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return err
	}
	st.Events = events
	return nil
}

func antigravityEvent(data []byte, session string, steps map[uint64]time.Time, executions map[string]time.Time) (*Event, error) {
	g, err := parsePB(data)
	if err != nil {
		return nil, err
	}
	cm, err := parsePB(g.blob(1))
	if err != nil {
		return nil, err
	}
	u, err := parsePB(cm.blob(4))
	if err != nil {
		return nil, err
	}
	for _, key := range []uint64{2, 3, 4, 5, 9, 10} {
		if u.number(key) > 1e12 {
			return nil, errMetadata
		}
	}
	t := Tokens{Input: int64(u.number(2)), Output: int64(max(u.number(3), u.number(9)+u.number(10))), CacheWrite: int64(u.number(4)), CacheRead: int64(u.number(5)), Reasoning: int64(u.number(9))}
	if t.Total() == 0 {
		return nil, nil
	}
	var at time.Time
	for _, v := range g[2] {
		indices := []uint64{}
		if v.wire == 0 {
			indices = append(indices, v.n)
		} else if v.wire == 2 {
			b := v.b
			for len(b) > 0 {
				n, size := binary.Uvarint(b)
				if size <= 0 {
					return nil, errMetadata
				}
				indices = append(indices, n)
				b = b[size:]
			}
		}
		for _, idx := range indices {
			if at = steps[idx]; !at.IsZero() {
				break
			}
		}
		if !at.IsZero() {
			break
		}
	}
	if at.IsZero() {
		at = executions[g.str(4)]
	}
	if at.IsZero() {
		return nil, errMissingTime
	}
	model := cm.str(19)
	if model == "" {
		model = cm.str(21)
	}
	if model == "" {
		model = "Unknown"
	}
	key := u.str(11)
	if key == "" {
		key = fmt.Sprintf("fallback:%s:%s:%s:%s", session, g.str(4), at.UTC().Format(time.RFC3339Nano), hash(string(data)))
	}
	first, _, err := pbTime(cm.blob(11), true)
	if err != nil {
		return nil, err
	}
	stream, _, err := pbTime(cm.blob(12), true)
	if err != nil {
		return nil, err
	}
	return &Event{Key: hash("Antigravity:" + key), Agent: "Antigravity CLI", Session: session, Time: at, Model: model, DisplayModel: cm.str(21), Tokens: t, TTFT: first, Streaming: stream}, nil
}
