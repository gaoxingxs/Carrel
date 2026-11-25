// Package search finds text in a project's files the way ripgrep does,
// without its binary: the files Git lists (tracked, and untracked ones it
// does not ignore) instead of a walk of the tree, or a walk that skips the
// heavy folders outside a repository; files read in parallel; binary files
// skipped by a NUL among their first bytes; and the whole file searched at
// once, by the runtime's vectorised bytes.Index for a literal, with lines
// found only around a match.
package search

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Options is what to look for.
type Options struct {
	Query         string
	CaseSensitive bool
	Regex         bool
}

// Match is one line with a match.
type Match struct {
	Line int // from 1
	Col  int // the match's byte offset in its line
	// Text is the line, or a window of a long one, and Start and End
	// the match in it, in bytes.
	Text       string
	Start, End int
}

// File is a file with matches; Path is slash-separated, under Root.
type File struct {
	Root, Path string
	Matches    []Match
}

// Result is what a search found so far.
type Result struct {
	Files     []File
	Matches   int
	Searched  int
	Truncated bool
}

const (
	// MaxMatches stops a search: a query that common is refined, not read.
	MaxMatches  = 2000
	maxPerFile  = 200
	maxFileSize = 8 << 20
	binaryProbe = 8 << 10
	maxWalk     = 200000
	previewLen  = 200
)

// ErrEmpty is the error of a search for nothing.
var ErrEmpty = errors.New("empty query")

// Lister lists the files of a root under Git's rules, relative and
// slash-separated, and reports false when the root is not in a repository.
type Lister func(ctx context.Context, root string, fn func(rel string)) (bool, error)

// skipDirs are the folders a walk outside a repository leaves out.
var skipDirs = map[string]bool{".git": true, ".hg": true, ".svn": true, "node_modules": true, "__pycache__": true, ".venv": true}

type matcher struct {
	lit  []byte
	fold bool // lit is lower case ASCII, matched against the lowered text
	re   *regexp.Regexp
}

func compile(o Options) (matcher, error) {
	q := o.Query
	if q == "" {
		return matcher{}, ErrEmpty
	}
	if !o.Regex {
		if o.CaseSensitive {
			return matcher{lit: []byte(q)}, nil
		}
		if ascii(q) {
			return matcher{lit: []byte(strings.ToLower(q)), fold: true}, nil
		}
		q = regexp.QuoteMeta(q)
	}
	flags := "(?m)"
	if !o.CaseSensitive {
		flags = "(?mi)"
	}
	re, err := regexp.Compile(flags + q)
	if err != nil {
		return matcher{}, err
	}
	return matcher{re: re}, nil
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// Valid reports whether o can be searched, and why not.
func Valid(o Options) error {
	_, err := compile(o)
	return err
}

type job struct {
	root int
	rel  string
}

// Run searches roots, calling flush on the caller's goroutine with what it
// found so far, at most every interval, and returns all it found.
func Run(ctx context.Context, roots []string, o Options, list Lister, interval time.Duration, flush func(Result)) (Result, error) {
	m, err := compile(o)
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan job, 512)
	go func() {
		defer close(jobs)
		for i, root := range roots {
			send := func(rel string) {
				select {
				case jobs <- job{i, rel}:
				case <-ctx.Done():
				}
			}
			listed := false
			if list != nil {
				last := ""
				ok, err := list(ctx, root, func(rel string) {
					// An unmerged path is listed once per stage.
					if rel != last {
						last, listed = rel, true
						send(rel)
					}
				})
				if ok && err == nil || listed {
					continue
				}
			}
			walk(ctx, root, send)
		}
	}()
	found := make(chan File, 64)
	var searched atomic.Int64
	var wg sync.WaitGroup
	for range max(1, min(runtime.NumCPU(), 8)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := worker{m: m}
			for j := range jobs {
				if ctx.Err() != nil {
					continue
				}
				ms := w.file(filepath.Join(roots[j.root], filepath.FromSlash(j.rel)))
				searched.Add(1)
				if len(ms) > 0 {
					select {
					case found <- File{Root: roots[j.root], Path: j.rel, Matches: ms}:
					case <-ctx.Done():
					}
				}
			}
		}()
	}
	go func() { wg.Wait(); close(found) }()

	order := make(map[string]int, len(roots))
	for i, r := range roots {
		order[r] = i
	}
	var res Result
	dirty := false
	tick := time.NewTicker(max(interval, time.Millisecond))
	defer tick.Stop()
	emit := func() {
		slices.SortFunc(res.Files, func(a, b File) int {
			if d := order[a.Root] - order[b.Root]; d != 0 {
				return d
			}
			return strings.Compare(a.Path, b.Path)
		})
		res.Searched = int(searched.Load())
		if flush != nil {
			out := res
			out.Files = slices.Clone(res.Files)
			flush(out)
		}
		dirty = false
	}
	for done := false; !done; {
		select {
		case f, ok := <-found:
			if !ok {
				done = true
				break
			}
			if res.Truncated {
				continue
			}
			if left := MaxMatches - res.Matches; len(f.Matches) >= left {
				f.Matches = f.Matches[:left]
				res.Truncated = true
				cancel()
			}
			res.Files = append(res.Files, f)
			res.Matches += len(f.Matches)
			dirty = true
		case <-tick.C:
			if dirty {
				emit()
			}
		}
	}
	if err := ctx.Err(); err != nil && !res.Truncated {
		return res, err
	}
	emit()
	return res, nil
}

