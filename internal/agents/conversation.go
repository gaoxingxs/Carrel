package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"

	"carrel/internal/agentregistry"
)

// Entry is one thing said or done in a conversation, as a phone lists it: a
// message of the person's or the agent's, or a tool the agent ran.
type Entry struct {
	Kind string `json:"kind"`           // user, agent, tool or error
	Text string `json:"text,omitempty"` // the message; for a tool, what it was given, in a line
	Tool string `json:"tool,omitempty"`
	At   int64  `json:"at,omitempty"` // Unix milliseconds
}

// Conversations are read from these agents' transcripts.
func HasConversation(agent string) bool {
	a := agentregistry.Get(agent)
	return a != nil && a.Conversation != nil
}

const (
	maxMessage = 16 << 10 // a message longer is cut there
	maxDetail  = 200      // a tool's line
)

// ReadConversation reads the entries of a transcript from offset from on,
// as far as its last whole line, and returns the offset after that line.
// A from below 0 reads the end of the transcript: its last -from bytes,
// from the first whole line in them.
func ReadConversation(agent, path string, from int64) ([]Entry, int64, error) {
	if store := transcriptStore(agent); store != nil {
		if from < 0 {
			entries, _, err := readStoreTail(context.Background(), agent, path, -from, nil)
			records, e := store.Index(context.Background(), path)
			if err == nil {
				err = e
			}
			return entries, int64(len(records)), err
		}
		records, err := store.Index(context.Background(), path)
		if err != nil {
			return nil, from, err
		}
		if from > int64(len(records)) {
			from = 0
		}
		var entries []Entry
		for ; from < int64(len(records)); from++ {
			b, err := store.Read(context.Background(), path, records[from].Key)
			if err != nil {
				return entries, from, err
			}
			entries = append(entries, ConversationLine(agent, b)...)
		}
		return entries, from, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	return readConversation(f, info.Size(), agent, from)
}

func readConversation(f *os.File, size int64, agent string, from int64) ([]Entry, int64, error) {
	skipFirst := false
	if from < 0 {
		from, skipFirst = max(0, size+from), size+from > 0
	}
	if from > size {
		// Rewritten shorter: read it again from the start.
		from = 0
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(io.LimitReader(f, size-from))
	if err != nil {
		return nil, 0, err
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	data = data[:end]
	if skipFirst {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	var entries []Entry
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if len(line) > 0 {
			entries = append(entries, ConversationLine(agent, line)...)
		}
	}
	return entries, from + int64(end), nil
}

// ConversationReader follows a compact transcript without mistaking a replaced
// or rewritten file for appended messages. Fingerprints cover only 512 bytes;
// unchanged files read no contents, and initial reads stay tail-bounded.
type ConversationReader struct {
	Agent, Path    string
	info           os.FileInfo
	at             int64
	headLen        int64
	head, boundary [32]byte
	storeStamp     string
	storeRevision  string
}

func (r *ConversationReader) Scan(tail int64) (entries []Entry, reset bool, err error) {
	if store := transcriptStore(r.Agent); store != nil {
		stamp, err := store.Fingerprint(r.Path)
		if err != nil {
			return nil, false, err
		}
		if stamp == r.storeStamp {
			return nil, false, nil
		}
		records, err := store.Index(context.Background(), r.Path)
		if err != nil {
			return nil, false, err
		}
		revision := storeRevision(records)
		if revision == r.storeRevision {
			r.storeStamp = stamp
			return nil, false, nil
		}
		entries, _, err := readStoreRecords(context.Background(), r.Agent, r.Path, max(1, tail), records, nil)
		if err != nil {
			return nil, false, err
		}
		r.storeStamp = stamp
		r.storeRevision = revision
		return entries, true, nil
	}
	f, err := os.Open(r.Path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if r.info != nil && os.SameFile(r.info, info) && r.info.Size() == info.Size() && r.info.ModTime() == info.ModTime() {
		return nil, false, nil
	}
	reset = r.info == nil || !os.SameFile(r.info, info) || info.Size() < r.at || info.Size()-r.at > tail
	if !reset {
		reset = info.Size() == r.info.Size() || chatDigest(f, 0, r.headLen) != r.head || chatDigest(f, max(0, r.at-256), r.at) != r.boundary
	}
	from := r.at
	if reset {
		from = -tail
	}
	entries, next, err := readConversation(f, info.Size(), r.Agent, from)
	if err != nil {
		return nil, false, err
	}
	r.info, r.at = info, next
	r.headLen = min(next, 256)
	r.head, r.boundary = chatDigest(f, 0, r.headLen), chatDigest(f, max(0, next-256), next)
	return entries, reset, nil
}

// ConversationLine projects the same decoded messages as desktop Chat.
func ConversationLine(agent string, line []byte) []Entry { return PhoneEntries(ChatLine(agent, line)) }

func PhoneEntries(messages []ChatMessage) []Entry {
	var out []Entry
	for _, m := range messages {
		e := Entry{Kind: m.Kind, Text: cut(m.Text, maxMessage), Tool: m.Tool, At: m.At}
		switch m.Kind {
		case "user", "agent", "error":
		case "tool":
			raw := json.RawMessage(m.Text)
			if !json.Valid(raw) {
				raw, _ = json.Marshal(m.Text)
			}
			e.Text = toolDetail(raw)
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}

// toolDetail is the part of a tool's input that says what it does.
func toolDetail(input json.RawMessage) string {
	var s string
	if json.Unmarshal(input, &s) == nil {
		// Arguments as a JSON string, as Codex and CodeBuddy write them,
		// or a free-form input.
		var inner json.RawMessage
		if json.Unmarshal([]byte(s), &inner) == nil && len(inner) > 0 && inner[0] == '{' {
			return toolDetail(inner)
		}
		return oneLine(s)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	for _, key := range []string{"command", "cmd", "file_path", "path", "filePath", "pattern", "url", "query", "CommandLine", "Path", "TargetFile", "toolSummary", "description", "prompt", "code"} {
		var v string
		if json.Unmarshal(m[key], &v) == nil && v != "" {
			return oneLine(v)
		}
		var list []string
		if json.Unmarshal(m[key], &list) == nil && len(list) > 0 {
			return oneLine(strings.Join(list, " "))
		}
	}
	return ""
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i]) + " …"
	}
	return cut(s, maxDetail)
}
