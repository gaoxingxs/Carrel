package opencode

import (
	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:      "opencode",
		Name:    "OpenCode",
		Root:    root,
		Usage:   usage(),
		Retired: false,
		Launch:  agentapi.Launch{Program: "opencode", AddDir: "", Brief: "", Resume: []string{"--session"}, SessionFlag: "", Executables: []string{"opencode"}, Packages: []string{"opencode-ai/"}, PrintFlag: "", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--prompt", s} }},
	}
}
