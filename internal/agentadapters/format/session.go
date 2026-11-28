package format

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"carrel/internal/agentapi"
)

type SessionRecord struct {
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

func Compact(s string) string {
	r := []rune(strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " "))
	if len(r) > 90 {
		return string(r[:90]) + "…"
	}
	return string(r)
}
func MessageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return Compact(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if (b.Type == "text" || b.Type == "input_text") && b.Text != "" {
				return Compact(b.Text)
			}
		}
	}
	return ""
}

const (
	TitleFirst = 1 + iota
	TitleSummary
	TitleAI
	TitleSet
)

func SetTitle(r *agentapi.Record, rank int, text string) {
	if text = Compact(text); text != "" && (rank > r.TitleRank || rank == r.TitleRank && rank > TitleFirst) {
		r.Title, r.TitleRank = text, rank
	}
}
