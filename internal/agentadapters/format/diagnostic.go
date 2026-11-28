package format

import (
	"crypto/sha256"
	"strings"

	"carrel/internal/agentapi"
)

func Diagnostic(screen string, marker func(string) (string, bool)) agentapi.Diagnostic {
	if len(screen) > 32<<10 {
		screen = screen[len(screen)-(32<<10):]
		if n := strings.IndexByte(screen, '\n'); n >= 0 {
			screen = screen[n+1:]
		}
	}
	lines := strings.Split(screen, "\n")
	if len(lines) > 100 {
		lines = lines[len(lines)-100:]
	}
	var result agentapi.Diagnostic
	var message []string
	last := -1
	code := false
	continuation := false
	for i, line := range lines {
		text := strings.TrimSpace(line)
		if strings.HasPrefix(text, "```") {
			code = !code
			message, result = nil, agentapi.Diagnostic{}
			continue
		}
		if code {
			continue
		}
		body, marked := marker(text)
		if marked && strings.TrimSpace(body) != "" {
			message = []string{strings.TrimSpace(body)}
			continuation = true
			// Include nearby context and occurrence position so a repeated
			// error on a later turn is a new diagnostic, even with equal text.
			last = i
			continue
		}
		if len(message) == 0 {
			continue
		}
		if text == "" || chatErrorFooter(text) {
			continuation = false
			continue
		}
		if strings.HasPrefix(text, "› ") || strings.HasPrefix(text, "❯ ") || strings.HasPrefix(text, "> ") || strings.HasPrefix(text, "• ") || strings.HasPrefix(text, "● ") {
			// A later submitted prompt or answer supersedes the diagnostic.
			message, result = nil, agentapi.Diagnostic{}
			continue
		}
		if continuation && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) && len(message) < 12 {
			message = append(message, text)
		} else {
			continuation = false
		}
	}
	result.Text = strings.Join(message, "\n")
	if len(result.Text) > 4096 {
		result.Text = foldErrorText(result.Text, 4096)
	}
	result.Text = strings.Clone(result.Text)
	if result.Text != "" && last >= 0 {
		result.Key = sha256.Sum256([]byte(strings.Join(lines[:last+1], "\n")))
	}
	return result
}
func APIDiagnostic(text string) bool {
	text = strings.ToLower(text)
	for _, term := range []string{"request", "provider", "api", "model", "network", "connection", "fetch failed", "stream", "timed out", "timeout", "authentication", "unauthorized", "invalid key", "quota", "rate limit", "capacity", "overloaded", "401", "403", "429", "500", "502", "503", "529"} {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}
func chatErrorFooter(text string) bool {
	if text == "›" || text == "❯" || text == ">" {
		return true
	}
	for _, prefix := range []string{"? for shortcuts", "? for help", "› Ask ", "› Write ", "› Explain ", "› Implement ", "› Find ", "› Improve ", "› Summarize ", "› Run ", "› Type ", "› Use /", "❯ Try ", "─", "╭", "╰", "│", "└", "┌", "┐", "┘"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}
func foldErrorText(text string, limit int) string {
	for limit > 0 && text[limit]&0xc0 == 0x80 {
		limit--
	}
	return text[:limit] + "…"
}
