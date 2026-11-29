package opencode

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:           "opencode",
		Name:         "OpenCode",
		Root:         root,
		Usage:        usage(),
		Sessions:     sessions(),
		Conversation: decode,
		Transcript:   transcript(),
		Input:        &agentapi.Input{Payload: format.Paste, Settle: format.Settle},
		Activity:     activity,
		Retired:      false,
		Launch:       agentapi.Launch{Program: "opencode", AddDir: "", Brief: "", Resume: []string{"--session"}, SessionFlag: "", Executables: []string{"opencode"}, Packages: []string{"opencode-ai/"}, PrintFlag: "", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--prompt", s} }},
	}
}
