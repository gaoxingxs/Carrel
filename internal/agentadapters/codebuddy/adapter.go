package codebuddy

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:           "codebuddy",
		Name:         "CodeBuddy Code",
		Diagnostic:   diagnostic,
		Commands:     commands(),
		Root:         root,
		Sessions:     sessions(),
		Usage:        usage(),
		Generate:     generation(),
		Children:     children(),
		Activity:     activity,
		Retired:      false,
		Launch:       agentapi.Launch{Instructions: format.AppendInstructions, Program: "cbc", AddDir: "--add-dir", Brief: "--append-system-prompt", Resume: []string{"--resume"}, SessionFlag: "--session-id", Executables: []string{"codebuddy", "cbc", "codebuddy-code"}, Packages: []string{"@tencent-ai/codebuddy-code/"}, PrintFlag: "-p", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--", s} }},
		Conversation: decode,
		Input:        &agentapi.Input{Payload: format.Paste, Settle: format.Settle},
	}
}