// walk lists a root that Git does not know, without the heavy folders.
func walk(ctx context.Context, root string, send func(string)) {
	n := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || n >= maxWalk {
			return filepath.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err == nil {
			n++
			send(filepath.ToSlash(rel))
		}
		return nil
	})
}

type worker struct {
	m        matcher
	buf, low []byte
}

// file reads a file, unless it is large or binary, and searches it.
func (w *worker) file(path string) []Match {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > maxFileSize {
		return nil
	}
	size := int(st.Size())
	if cap(w.buf) < size {
		w.buf = make([]byte, size+size/4)
	}
	buf := w.buf[:size]
	// The start first: most binary files are known by it, unread past it.
	head := min(size, binaryProbe)
	n, err := io.ReadFull(f, buf[:head])
	if err != nil && n < head || bytes.IndexByte(buf[:n], 0) >= 0 {
		return nil
	}
	if head < size {
		m, _ := io.ReadFull(f, buf[head:])
		buf = buf[:head+m]
	}
	return w.search(buf)
}

// search finds the lines of buf with a match, at most maxPerFile.
func (w *worker) search(buf []byte) []Match {
	hay := buf
	if w.m.fold {
		w.low = lowerASCII(w.low[:0], buf)
		hay = w.low
	}
	var out []Match
	line, counted := 1, 0
	for from := 0; from < len(buf) && len(out) < maxPerFile; {
		var start, end int
		if w.m.re != nil {
			loc := w.m.re.FindIndex(buf[from:])
			if loc == nil {
				break
			}
			start, end = from+loc[0], from+loc[1]
		} else {
			i := bytes.Index(hay[from:], w.m.lit)
			if i < 0 {
				break
			}
			start = from + i
			end = start + len(w.m.lit)
		}
		ls := bytes.LastIndexByte(buf[:start], '\n') + 1
		le := bytes.IndexByte(buf[start:], '\n')
		if le < 0 {
			le = len(buf)
		} else {
			le += start
		}
		line += bytes.Count(buf[counted:ls], []byte{'\n'})
		counted = ls
		out = append(out, preview(buf[ls:le], start-ls, min(end, le)-ls, line))
		from = le + 1
	}
	return out
}

// lowerASCII lowers the ASCII letters of src into dst, leaving every
// other byte, so that offsets in it are offsets in src.
func lowerASCII(dst, src []byte) []byte {
	dst = slices.Grow(dst, len(src))[:len(src)]
	for i, c := range src {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst[i] = c
	}
	return dst
}

// preview is the match's line as a list shows it: without its indent and
// line ending, and a window around the match of a long one.
func preview(line []byte, s, e, n int) Match {
	m := Match{Line: n, Col: s}
	line = bytes.TrimSuffix(line, []byte{'\r'})
	e = min(e, len(line))
	s = min(s, e)
	lo := 0
	for lo < s && (line[lo] == ' ' || line[lo] == '\t') {
		lo++
	}
	hi := len(line)
	prefix, suffix := "", ""
	if hi-lo > previewLen {
		if s-lo > previewLen/4 {
			lo = s - previewLen/4
			for lo < s && !utf8.RuneStart(line[lo]) {
				lo++
			}
			prefix = "…"
		}
		if hi-lo > previewLen {
			hi = max(lo+previewLen, min(e, lo+previewLen*2))
			for hi > e && hi < len(line) && !utf8.RuneStart(line[hi]) {
				hi--
			}
			if hi < len(line) {
				suffix = "…"
			}
		}
	}
	text := strings.ReplaceAll(string(line[lo:hi]), "\t", " ")
	m.Start, m.End = len(prefix)+s-lo, len(prefix)+min(e, hi)-lo
	m.Text = prefix + text + suffix
	if !utf8.ValidString(m.Text) {
		// Invalid bytes show as the replacement character; the match's
		// bounds move with what precedes it.
		bad := string(utf8.RuneError)
		before := strings.ToValidUTF8(m.Text[:m.Start], bad)
		mid := strings.ToValidUTF8(m.Text[m.Start:m.End], bad)
		after := strings.ToValidUTF8(m.Text[m.End:], bad)
		m.Text, m.Start, m.End = before+mid+after, len(before), len(before)+len(mid)
	}
	return m
}
