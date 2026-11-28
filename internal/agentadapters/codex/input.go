package codex

import (
	"strings"
	"time"
	"unicode/utf8"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func codexInput() *agentapi.Input {
	return &agentapi.Input{Payload: func(platform, text string) string {
		if platform == "windows" {
			return strings.ReplaceAll(text, "\n", "\x1b\r")
		}
		return format.Paste(platform, text)
	}, Settle: func(platform, payload string) time.Duration {
		d := format.Settle(platform, payload)
		if platform == "windows" {
			d += time.Duration(3*utf8.RuneCountInString(payload)) * time.Millisecond
		}
		return d
	}}
}
