package agents

import (
	"encoding/json"
	"strings"
)

func chatError(base ChatMessage, text string) []ChatMessage {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	base.Kind, base.Text, base.Error = "error", text, true
	return []ChatMessage{base}
}

// Keep the provider's human-readable message; stack traces and arbitrary
// provider metadata are not chat prose.
func chatErrorText(raw json.RawMessage) string {
	if text := rawString(raw); text != "" {
		return text
	}
	var value struct{ Message string }
	if json.Unmarshal(raw, &value) == nil {
		return value.Message
	}
	return ""
}

func chatAborted(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "interrupted by user", "operation aborted", "this operation was aborted", "request aborted", "aborted":
		return true
	}
	return false
}
