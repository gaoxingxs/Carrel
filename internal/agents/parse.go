package agents

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode"
)

// How a title was found, worst first: a better one replaces it.
const (
	titleFirst   = 1 + iota // the first message
	titleSummary            // a summary of the conversation
	titleAI                 // the title the agent gave it
	titleSet                // the title the person gave it (/rename, /name)
)

func compact(s string) string {
	r := []rune(strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " "))
	if len(r) > 90 {
		return string(r[:90]) + "…"
	}
	return string(r)
}

func parse(agent, path string, head, tail []byte, modified time.Time) Record {
	return update(Record{Agent: agent, Path: path}, modified, head, tail)
}

// update applies transcript lines to what is known of a record: all of a new
// transcript's metadata window, or only the lines appended since.
func update(r Record, modified time.Time, chunks ...[]byte) Record {
	agent := r.Agent
	r.Updated = modified
	// name takes a title unless a better one was found: the first message
	// once, then the latest of each better kind.
	name := func(rank int, text string) {
		if text = compact(text); text != "" && (rank > r.TitleRank || rank == r.TitleRank && rank > titleFirst) {
			r.Title, r.TitleRank = text, rank
		}
	}
	for _, data := range chunks {
		for _, line := range bytes.Split(data, []byte{'\n'}) {
			if agent == "CodeBuddy Code" {
				codeBuddyLine(&r, line, name)
				continue
			}
			var obj struct {
				Type        string    `json:"type"`
				ID          string    `json:"id"`
				Name        string    `json:"name"`
				SessionID   string    `json:"sessionId"`
				Cwd         string    `json:"cwd"`
				Timestamp   time.Time `json:"timestamp"`
				IsSidechain bool      `json:"isSidechain"`
				IsMeta      bool      `json:"isMeta"`
				Summary     string    `json:"summary"`
				CustomTitle string    `json:"customTitle"`
				AITitle     string    `json:"aiTitle"`
				Payload     struct {
					ID        string          `json:"id"`
					Cwd       string          `json:"cwd"`
					Timestamp time.Time       `json:"timestamp"`
					Source    json.RawMessage `json:"source"`
					Type      string          `json:"type"`
					Message   string          `json:"message"`
				} `json:"payload"`
				Message struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &obj) != nil {
				continue
			}
			if agent == "Pi" {
				// A header, then a tree of entries; /name adds session_info.
				switch obj.Type {
				case "session":
					r.ID, r.Cwd, r.Created = obj.ID, obj.Cwd, obj.Timestamp
				case "session_info":
					name(titleSet, obj.Name)
				case "message":
					if obj.Message.Role == "user" {
						name(titleFirst, messageText(obj.Message.Content))
					}
				}
			} else if agent == "Codex" {
				if obj.Type == "session_meta" {
					if bytes.Contains(obj.Payload.Source, []byte("subagent")) {
						return Record{}
					}
					r.ID = obj.Payload.ID
					r.Cwd = obj.Payload.Cwd
					r.Created = obj.Payload.Timestamp
				}
				if obj.Type == "event_msg" && obj.Payload.Type == "user_message" {
					name(titleFirst, obj.Payload.Message)
				}
			} else {
				if obj.IsSidechain {
					continue
				}
				if obj.SessionID != "" {
					r.ID = obj.SessionID
				}
				if obj.Cwd != "" {
					r.Cwd = obj.Cwd
				}
				if r.Created.IsZero() && !obj.Timestamp.IsZero() {
					r.Created = obj.Timestamp
				}
				switch {
				case obj.CustomTitle != "":
					name(titleSet, obj.CustomTitle)
				case obj.AITitle != "":
					name(titleAI, obj.AITitle)
				case obj.Summary != "":
					name(titleSummary, obj.Summary)
				case obj.Type == "user" && !obj.IsMeta:
					name(titleFirst, messageText(obj.Message.Content))
				}
			}
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
}

// codeBuddyLine applies a line of a CodeBuddy Code transcript, which is
// Claude Code's in outline: the session and folder on each line, a title
// the agent gave it (ai-title) or the person (custom-title), and messages
// whose content is input_text blocks, with times in Unix milliseconds.
func codeBuddyLine(r *Record, line []byte, name func(int, string)) {
	var obj struct {
		Type        string          `json:"type"`
		Role        string          `json:"role"`
		SessionID   string          `json:"sessionId"`
		Cwd         string          `json:"cwd"`
		Timestamp   int64           `json:"timestamp"`
		IsSidechain bool            `json:"isSidechain"`
		IsMeta      bool            `json:"isMeta"`
		Summary     string          `json:"summary"`
		CustomTitle string          `json:"customTitle"`
		AITitle     string          `json:"aiTitle"`
		Content     json.RawMessage `json:"content"`
		Provider    struct {
			Source string `json:"source"`
			// SkipRun marks a slash command's own output, not a request.
			SkipRun bool `json:"skipRun"`
		} `json:"providerData"`
	}
	if json.Unmarshal(line, &obj) != nil || obj.IsSidechain {
		return
	}
	// The transcript's session is its first; a subagent's (agent-…) is
	// not, nor is any that comes later, which would make it another.
	if r.ID == "" && obj.SessionID != "" && !strings.HasPrefix(obj.SessionID, "agent-") {
		r.ID = obj.SessionID
	}
	if obj.Cwd != "" {
		r.Cwd = obj.Cwd
	}
	if r.Created.IsZero() && obj.Timestamp > 0 {
		r.Created = time.UnixMilli(obj.Timestamp)
	}
	switch {
	case obj.CustomTitle != "":
		name(titleSet, obj.CustomTitle)
	case obj.AITitle != "":
		name(titleAI, obj.AITitle)
	case obj.Type == "summary" && obj.Provider.Source != "initial-user-message":
		// The summary of the first message is that message cut short.
		name(titleSummary, obj.Summary)
	case obj.Type == "message" && obj.Role == "user" && !obj.IsMeta && !obj.Provider.SkipRun:
		name(titleFirst, messageText(obj.Content))
	}
}

func messageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return compact(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if (b.Type == "text" || b.Type == "input_text") && b.Text != "" {
				return compact(b.Text)
			}
		}
	}
	return ""
}
