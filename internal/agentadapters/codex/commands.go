package codex

import (
	"os"
	"path/filepath"

	"carrel/internal/agentapi"
)

func commands() *agentapi.Commands {
	return &agentapi.Commands{Builtins: builtins(), Model: "/model", Effort: "/model", EffortWhenReported: false, Sources: func(home, cwd string) []agentapi.CommandSource {
		return []agentapi.CommandSource{{Path: filepath.Join(root(home, os.Getenv), "prompts"), Prefix: "prompts:"}}
	}, SkillSources: func(home, cwd string) []string {
		return []string{filepath.Join(cwd, ".codex", "skills"), filepath.Join(cwd, ".agents", "skills"), filepath.Join(root(home, os.Getenv), "skills"), filepath.Join(home, ".agents", "skills")}
	}}
}
func builtins() []agentapi.Command {
	return []agentapi.Command{
		{Name: "model", Description: "Choose the model and reasoning effort"}, {Name: "approvals", Description: "Choose what Codex may do without asking"},
		{Name: "new", Description: "Start a new conversation"}, {Name: "resume", Description: "Resume an earlier conversation"},
		{Name: "compact", Description: "Summarize the conversation to free context"}, {Name: "review", Description: "Review the current changes"},
		{Name: "diff", Description: "Show the git diff"}, {Name: "mention", Description: "Mention a file"}, {Name: "init", Description: "Write an AGENTS.md"},
		{Name: "status", Description: "Show the session's settings and usage"}, {Name: "mcp", Description: "List MCP tools"}, {Name: "quit", Description: "Exit Codex"},
	}
}
