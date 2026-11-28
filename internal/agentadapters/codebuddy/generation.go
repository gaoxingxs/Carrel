package codebuddy

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func generation() *agentapi.Generation {
	return &agentapi.Generation{Order: 3, AllowedOptions: []string{"--model"}, Packages: []string{"@tencent-ai/codebuddy-code/bin/codebuddy"}, Help: []string{"--help"}, Arguments: func(options []string, output string) ([]string, []string) {
		args := append([]string{}, options...)
		var required []string
		args = append(args, "-p", "--output-format", "json", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--no-session-persistence", "--settings", `{"disableAllHooks":true}`)
		required = []string{"--tools", "--strict-mcp-config", "--no-session-persistence", "--settings"}
		args = append(args, "--permission-mode", "dontAsk", "--setting-sources", "user")
		required = append(required, "--permission-mode", "--setting-sources")
		return args, required
	}, Result: func(stdout, output string) (string, error) { return format.GenerationJSON(stdout, "CodeBuddy Code") }}
}
