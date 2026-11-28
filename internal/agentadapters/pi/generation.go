package pi

import (
	"carrel/internal/agentapi"
)

func generation() *agentapi.Generation {
	return &agentapi.Generation{Order: 2, AllowedOptions: []string{"--model", "--provider", "--thinking"}, Packages: []string{"@earendil-works/pi-coding-agent/dist/bundle/cli.js", "@mariozechner/pi-coding-agent/dist/cli.js"}, Help: []string{"--help"}, Arguments: func(options []string, output string) ([]string, []string) {
		args := append([]string{}, options...)
		var required []string
		required = []string{"--no-session", "--no-tools", "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-context-files"}
		args = append(args, "-p")
		args = append(args, required...)
		return args, required
	}, Result: func(stdout, output string) (string, error) { return stdout, nil }}
}
