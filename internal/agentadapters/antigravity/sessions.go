package antigravity

import (
	"bytes"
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
// message and when it changed. The databases are checked for existence,
// never opened. Activity comes from timestamps inside the index/transcript:
// opening the CLI can touch old databases and create empty WAL files.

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
		Internal bool `json:"is_internal"`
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
	// Storage/cache mtimes describe bookkeeping, not conversation activity.
	// They must not advance Updated and resurrect a removed conversation.
	add := func(id, cwd, title string, rank int, updated time.Time) {
		db := filepath.Join(root, "conversations", id+".db")
		_, err := os.Stat(db)
		if err != nil || cwd == "" {
			return // deleted, and no longer resumed; or of no folder
		}
		started, activity, first := antigravityTranscript(root, id)
		if activity.After(updated) {
			updated = activity
		}
		if title == "" && first != "" {
			title, rank = first, format.TitleFirst
		}
		transcript := transcriptPath(root, id)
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
		add(s.ID, WorkspacePath(s.WorkspaceURIs), title, rank, s.UpdatedAt)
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
		if _, _, first := antigravityTranscript(root, id); first == "" {
			continue
		}
		if folders == nil {
			folders = antigravityFolders(root)
		}
		add(id, folders[id], "", 0, time.Time{})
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

// antigravityTranscript reads the beginning and latest activity from bounded
// head/tail windows. Exporting the same transcript again must not count as
// new activity; only timestamps in complete steps advance the conversation.
func antigravityTranscript(root, id string) (started, updated time.Time, first string) {
	f, err := os.Open(transcriptPath(root, id))
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return
	}
	read := func(data []byte, head bool) {
		for line := range bytes.SplitSeq(data, []byte{'\n'}) {
			var step struct {
				Type      string    `json:"type"`
				Content   string    `json:"content"`
				CreatedAt time.Time `json:"created_at"`
			}
			if json.Unmarshal(line, &step) != nil || step.Type == "" {
				continue
			}
			if step.CreatedAt.After(updated) {
				updated = step.CreatedAt
			}
			if head {
				if started.IsZero() {
					started = step.CreatedAt
				}
				if first == "" && step.Type == "USER_INPUT" {
					first = UserRequest(step.Content)
				}
			}
		}
	}
	head, _ := io.ReadAll(io.LimitReader(f, metadataWindow))
	read(head, true)
	if info.Size() > metadataWindow {
		if _, err := f.Seek(info.Size()-metadataWindow, io.SeekStart); err == nil {
			tail, _ := io.ReadAll(io.LimitReader(f, metadataWindow))
			// The tail may start inside a JSON record.
			if _, rest, ok := bytes.Cut(tail, []byte{'\n'}); ok {
				read(rest, false)
			}
		}
	}
	return started, updated, first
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
