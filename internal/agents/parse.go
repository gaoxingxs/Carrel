package agents

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode"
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
	for _, data := range chunks {
		for _, line := range bytes.Split(data, []byte{'\n'}) {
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
					if obj.Name != "" {
						r.Title = compact(obj.Name)
					}
				case "message":
					if r.Title == "" && obj.Message.Role == "user" {
						r.Title = messageText(obj.Message.Content)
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
				if r.Title == "" && obj.Type == "event_msg" && obj.Payload.Type == "user_message" {
					r.Title = compact(obj.Payload.Message)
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
				if obj.CustomTitle != "" {
					r.Title = compact(obj.CustomTitle)
				} else if obj.Summary != "" && r.Title == "" {
					r.Title = compact(obj.Summary)
				} else if obj.Type == "user" && !obj.IsMeta && r.Title == "" {
					r.Title = messageText(obj.Message.Content)
				}
			}
		}
	}
	if r.Created.IsZero() {
		r.Created = modified
	}
	return r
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
			if b.Type == "text" && b.Text != "" {
				return compact(b.Text)
			}
		}
	}
	return ""
}
