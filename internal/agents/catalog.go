// Package agents indexes provider-owned session metadata without loading chats
// into the desktop process or writing to provider storage.
package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"

	"github.com/fsnotify/fsnotify"
)

const metadataWindow = 256 << 10

type Record = agentapi.Record
type Roots struct {
	Codex, Claude, Pi, CodeBuddy, Antigravity, OpenCode string
	ByID                                                map[agentapi.ID]string
}

func DefaultRoots() Roots {
	home, _ := os.UserHomeDir()
	r := Roots{ByID: map[agentapi.ID]string{}}
	for a := range agentregistry.Adapters() {
		if a.Root != nil {
			r.ByID[a.ID] = a.Root(home, os.Getenv)
		}
	}
	r.Codex = r.ByID["codex"]
	r.Claude = r.ByID["claude"]
	r.Pi = r.ByID["pi"]
	r.CodeBuddy = r.ByID["codebuddy"]
	r.Antigravity = r.ByID["antigravity"]
	r.OpenCode = r.ByID["opencode"]
	return r
}
func (r Roots) For(id agentapi.ID) string {
	switch id {
	case "codex":
		return r.Codex
	case "claude":
		return r.Claude
	case "pi":
		return r.Pi
	case "codebuddy":
		return r.CodeBuddy
	case "antigravity":
		return r.Antigravity
	case "opencode":
		return r.OpenCode
	}
	return r.ByID[id]
}

type source struct {
	dir, agent string
	depth      int
}

func (r Roots) sources() []source {
	var out []source
	for a := range agentregistry.Adapters() {
		root := r.For(a.ID)
		if root == "" || a.Sessions == nil || a.Sessions.Sources == nil {
			continue
		}
		for _, s := range a.Sessions.Sources(root) {
			out = append(out, source{s.Path, a.Name, s.Depth})
		}
	}
	return out
}
func (r Roots) all() []string {
	var out []string
	for a := range agentregistry.Adapters() {
		if a.Sessions != nil {
			if root := r.For(a.ID); root != "" {
				out = append(out, root)
			}
		}
	}
	return out
}

// cacheVersion changes as what a record holds does: older entries are
// parsed again.
const cacheVersion = 2

type cached struct {
	Size     int64
	Modified int64
	Record   Record
	V        int
}
type Catalog struct {
	Roots      Roots
	CachePath  string
	cache      map[string]cached
	titles     map[string]map[string]agentapi.SessionTitle
	BytesRead  int64
	Parsed     int
	watched    map[string]bool
	dirty      bool
	savedAt    time.Time
	unfinished map[string]unfinishedFile
	retryOrder []string
	// Index-only providers keep their last successful metadata snapshot.
	indexes map[agentapi.ID][]Record
}

func New(roots Roots, cachePath string) *Catalog {
	c := &Catalog{Roots: roots, CachePath: cachePath, cache: map[string]cached{}, titles: map[string]map[string]agentapi.SessionTitle{}, indexes: map[agentapi.ID][]Record{}, unfinished: map[string]unfinishedFile{}}
	if b, err := os.ReadFile(cachePath); err == nil {
		_ = json.Unmarshal(b, &c.cache)
		if c.cache == nil {
			c.cache = map[string]cached{}
		}
		for path, v := range c.cache {
			if v.V != cacheVersion {
				delete(c.cache, path)
			}
		}
	}
	return c
}

