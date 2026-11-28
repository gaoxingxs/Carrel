package codex

import (
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func diagnostic(screen string) agentapi.Diagnostic {
	return format.Diagnostic(screen, func(text string) (string, bool) {
		body, marked := "", false
		body, marked = strings.CutPrefix(text, "■ ")
		return body, marked
	})
}
