package usage

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agents"
)

const schemaVersion = 3
const maxLine = 8 << 20
const fingerprintBytes = 4096

type fileState struct {
	Version                int
	Path                   string
	Size, Modified, Offset int64
	Head, Tail             string
	Parser                 parser
	Events                 map[string]Event
	Malformed, Oversize    int
	Rewritten              bool
	Watermark              int64
	DBStamp                string
}

// Index belongs to one background worker. There are no goroutines, filesystem
// watchers or timers here. The caller chooses when a scan is worth doing.
type Index struct {
	Roots    agents.Roots
	CacheDir string
	files    map[string]*fileState
}

func New(roots agents.Roots, cacheDir string) *Index {
	return &Index{Roots: roots, CacheDir: cacheDir, files: map[string]*fileState{}}
}

type source struct {
	Path, Agent string
	Depth       int
}

func (i *Index) sources() []source {
	var out []source
	if i.Roots.Codex != "" {
		for _, d := range []string{"sessions", "archived_sessions"} {
			out = append(out, source{filepath.Join(i.Roots.Codex, d), "Codex", 6})
		}
	}
	if i.Roots.Claude != "" {
		out = append(out, source{filepath.Join(i.Roots.Claude, "projects"), "Claude Code", 6})
	}
	if i.Roots.Pi != "" {
		out = append(out, source{filepath.Join(i.Roots.Pi, "sessions"), "Pi", 3})
	}
	if i.Roots.CodeBuddy != "" {
		out = append(out, source{filepath.Join(i.Roots.CodeBuddy, "projects"), "CodeBuddy Code", 6})
	}
	if i.Roots.Antigravity != "" {
		out = append(out, source{filepath.Join(i.Roots.Antigravity, "brain"), "Antigravity CLI", 6})
	}
	return out
}

// Scan never modifies provider files. Unchanged transcripts read zero content;
// changed files verify a small boundary fingerprint and seek to the last newline.
func (i *Index) Scan(ctx context.Context) Snapshot {
	started := time.Now()
	s := Snapshot{Updated: started}
	seen := map[string]bool{}
	agyFolders := i.antigravityFolders()
	complete := true
	for _, src := range i.sources() {
		err := filepath.WalkDir(src.Path, func(path string, d fs.DirEntry, walkErr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if walkErr != nil {
				if !os.IsNotExist(walkErr) {
					complete = false
					s.Diagnostics = append(s.Diagnostics, Diagnostic{path, walkErr.Error()})
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				rel, _ := filepath.Rel(src.Path, path)
				if rel != "." && (strings.Count(rel, string(os.PathSeparator))+1 > src.Depth || d.Name() == "tool-results") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".jsonl") || src.Agent == "Codex" && !strings.HasPrefix(d.Name(), "rollout-") {
				return nil
			}
			path = filepath.Clean(path)
			if src.Agent == "Antigravity CLI" && d.Name() != "transcript_full.jsonl" {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			s.Stats.Files++
			state := i.files[path]
			if state == nil {
				state = i.load(path, src.Agent)
				if src.Agent == "Antigravity CLI" {
					rel, _ := filepath.Rel(src.Path, path)
					state.Parser.Session = strings.Split(rel, string(os.PathSeparator))[0]
				}
				i.files[path] = state
			}
			if src.Agent == "Antigravity CLI" {
				state.Parser.Cwd = agyFolders[state.Parser.Session]
				for key, e := range state.Events {
					e.Cwd = state.Parser.Cwd
					state.Events[key] = e
				}
			}
			info, err := d.Info()
			if err != nil {
				s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
				return nil
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			if state.Size == info.Size() && state.Modified == info.ModTime().UnixNano() {
				return nil
			}
			s.Stats.Changed++
			if err := i.read(ctx, state, info, &s.Stats); err != nil {
				s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
			}
			return nil
		})
		if err != nil {
			complete = false
			s.Diagnostics = append(s.Diagnostics, Diagnostic{src.Path, err.Error()})
		}
	}
	i.scanOpenCode(ctx, &s, seen)
	if complete {
		for path := range i.files {
			if !seen[path] {
				delete(i.files, path)
			}
		}
	}
	// Global stable identities also deduplicate copied/archived transcripts.
	all := map[string]Event{}
	paths := make([]string, 0, len(i.files))
	for path := range i.files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		st := i.files[path]
		for k, e := range st.Events {
			all[k] = merge(all[k], e)
		}
		if st.Malformed > 0 || st.Oversize > 0 {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{path, fmt.Sprintf("%d malformed records; %d records exceed 8 MiB", st.Malformed, st.Oversize)})
		}
		if st.Rewritten {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{path, "Transcript rewritten; previously observed usage retained"})
		}
	}
	s.Events = make([]Event, 0, len(all))
	for _, e := range all {
		s.Events = append(s.Events, e)
	}
	slices.SortFunc(s.Events, func(a, b Event) int {
		if n := a.Time.Compare(b.Time); n != 0 {
			return n
		}
		return strings.Compare(a.Key, b.Key)
	})
	s.Stats.Elapsed = time.Since(started)
	for _, root := range []struct{ agent, path string }{{"Claude Code", i.Roots.Claude}, {"Codex", i.Roots.Codex}, {"Antigravity CLI", i.Roots.Antigravity}, {"CodeBuddy Code", i.Roots.CodeBuddy}, {"Pi", i.Roots.Pi}, {"OpenCode", i.Roots.OpenCode}} {
		status := SourceStatus{Agent: root.agent, Path: root.path}
		for _, st := range i.files {
			if st.Parser.Agent == root.agent {
				status.Files++
			}
		}
		for _, e := range s.Events {
			if e.Agent == root.agent {
				status.Requests++
			}
		}
		s.Sources = append(s.Sources, status)
	}
	return s
}

