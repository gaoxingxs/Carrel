package claude

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:           "claude",
		Name:         "Claude Code",
		Diagnostic:   diagnostic,
		Commands:     commands(),
		Root:         root,
		Sessions:     sessions(),
		Usage:        usage(),
		Generate:     generation(),
		Children:     children(),
		Activity:     activity,
		Retired:      false,
		Launch:       agentapi.Launch{Instructions: format.AppendInstructions, Program: "claude", AddDir: "--add-dir", Brief: "--append-system-prompt", Resume: []string{"--resume"}, SessionFlag: "--session-id", Executables: []string{"claude"}, Packages: []string{"@anthropic-ai/claude-code/"}, PrintFlag: "-p", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--", s} }},
		Conversation: decode,
		Input:        &agentapi.Input{Payload: format.Paste, Settle: format.Settle, Receipt: receipt},
	}
}
