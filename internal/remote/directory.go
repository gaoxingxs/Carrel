package remote

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"sync"
)

const CapabilityDirectory = "directory/1"
const CapabilityHistory = "history/1"

// SessionKey scopes stable records to their owner. Terminal addresses and
// provider conversation IDs are deliberately not part of this key.
type SessionKey struct {
	HostID string `json:"hostId"`
	ID     string `json:"id"`
}

// DirectoryEntry describes metadata only. Paths are display data, never
// commands for the visiting computer. ID is unique within Kind and host.
type DirectoryEntry struct {
	Kind       string   `json:"kind"` // project, checkout, session
	ID         string   `json:"id"`
	Project    string   `json:"project,omitempty"`
	Checkout   string   `json:"checkout,omitempty"`
	Parent     string   `json:"parent,omitempty"`
	Name       string   `json:"name"`
	Path       string   `json:"path,omitempty"`
	Branch     string   `json:"branch,omitempty"`
	Agent      string   `json:"agent,omitempty"`
	State      string   `json:"state,omitempty"` // running, starting, stopped, unknown
	RunID      string   `json:"runId,omitempty"`
	TerminalID string   `json:"terminalId,omitempty"` // legacy input/view mapping
	Updated    int64    `json:"updated,omitempty"`
	Chat       bool     `json:"chat,omitempty"`
	Terminal   string   `json:"terminal,omitempty"` // stream, preview, snapshot
	Resume     string   `json:"resume,omitempty"`   // resume or restart
	Missing    bool     `json:"missing,omitempty"`
	Launch     []string `json:"launch,omitempty"`
}

type DirectoryHost interface {
	Directory(context.Context) ([]DirectoryEntry, error)
}

// HistoryHost reads a bounded persisted terminal snapshot without creating a
// live terminal or starting a process. Bytes are terminal escapes, not chat.
type HistoryHost interface {
	History(context.Context, string) ([]byte, int, int, error)
}

type ConversationSource struct {
	Agent, Path string
	Running     bool
}

type ConversationHost interface {
	Conversation(context.Context, string) (ConversationSource, error)
}

type DirectoryPage struct {
	T        string           `json:"t"`
	Token    string           `json:"token,omitempty"`
	HostID   string           `json:"hostId"`
	Epoch    string           `json:"serverEpoch"`
	Revision uint64           `json:"revision"`
	Reset    bool             `json:"reset"`
	Entries  []DirectoryEntry `json:"entries"`
	Removed  []DirectoryEntry `json:"removed,omitempty"`
	Bindings []SessionBinding `json:"bindings,omitempty"`
	Next     string           `json:"next,omitempty"`
	Error    string           `json:"error,omitempty"`
}

// A discovered provider record can replace a provisional record. Send the
// mapping explicitly; a client must never infer it from a display name.
type SessionBinding struct {
	From  string `json:"from"`
	To    string `json:"to"`
	RunID string `json:"runId"`
}

type directoryChange struct {
	revision uint64
	entries  []DirectoryEntry
	removed  []DirectoryEntry
	bindings []SessionBinding
}

type directoryIndex struct {
	mu       sync.Mutex
	refresh  sync.Mutex
	revision uint64
	entries  []DirectoryEntry
	changes  []directoryChange
}

func entryKey(e DirectoryEntry) string { return e.Kind + ":" + e.ID }

func (d *directoryIndex) update(entries []DirectoryEntry) {
	entries = slices.Clone(entries)
	for i := range entries {
		entries[i].Launch = slices.Clone(entries[i].Launch)
	}
	slices.SortFunc(entries, func(a, b DirectoryEntry) int { return cmp.Compare(entryKey(a), entryKey(b)) })
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.revision != 0 && reflect.DeepEqual(d.entries, entries) {
		return
	}
	before := make(map[string]DirectoryEntry, len(d.entries))
	runs := make(map[string]string)
	for _, e := range d.entries {
		before[entryKey(e)] = e
		if e.Kind == "session" && e.RunID != "" {
			runs[e.RunID] = e.ID
		}
	}
	d.revision++
	change := directoryChange{revision: d.revision}
	for _, e := range entries {
		old, found := before[entryKey(e)]
		if !found || !reflect.DeepEqual(old, e) {
			change.entries = append(change.entries, e)
		}
		delete(before, entryKey(e))
		if from := runs[e.RunID]; from != "" && from != e.ID && e.Kind == "session" {
			change.bindings = append(change.bindings, SessionBinding{From: from, To: e.ID, RunID: e.RunID})
		}
	}
	for _, e := range before {
		change.removed = append(change.removed, DirectoryEntry{Kind: e.Kind, ID: e.ID})
	}
	slices.SortFunc(change.removed, func(a, b DirectoryEntry) int { return cmp.Compare(entryKey(a), entryKey(b)) })
	d.entries = entries
	d.changes = append(d.changes, change)
	// Both the change count and retained entry count are bounded. Clients
	// falling behind request a fresh paginated snapshot.
	for len(d.changes) > 64 || d.changeSize() > 4096 && len(d.changes) > 0 {
		d.changes = d.changes[1:]
	}
}