func (i *Index) load(path, agent string) *fileState {
	st := &fileState{Version: schemaVersion, Path: path, Modified: -1, Parser: parser{Agent: agent}, Events: map[string]Event{}}
	if i.CacheDir == "" {
		return st
	}
	f, err := os.Open(filepath.Join(i.CacheDir, hash(path)+".gz"))
	if err != nil {
		return st
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return st
	}
	defer z.Close()
	var cached fileState
	if gob.NewDecoder(io.LimitReader(z, 128<<20)).Decode(&cached) == nil && cached.Version == schemaVersion && cached.Path == path && cached.Events != nil {
		return &cached
	}
	return st
}

func fingerprint(f *os.File, start, n int64, stats *ScanStats) (string, error) {
	if n == 0 {
		return "", nil
	}
	b := make([]byte, n)
	count, err := f.ReadAt(b, start)
	stats.Bytes += int64(count)
	if err != nil {
		return "", err
	}
	return hash(string(b)), nil
}

func (i *Index) read(ctx context.Context, st *fileState, info fs.FileInfo, stats *ScanStats) error {
	f, err := os.Open(st.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	reset := st.Offset > info.Size()
	if st.Offset > 0 && !reset {
		n := min(st.Offset, int64(fingerprintBytes))
		head, e := fingerprint(f, 0, n, stats)
		if e != nil {
			return e
		}
		tail, e := fingerprint(f, st.Offset-n, n, stats)
		if e != nil {
			return e
		}
		reset = head != st.Head || tail != st.Tail
	}
	if reset {
		st.Offset = 0
		old := st.Parser
		st.Parser = parser{Agent: old.Agent}
		if old.Agent == "Antigravity CLI" {
			st.Parser.Session = old.Session
			st.Parser.Cwd = old.Cwd
		}
		st.Rewritten = true
		st.Malformed, st.Oversize = 0, 0
	}
	if _, err = f.Seek(st.Offset, io.SeekStart); err != nil {
		return err
	}
	// Bound this pass to the size observed at its start. A writer cannot keep
	// the reader busy indefinitely by appending faster than it scans.
	r := bufio.NewReaderSize(io.LimitReader(f, max(0, info.Size()-st.Offset)), 64<<10)
	var line []byte
	var readErr error
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line = line[:0]
		var consumed int64
		tooLarge := false
		for {
			part, e := r.ReadSlice('\n')
			consumed += int64(len(part))
			stats.Bytes += int64(len(part))
			if len(line)+len(part) <= maxLine && !tooLarge {
				line = append(line, part...)
			} else {
				tooLarge = true
				line = line[:0]
			}
			if e == bufio.ErrBufferFull {
				continue
			}
			readErr = e
			break
		}
		if readErr != nil {
			// Never advance over a partial final line, even when its JSON is
			// already valid: the producer has not committed the newline yet.
			if readErr != io.EOF {
				return readErr
			}
			break
		}
		at := st.Offset
		st.Offset += consumed
		if tooLarge {
			st.Oversize++
			continue
		}
		e, err := st.Parser.line(line, at)
		if err != nil {
			st.Malformed++
			continue
		}
		if e != nil {
			if e.Session == "" {
				e.Session = hash(st.Path)
			}
			st.Events[e.Key] = merge(st.Events[e.Key], *e)
		}
		if cap(line) > 256<<10 {
			line = nil
		}
	}
	// Capture the boundary used by the next append. Concurrent replacement
	// is detected on that next pass; the index never writes to the source.
	n := min(st.Offset, int64(fingerprintBytes))
	st.Head, err = fingerprint(f, 0, n, stats)
	if err != nil {
		return err
	}
	st.Tail, err = fingerprint(f, st.Offset-n, n, stats)
	if err != nil {
		return err
	}
	st.Size, st.Modified = info.Size(), info.ModTime().UnixNano()
	if err = i.save(st); err != nil {
		st.Modified = -1
		return err
	}
	return nil
}

func (i *Index) save(st *fileState) error {
	if i.CacheDir == "" {
		return nil
	}
	if err := os.MkdirAll(i.CacheDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(i.CacheDir, "usage-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	err = gob.NewEncoder(z).Encode(st)
	err = errors.Join(err, z.Close(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(i.CacheDir, hash(st.Path)+".gz"))
}
