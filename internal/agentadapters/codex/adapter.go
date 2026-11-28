package codex

import (
	"path/filepath"
	"strings"

	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:         "codex",
		Name:       "Codex",
		Diagnostic: diagnostic,
		Commands:   commands(),
		Root:       root,
		Sessions:   sessions(),
		Usage:      usage(),
		Generate:   generation(),
		Children:   children(),
		Activity:   activity,
		Retired:    false,
		Launch: agentapi.Launch{Instructions: instructions, Title: func(title, cwd string) string {
			if cwd != "" {
				return strings.TrimSpace(strings.TrimSuffix(title, " | "+filepath.Base(filepath.Clean(cwd))))
			}
			return title
		}, Program: "codex", AddDir: "--add-dir", Brief: "developer_instructions", Resume: []string{"resume"}, SessionFlag: "", Executables: []string{"codex"}, Packages: []string{"@openai/codex/"}, PrintFlag: "", ContinueFlag: "", ResumeCommand: "resume", Prompt: func(s string) []string { return []string{"--", s} }},
		Conversation: decode,
		Input:        codexInput()}
}
