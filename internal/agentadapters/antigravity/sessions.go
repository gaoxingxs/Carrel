package antigravity

import (
	"bufio"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

// Antigravity CLI keeps each conversation in a SQLite database
// (conversations/<id>.db), and an index of them as JSON
// (cache/conversation_metadata.json): each one's folder, title, first
// message and when it changed. The index is read; the databases are only
// looked at, for when each last changed, and are never opened.

const antigravityAgent = "Antigravity CLI"

type antigravityIndex struct {
	Conversations map[string]struct {
		Summary struct {
			ID            string
			Title         string
			Preview       string
			NumSteps      int
			UpdatedAt     time.Time
			WorkspaceURIs []string
			Internal      bool
		} `json:"summary"`
		Internal     bool      `json:"is_internal"`
		LastModified time.Time `json:"last_modified_time"`
	} `json:"conversations"`
}

// antigravityIndexPath is the index of root's conversations.
func antigravityIndexPath(root string) string {
	return filepath.Join(root, "cache", "conversation_metadata.json")
}

// antigravityFile: path is the index, the folders conversations were last
// opened from, or a conversation's database, whose change changes the
// conversations listed.
func indexFile(root, path string) bool {
	if root == "" {
		return false
	}
	if p := filepath.Clean(path); p == antigravityIndexPath(root) || p == filepath.Join(root, "cache", "last_conversations.json") {
		return true
	}
	if rel, err := filepath.Rel(filepath.Join(root, "brain"), path); err == nil && !strings.HasPrefix(rel, "..") && (filepath.Base(path) == "transcript.jsonl" || filepath.Base(path) == "transcript_full.jsonl") {
		return true
	}
	dir := filepath.Join(root, "conversations")
	return filepath.Dir(path) == dir && (strings.HasSuffix(path, ".db") || strings.HasSuffix(path, ".db-wal"))
}

// readAntigravity lists the conversations of an Antigravity CLI data
// folder that have messages and a folder they worked in; nothing for a
// folder without an index.
func readAntigravity(root string) ([]agentapi.Record, error) {
	b, err := os.ReadFile(antigravityIndexPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var index antigravityIndex
	if err := json.Unmarshal(b, &index); err != nil {
		return nil, err
	}
	var out []agentapi.Record
	// add lists a conversation whose database is there, as of when it
	// last changed; its transcript gives when it began, and its first
	// request where the index has no words for it.
	add := func(id, cwd, title string, rank int, times ...time.Time) {
		db := filepath.Join(root, "conversations", id+".db")
		info, err := os.Stat(db)
		if err != nil || cwd == "" {
			return // deleted, and no longer resumed; or of no folder
		}
		updated := info.ModTime()
		if wal, err := os.Stat(db + "-wal"); err == nil {
			times = append(times, wal.ModTime())
		}
		for _, t := range times {
			if t.After(updated) {
				updated = t
			}
		}
		started, first := antigravityTranscript(root, id)
		if title == "" && first != "" {
			title, rank = first, format.TitleFirst
		}
		transcript := transcriptPath(root, id)
		if st, err := os.Stat(transcript); err == nil && st.ModTime().After(updated) {
			updated = st.ModTime()
		}
		r := agentapi.Record{Agent: antigravityAgent, ID: id, Cwd: cwd, Path: transcript, Updated: updated, Created: started, Title: format.Compact(title), TitleRank: rank}
		if r.Created.IsZero() || r.Created.After(updated) {
			r.Created = updated
		}
		out = append(out, r)
	}
	for id, c := range index.Conversations {
		s := c.Summary
		if s.ID == "" {
			s.ID = id
		}
		if c.Internal || s.Internal || s.NumSteps == 0 && s.Preview == "" && s.Title == "" {
			continue // nothing was asked in it
		}
		title, rank := s.Preview, format.TitleFirst
		if s.Title != "" {
			title, rank = s.Title, format.TitleAI
		}
		add(s.ID, WorkspacePath(s.WorkspaceURIs), title, rank, c.LastModified, s.UpdatedAt)
	}
	// The index lags: a conversation not yet in it is listed once its
	// transcript holds a request, in the folder it was last opened from.
	dbs, _ := filepath.Glob(filepath.Join(root, "conversations", "*.db"))
	var folders map[string]string
	for _, db := range dbs {
		id := strings.TrimSuffix(filepath.Base(db), ".db")
		if _, ok := index.Conversations[id]; ok {
			continue
		}
		if _, first := antigravityTranscript(root, id); first == "" {
			continue
		}
		if folders == nil {
			folders = antigravityFolders(root)
		}
		add(id, folders[id], "", 0)
	}
	return out, nil
}

// antigravityFolders are the folders conversations were last opened from,
// by conversation (cache/last_conversations.json holds the reverse).
func antigravityFolders(root string) map[string]string {
	folders := map[string]string{}
	b, err := os.ReadFile(filepath.Join(root, "cache", "last_conversations.json"))
	if err != nil {
		return folders
	}
	var last map[string]string
	if json.Unmarshal(b, &last) == nil {
		for dir, id := range last {
			folders[id] = filepath.Clean(dir)
		}
	}
	return folders
}

// workspacePath is the first folder of a conversation's workspaces, given
// as file URIs.
func WorkspacePath(uris []string) string {
	for _, s := range uris {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "file" || u.Path == "" {
			continue
		}
		p := u.Path
		if runtime.GOOS == "windows" {
			// file:///D:/dev is /D:/dev; file://server/share a share.
			if len(p) > 2 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			} else if u.Host != "" {
				p = "//" + u.Host + p
			}
		}
		return filepath.Clean(filepath.FromSlash(p))
	}
	return ""
}

// antigravityTranscript is when a conversation began and the first thing
// asked in it, as its transcript has them, read no further than the
// metadata window; zero and "" without one.
func antigravityTranscript(root, id string) (started time.Time, first string) {
	f, err := os.Open(transcriptPath(root, id))
	if err != nil {
		return time.Time{}, ""
	}
	defer f.Close()
	s := bufio.NewScanner(io.LimitReader(f, metadataWindow))
	s.Buffer(make([]byte, 0, 64<<10), metadataWindow)
	for s.Scan() && first == "" {
		var step struct {
			Type      string    `json:"type"`
			Content   string    `json:"content"`
			CreatedAt time.Time `json:"created_at"`
		}
		if json.Unmarshal(s.Bytes(), &step) != nil {
			continue
		}
		if started.IsZero() {
			started = step.CreatedAt
		}
		if step.Type == "USER_INPUT" {
			first = UserRequest(step.Content)
		}
	}
	return started, first
}

// userRequest is what the person wrote, which the CLI wraps in
// <USER_REQUEST> beside metadata of its own.
func UserRequest(content string) string {
	if _, rest, ok := strings.Cut(content, "<USER_REQUEST>"); ok {
		content, _, _ = strings.Cut(rest, "</USER_REQUEST>")
	}
	return strings.TrimSpace(content)
}

const metadataWindow = 256 << 10

func transcriptPath(root, id string) string {
	for _, name := range []string{"transcript_full.jsonl", "transcript.jsonl"} {
		path := filepath.Join(root, "brain", id, ".system_generated", "logs", name)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return "" // The database alone cannot supply Chat; keep Terminal available.
}

func sessions() *agentapi.Sessions {
	return &agentapi.Sessions{Index: readAntigravity, IndexFile: indexFile, Watch: func(root string) []string {
		dirs := []string{root, filepath.Join(root, "cache"), filepath.Join(root, "conversations"), filepath.Join(root, "brain")}
		brain, _ := os.ReadDir(filepath.Join(root, "brain"))
		for _, d := range brain {
			if d.IsDir() {
				base := filepath.Join(root, "brain", d.Name())
				dirs = append(dirs, base, filepath.Join(base, ".system_generated"), filepath.Join(base, ".system_generated", "logs"))
			}
		}
		return dirs
	}}
}
