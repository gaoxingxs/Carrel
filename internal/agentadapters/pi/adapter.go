package pi

import (
	"strings"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:         "pi",
		Name:       "Pi",
		Diagnostic: diagnostic,
		Commands:   commands(),
		Root:       root,
		Sessions:   sessions(),
		Usage:      usage(),
		Generate:   generation(),
		Children:   children(),
		Activity:   activity,
		Retired:    false,
		Launch: agentapi.Launch{Instructions: format.AppendInstructions, Program: "pi", AddDir: "", Brief: "--append-system-prompt", Resume: []string{"--session"}, SessionFlag: "--session-id", Executables: []string{"pi"}, Packages: []string{"/pi-coding-agent/"}, PrintFlag: "-p", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string {
			if strings.HasPrefix(s, "@") {
				s = "\n" + s
			}
			return []string{"--", s}
		}},
		Conversation: decode,
		Input:        &agentapi.Input{Payload: format.Paste, Settle: format.Settle},
	}
}