func (c *Catalog) scan(ctx context.Context, w *fsnotify.Watcher) ([]Record, error) {
	c.readTitles()
	seen := map[string]bool{}
	var firstErr error
	for _, source := range c.Roots.sources() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.addWatch(w, filepath.Dir(source.dir))
		c.addWatch(w, source.dir)
		err := filepath.WalkDir(source.dir, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if !os.IsNotExist(err) && firstErr == nil {
					firstErr = err
				}
				return nil
			}
			if d.IsDir() {
				rel, _ := filepath.Rel(source.dir, path)
				if rel != "." && (strings.Count(rel, string(os.PathSeparator))+1 > source.depth || d.Name() == "subagents" || d.Name() == "tool-results") {
					return filepath.SkipDir
				}
				c.addWatch(w, path)
				return nil
			}
			if !sessionFile(source.agent, path) {
				return nil
			}
			seen[path] = true
			c.read(path, source.agent)
			return nil
		})
		if err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	for a := range agentregistry.Adapters() {
		cap := a.Sessions
		root := c.Roots.For(a.ID)
		if cap == nil || root == "" {
			continue
		}
		if cap.Watch != nil {
			for _, path := range cap.Watch(root) {
				c.addWatch(w, path)
			}
		}
		if cap.Index != nil {
			c.readIndex(a)
		}
	}
	for path := range c.cache {
		if firstErr == nil && !seen[path] {
			delete(c.cache, path)
		}
	}
	return c.records(), firstErr
}
func sessionFile(agent, path string) bool {
	a := agentregistry.Get(agent)
	return a != nil && a.Sessions != nil && a.Sessions.Match != nil && a.Sessions.Match(path)
}
func (c *Catalog) addWatch(w *fsnotify.Watcher, path string) {
	if w == nil || c.watched[path] {
		return
	}
	if w.Add(path) == nil {
		c.watched[path] = true
	}
}
func (c *Catalog) read(path, agent string) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		delete(c.cache, path)
		delete(c.unfinished, path)
		return
	}
	old, ok := c.cache[path]
	if ok && old.Size == info.Size() && old.Modified == info.ModTime().UnixNano() {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	c.dirty = true
	// A transcript being written grows at its end. The cached size always
	// ends a complete line, so only the lines added since are read; a line
	// still being written waits for the next read.
	if ok && old.Record.ID != "" && info.Size() > old.Size {
		start := max(old.Size, info.Size()-metadataWindow)
		_, _ = f.Seek(start, io.SeekStart)
		added, err := io.ReadAll(io.LimitReader(f, info.Size()-start))
		if err != nil {
			return
		}
		c.BytesRead += int64(len(added))
		c.Parsed++
		if start > old.Size {
			i := bytes.IndexByte(added, '\n')
			if i < 0 {
				return
			}
			added = added[i+1:]
		}
		n := bytes.LastIndexByte(added, '\n') + 1
		if n == 0 {
			return
		}
		r := update(old.Record, info.ModTime(), added[:n])
		c.cache[path] = cached{info.Size() - int64(len(added)-n), info.ModTime().UnixNano(), r, cacheVersion}
		return
	}
	head, err := io.ReadAll(io.LimitReader(f, metadataWindow))
	if err != nil {
		return
	}
	c.BytesRead += int64(len(head))
	c.Parsed++
	var tail []byte
	if info.Size() > metadataWindow {
		_, _ = f.Seek(max(metadataWindow, info.Size()-metadataWindow), io.SeekStart)
		tail, _ = io.ReadAll(io.LimitReader(f, metadataWindow))
		c.BytesRead += int64(len(tail))
		if i := bytes.IndexByte(tail, '\n'); i >= 0 {
			tail = tail[i+1:]
		} else {
			tail = nil
		}
	}
	r := parse(agent, path, head, tail, info.ModTime())
	// Codex may put large base instructions on its first metadata line.
	if a := agentregistry.Get(agent); a != nil && a.Sessions != nil && a.Sessions.Metadata != nil && r.ID == "" && len(head) == metadataWindow {
		if meta, ok := a.Sessions.Metadata(path); ok {
			r = update(meta, info.ModTime(), tail)
		}
	}
	// A partially written first record is retried even without another event.
	if r.ID == "" || r.Cwd == "" {
		if bytes.IndexByte(head, '\n') < 0 {
			c.retryMetadata(path, agent, info)
		}
		return
	}
	delete(c.unfinished, path)
	end := info.Size()
	if last := tail; last != nil || info.Size() <= metadataWindow {
		if last == nil {
			last = head
		}
		end -= int64(len(last) - (bytes.LastIndexByte(last, '\n') + 1))
	}
	c.cache[path] = cached{end, info.ModTime().UnixNano(), r, cacheVersion}
}
func (c *Catalog) readTitles() {
	for a := range agentregistry.Adapters() {
		if a.Sessions != nil && a.Sessions.Titles != nil && c.Roots.For(a.ID) != "" {
			if titles := a.Sessions.Titles(c.Roots.For(a.ID)); titles != nil {
				c.titles[a.Name] = titles
			}
		}
	}
}
func (c *Catalog) records() []Record {
	byID := map[string]Record{}
	for _, v := range c.cache {
		r := v.Record
		if a := agentregistry.Get(r.Agent); a != nil && a.Sessions != nil && a.Sessions.Visible != nil && !a.Sessions.Visible(r) {
			continue // nothing asked yet, as a session that only ran a slash command
		}
		if titles := c.titles[r.Agent]; titles != nil {
			if t, ok := titles[r.ID]; ok {
				if t.Name != "" {
					r.Title = compact(t.Name)
				}
				if t.Updated.After(r.Updated) {
					r.Updated = t.Updated
				}
			}
		}
		if r.Title == "" {
			r.Title = r.Agent + " · " + r.Created.Format("01/02 15:04")
		}
		if old, ok := byID[r.Key()]; !ok || r.Updated.After(old.Updated) {
			byID[r.Key()] = r
		}
	}
	for _, records := range c.indexes {
		for _, r := range records {
			if r.Title == "" {
				r.Title = r.Agent + " · " + r.Created.Format("01/02 15:04")
			}
			if old, ok := byID[r.Key()]; !ok || r.Updated.After(old.Updated) {
				byID[r.Key()] = r
			}
		}
	}
	items := make([]Record, 0, len(byID))
	for _, r := range byID {
		items = append(items, r)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Updated.After(items[j].Updated) })
	return items
}

// saveSoon writes the cache at most every 30 s while transcripts change.
func (c *Catalog) saveSoon() {
	if c.dirty && time.Since(c.savedAt) >= 30*time.Second {
		c.save()
	}
}