func (d *directoryIndex) changeSize() int {
	n := 0
	for _, c := range d.changes {
		n += len(c.entries) + len(c.removed) + len(c.bindings)
	}
	return n
}

func (d *directoryIndex) page(since, revision uint64, cursor string, limit int) DirectoryPage {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := DirectoryPage{T: "directory", Revision: d.revision, Entries: []DirectoryEntry{}}
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	if cursor != "" && revision != d.revision {
		p.Error = "directory_changed"
		return p
	}
	start := 0
	if cursor != "" {
		var err error
		start, err = strconv.Atoi(cursor)
		if err != nil || start < 0 {
			p.Error = "invalid_cursor"
			return p
		}
	}
	p.Reset = since == 0 || since > d.revision || len(d.changes) == 0 && since != d.revision || len(d.changes) > 0 && since < d.changes[0].revision-1
	entries := d.entries
	if !p.Reset {
		// Coalesce intermediate updates so each entity appears once.
		changed := map[string]DirectoryEntry{}
		removed := map[string]DirectoryEntry{}
		for _, c := range d.changes {
			if c.revision <= since {
				continue
			}
			for _, e := range c.entries {
				changed[entryKey(e)] = e
				delete(removed, entryKey(e))
			}
			for _, e := range c.removed {
				removed[entryKey(e)] = e
				delete(changed, entryKey(e))
			}
			p.Bindings = append(p.Bindings, c.bindings...)
		}
		entries = nil
		for _, e := range changed {
			entries = append(entries, e)
		}
		for _, e := range removed {
			p.Removed = append(p.Removed, e)
		}
		slices.SortFunc(entries, func(a, b DirectoryEntry) int { return cmp.Compare(entryKey(a), entryKey(b)) })
		// Large deltas use a fresh snapshot rather than an unbounded frame.
		if len(entries)+len(p.Removed)+len(p.Bindings) > limit {
			p.Reset, p.Removed, p.Bindings = true, nil, nil
			entries = d.entries
		}
	}
	if start > len(entries) {
		p.Error = "invalid_cursor"
		return p
	}
	end := min(start+limit, len(entries))
	p.Entries = append(p.Entries, entries[start:end]...)
	if end < len(entries) {
		p.Next = strconv.Itoa(end)
	}
	return p
}

func (p *peer) directory(r request, host Host) {
	if !p.supports(CapabilityDirectory) {
		return
	}
	h, ok := host.(DirectoryHost)
	if !ok {
		return
	}
	// The reader calls this synchronously: a flood cannot create an
	// unbounded collection of requests waiting for the main thread.
	d := &p.s.directory
	d.refresh.Lock()
	entries, err := h.Directory(p.ctx)
	if err == nil {
		d.update(entries)
	}
	d.refresh.Unlock()
	page := d.page(r.Since, r.Revision, r.Cursor, r.Limit)
	page.Token, page.HostID, page.Epoch = r.Token, HostIdentity(p.s.key.Public), p.epoch
	if err != nil {
		page.Error = err.Error()
	}
	p.deliver(p.ctx, page)
}

func (p *peer) history(r request, host Host) {
	if !p.supports(CapabilityHistory) {
		return
	}
	h, ok := host.(HistoryHost)
	if !ok {
		return
	}
	data, cols, rows, err := h.History(p.ctx, r.ID)
	if len(data) > 4<<20 {
		data, err = nil, errors.New("snapshot_too_large")
	}
	msg := map[string]any{"t": "history", "id": r.ID, "token": r.Token, "cols": cols, "rows": rows, "data": data, "snapshot": true}
	if err != nil {
		msg["error"] = err.Error()
	}
	p.deliver(p.ctx, msg)
}
