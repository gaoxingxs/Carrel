package agents

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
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
	switch agent {
	case "Claude Code", "Codex", "Pi", "CodeBuddy Code":
		return true
	}
	return false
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
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := info.Size()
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

// ConversationLine is what one line of an agent's transcript adds.
func ConversationLine(agent string, line []byte) []Entry {
	switch agent {
	case "Claude Code":
		return claudeLine(line)
	case "Codex":
		return codexLine(line)
	case "Pi":
		return piLine(line)
	case "CodeBuddy Code":
		return codeBuddyEntries(line)
	}
	return nil
}

var commandName = regexp.MustCompile(`<command-name>\s*(/?[^<\s]+)\s*</command-name>`)

// personText is what the person wrote, or "" for what a program put in
// their place: reminders, a command's output, notifications. A slash
// command shows as itself.
func personText(s string) string {
	s = strings.TrimSpace(s)
	if m := commandName.FindStringSubmatch(s); m != nil {
		name := m[1]
		if !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		return name
	}
	if s == "" || strings.HasPrefix(s, "<") || strings.HasPrefix(s, "# AGENTS.md instructions") {
		return ""
	}
	return cut(s, maxMessage)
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
	for _, key := range []string{"command", "cmd", "file_path", "path", "filePath", "pattern", "url", "query", "description", "prompt", "code"} {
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

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Arguments json.RawMessage `json:"arguments"`
}

// blocks reads content that is a string or a list of blocks.
func blocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var list []block
	_ = json.Unmarshal(raw, &list)
	return list
}

func claudeLine(line []byte) []Entry {
	var o struct {
		Type              string    `json:"type"`
		IsSidechain       bool      `json:"isSidechain"`
		IsMeta            bool      `json:"isMeta"`
		IsAPIErrorMessage bool      `json:"isApiErrorMessage"`
		Timestamp         time.Time `json:"timestamp"`
		Message           struct {
			Content json.RawMessage `json:"content"`
			Model   string          `json:"model"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &o) != nil || o.IsSidechain || o.IsMeta || (o.Type != "user" && o.Type != "assistant") {
		return nil
	}
	at := millis(o.Timestamp)
	if o.Type == "assistant" && (o.IsAPIErrorMessage || o.Message.Model == "<synthetic>") {
		text := chatContent(o.Message.Content)
		if o.IsAPIErrorMessage || strings.HasPrefix(strings.ToLower(text), "api error") {
			return conversationError(text, at)
		}
	}
	var out []Entry
	for _, b := range blocks(o.Message.Content) {
		switch {
		case b.Type == "text" && o.Type == "user":
			if t := personText(b.Text); t != "" {
				out = append(out, Entry{Kind: "user", Text: t, At: at})
			}
		case b.Type == "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				out = append(out, Entry{Kind: "agent", Text: cut(t, maxMessage), At: at})
			}
		case b.Type == "tool_use":
			out = append(out, Entry{Kind: "tool", Tool: b.Name, Text: toolDetail(b.Input), At: at})
		}
	}
	return out
}

func codexLine(line []byte) []Entry {
	var o struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Payload   struct {
			Type      string          `json:"type"`
			Role      string          `json:"role"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Input     json.RawMessage `json:"input"`
			Content   json.RawMessage `json:"content"`
			Message   string          `json:"message"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &o) != nil {
		return nil
	}
	p := o.Payload
	at := millis(o.Timestamp)
	if o.Type == "event_msg" && p.Type == "error" {
		return conversationError(p.Message, at)
	}
	if o.Type != "response_item" {
		return nil
	}
	switch p.Type {
	case "message":
		var out []Entry
		for _, b := range blocks(p.Content) {
			switch {
			case p.Role == "user" && b.Type == "input_text":
				if t := personText(b.Text); t != "" {
					out = append(out, Entry{Kind: "user", Text: t, At: at})
				}
			case p.Role == "assistant" && b.Type == "output_text":
				if t := strings.TrimSpace(b.Text); t != "" {
					out = append(out, Entry{Kind: "agent", Text: cut(t, maxMessage), At: at})
				}
			}
		}
		return out
	case "function_call":
		return []Entry{{Kind: "tool", Tool: p.Name, Text: toolDetail(p.Arguments), At: at}}
	case "custom_tool_call":
		return []Entry{{Kind: "tool", Tool: p.Name, Text: toolDetail(p.Input), At: at}}
	}
	return nil
}

func piLine(line []byte) []Entry {
	var o struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Message   struct {
			Role         string          `json:"role"`
			Content      json.RawMessage `json:"content"`
			StopReason   string          `json:"stopReason"`
			ErrorMessage string          `json:"errorMessage"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &o) != nil || o.Type != "message" {
		return nil
	}
	at := millis(o.Timestamp)
	var out []Entry
	for _, b := range blocks(o.Message.Content) {
		switch {
		case o.Message.Role == "user" && b.Type == "text":
			if t := personText(b.Text); t != "" {
				out = append(out, Entry{Kind: "user", Text: t, At: at})
			}
		case o.Message.Role == "assistant" && b.Type == "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				out = append(out, Entry{Kind: "agent", Text: cut(t, maxMessage), At: at})
			}
		case o.Message.Role == "assistant" && b.Type == "toolCall":
			out = append(out, Entry{Kind: "tool", Tool: b.Name, Text: toolDetail(b.Arguments), At: at})
		}
	}
	if o.Message.Role == "assistant" && o.Message.StopReason == "error" {
		out = append(out, conversationError(o.Message.ErrorMessage, at)...)
	}
	return out
}

func codeBuddyEntries(line []byte) []Entry {
	var o struct {
		Type        string          `json:"type"`
		Role        string          `json:"role"`
		Timestamp   int64           `json:"timestamp"`
		IsSidechain bool            `json:"isSidechain"`
		IsMeta      bool            `json:"isMeta"`
		Content     json.RawMessage `json:"content"`
		Name        string          `json:"name"`
		Arguments   json.RawMessage `json:"arguments"`
		Provider    struct {
			SkipRun bool            `json:"skipRun"`
			Error   json.RawMessage `json:"error"`
		} `json:"providerData"`
	}
	if json.Unmarshal(line, &o) != nil || o.IsSidechain || o.IsMeta {
		return nil
	}
	at := o.Timestamp
	switch o.Type {
	case "message":
		if o.Role == "assistant" && chatErrorText(o.Provider.Error) != "" {
			text := chatContent(o.Content)
			if text == "" || text == "[]" || text == "null" {
				text = chatErrorText(o.Provider.Error)
			}
			if !chatAborted(text) {
				return conversationError(text, at)
			}
		}
		if o.Provider.SkipRun {
			return nil
		}
		var out []Entry
		for _, b := range blocks(o.Content) {
			switch {
			case o.Role == "user" && (b.Type == "input_text" || b.Type == "text"):
				if t := personText(b.Text); t != "" {
					out = append(out, Entry{Kind: "user", Text: t, At: at})
				}
			case o.Role == "assistant" && (b.Type == "output_text" || b.Type == "text") && !o.Provider.SkipRun:
				if t := strings.TrimSpace(b.Text); t != "" {
					out = append(out, Entry{Kind: "agent", Text: cut(t, maxMessage), At: at})
				}
			}
		}
		return out
	case "function_call":
		return []Entry{{Kind: "tool", Tool: o.Name, Text: toolDetail(o.Arguments), At: at}}
	}
	return nil
}

func conversationError(text string, at int64) []Entry {
	if text = strings.TrimSpace(text); text == "" {
		return nil
	}
	return []Entry{{Kind: "error", Text: cut(text, maxMessage), At: at}}
}