func (c *Catalog) save() {
	if c.CachePath == "" {
		return
	}
	c.dirty, c.savedAt = false, time.Now()
	b, err := json.Marshal(c.cache)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.CachePath), 0700)
	f, err := os.CreateTemp(filepath.Dir(c.CachePath), ".catalog-*")
	if err != nil {
		return
	}
	name := f.Name()
	defer os.Remove(name)
	_ = f.Chmod(0600)
	_, err = f.Write(b)
	_ = f.Close()
	if err == nil {
		_ = os.Rename(name, c.CachePath)
	}
}
func (c *Catalog) Scan(ctx context.Context) ([]Record, error) {
	items, err := c.scan(ctx, nil)
	c.save()
	return items, err
}

// Run has one initial enumeration. Thereafter it parses only changed files;
// a newly created directory or an explicit refresh triggers another enumeration.
func (c *Catalog) Run(ctx context.Context, refresh <-chan struct{}, emit func([]Record)) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		items, _ := c.Scan(ctx)
		emit(items)
		retry := time.NewTicker(time.Second)
		defer retry.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-retry.C:
				if c.retryUnfinished() {
					emit(c.records())
					c.saveSoon()
				}
			case <-refresh:
				items, _ = c.Scan(ctx)
				emit(items)
			}
		}
	}
	defer w.Close()
	c.watched = map[string]bool{}
	for _, root := range c.Roots.all() {
		c.addWatch(w, root)
		c.addWatch(w, filepath.Dir(root))
	}
	items, _ := c.scan(ctx, w)
	emit(items)
	c.save()
	retry := time.NewTicker(time.Second)
	defer retry.Stop()
	pending := map[string]bool{}
	full := false
	changedIndexes := map[agentapi.ID]bool{}
	var timer *time.Timer
	var tick <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	schedule := func() {
		if tick != nil {
			return
		} // Continuous writes must not starve updates.
		if timer == nil {
			timer = time.NewTimer(400 * time.Millisecond)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(400 * time.Millisecond)
		}
		tick = timer.C
	}
	defer func() {
		if c.dirty {
			c.save()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retry.C:
			if c.retryUnfinished() {
				emit(c.records())
				c.saveSoon()
			}
		case <-refresh:
			full = true
			schedule()
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
			full = true
			schedule()
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if e.Op == fsnotify.Chmod {
				continue
			}
			if a := c.indexOwner(e.Name); a != nil {
				changedIndexes[a.ID] = true
				schedule()
			} else if c.provider(e.Name) != "" || c.titleFile(e.Name) {
				pending[e.Name] = true
				schedule()
			} else if e.Op&(fsnotify.Remove|fsnotify.Rename) != 0 && c.watched[e.Name] {
				delete(c.watched, e.Name)
				full = true
				schedule()
			} else if e.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(e.Name); err == nil && info.IsDir() && c.relevantDir(e.Name) {
					full = true
					schedule()
				}
			}
		case <-tick:
			tick = nil
			if full {
				items, _ = c.scan(ctx, w)
			} else {
				for id := range changedIndexes {
					c.readIndex(agentregistry.Get(string(id)))
				}
				for path := range pending {
					if c.titleFile(path) {
						c.readTitles()
					} else if agent := c.provider(path); agent != "" {
						c.read(path, agent)
					}
				}
				items = c.records()
			}
			pending = map[string]bool{}
			full = false
			clear(changedIndexes)
			emit(items)
			c.saveSoon()
		}
	}
}

// A failed or partially written index keeps the last known conversations.
func (c *Catalog) readIndex(a *agentapi.Adapter) {
	if records, err := a.Sessions.Index(c.Roots.For(a.ID)); err == nil {
		c.indexes[a.ID] = records
	}
}

func within(root, path string) bool {
	r, err := filepath.Rel(root, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(os.PathSeparator))
}
func (c *Catalog) provider(path string) string {
	for _, s := range c.Roots.sources() {
		if within(s.dir, path) && sessionFile(s.agent, path) && !strings.Contains(path, string(os.PathSeparator)+"subagents"+string(os.PathSeparator)) {
			return s.agent
		}
	}
	return ""
}
func (c *Catalog) relevantDir(path string) bool {
	for _, root := range c.Roots.all() {
		if within(root, path) || within(path, root) {
			return true
		}
	}
	return false
}

func (c *Catalog) indexOwner(path string) *agentapi.Adapter {
	for a := range agentregistry.Adapters() {
		if a.Sessions != nil && a.Sessions.IndexFile != nil && a.Sessions.IndexFile(c.Roots.For(a.ID), path) {
			return a
		}
	}
	return nil
}
func (c *Catalog) titleFile(path string) bool {
	for a := range agentregistry.Adapters() {
		if a.Sessions != nil && a.Sessions.TitleFile != nil && a.Sessions.TitleFile(c.Roots.For(a.ID), path) {
			return true
		}
	}
	return false
}
