package codebuddy

import (
	"path/filepath"

	"carrel/internal/agentapi"
)

func commands() *agentapi.Commands {
	return &agentapi.Commands{Builtins: builtins(), Model: "/model", Effort: "/model", EffortWhenReported: true, Sources: func(home, cwd string) []agentapi.CommandSource {
		var out []agentapi.CommandSource
		for _, r := range []string{filepath.Join(cwd, ".codebuddy"), filepath.Join(home, ".codebuddy")} {
			out = append(out, agentapi.CommandSource{Path: filepath.Join(r, "commands"), Separator: ":"}, agentapi.CommandSource{Path: filepath.Join(r, "skills"), Skills: true, Prefix: ""})
		}
		return out
	}}
}
func builtins() []agentapi.Command {
	return []agentapi.Command{
		{Name: "clear", Description: "Start a new conversation"}, {Name: "compact", Description: "Summarize the conversation to free context"},
		{Name: "context", Description: "Show what fills the context"}, {Name: "model", Description: "Choose the model and effort"},
		{Name: "resume", Description: "Resume an earlier conversation"}, {Name: "rewind", Description: "Go back to an earlier point"},
		{Name: "review", Description: "Review a pull request"}, {Name: "init", Description: "Write a project guide for the agent"},
		{Name: "memory", Description: "Edit the agent's memory files"}, {Name: "mcp", Description: "Manage MCP servers"},
		{Name: "agents", Description: "Manage subagents"}, {Name: "permissions", Description: "Manage what tools may do"},
		{Name: "hooks", Description: "Manage hooks"}, {Name: "config", Description: "Open settings"}, {Name: "status", Description: "Show version, model and account"},
		{Name: "usage", Description: "Show plan usage"}, {Name: "cost", Description: "Show the session's cost"}, {Name: "export", Description: "Export the conversation"},
		{Name: "add-dir", Description: "Add a working folder"}, {Name: "doctor", Description: "Check the installation"}, {Name: "help", Description: "Show help"},
	}
}
