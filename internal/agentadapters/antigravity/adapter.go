package antigravity

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:           "antigravity",
		Name:         "Antigravity CLI",
		Root:         root,
		Sessions:     sessions(),
		Usage:        usage(),
		Conversation: decode,
		Input:        &agentapi.Input{Payload: format.Paste, Settle: format.Settle, Receipt: receipt},
		Activity:     activity,
		Retired:      false,
		Launch:       agentapi.Launch{Program: "agy", AddDir: "--add-dir", Brief: "", Resume: []string{"--conversation"}, SessionFlag: "", Executables: []string{"agy", "antigravity-cli"}, Packages: []string{}, PrintFlag: "-p", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--prompt-interactive", s} }},
	}
}
