package codebuddy

import (
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func diagnostic(screen string) agentapi.Diagnostic {
	return format.Diagnostic(screen, func(text string) (string, bool) {
		body, marked := "", false
		body = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "✕"), "✗"))
		marked = strings.HasPrefix(body, "API Error:") || strings.HasPrefix(body, "Error:") && format.APIDiagnostic(body)
		return body, marked
	})
}
