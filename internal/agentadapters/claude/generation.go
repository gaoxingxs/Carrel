package claude

import (
	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func generation() *agentapi.Generation {
	return &agentapi.Generation{Order: 1, AllowedOptions: []string{"--model"}, Packages: []string{"@anthropic-ai/claude-code/bin/claude.exe", "@anthropic-ai/claude-code/cli.js"}, Help: []string{"--help"}, Arguments: func(options []string, output string) ([]string, []string) {
		args := append([]string{}, options...)
		var required []string
		args = append(args, "-p", "--output-format", "json", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--no-session-persistence", "--settings", `{"disableAllHooks":true}`)
		required = []string{"--tools", "--strict-mcp-config", "--no-session-persistence", "--settings"}
		args = append(args, "--safe-mode")
		required = append(required, "--safe-mode")
		return args, required
	}, Result: func(stdout, output string) (string, error) { return format.GenerationJSON(stdout, "Claude Code") }}
}
