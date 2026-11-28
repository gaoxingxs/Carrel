package pi

import (
	"path/filepath"

	"carrel/internal/agentapi"
)

func commands() *agentapi.Commands {
	return &agentapi.Commands{Builtins: builtins(), Model: "/model", Effort: "/thinking", EffortWhenReported: false, Sources: func(home, cwd string) []agentapi.CommandSource {
		var out []agentapi.CommandSource
		for _, r := range []string{filepath.Join(cwd, ".pi"), filepath.Join(home, ".pi", "agent")} {
			out = append(out, agentapi.CommandSource{Path: filepath.Join(r, "prompts"), Separator: ""}, agentapi.CommandSource{Path: filepath.Join(r, "skills"), Skills: true, Prefix: "skill:"})
		}
		return out
	}}
}
func builtins() []agentapi.Command {
	return []agentapi.Command{
		{Name: "model", Description: "Choose the model"}, {Name: "thinking", Description: "Choose thinking effort"}, {Name: "settings", Description: "Open settings"}, {Name: "new", Description: "Start a new session"},
		{Name: "resume", Description: "Resume an earlier session"}, {Name: "tree", Description: "Move in the session tree"}, {Name: "fork", Description: "Fork from an earlier message"},
		{Name: "compact", Description: "Summarize the conversation to free context"}, {Name: "session", Description: "Show the session"},
		{Name: "export", Description: "Export the session"}, {Name: "copy", Description: "Copy the last reply"}, {Name: "reload", Description: "Reload extensions and prompts"},
		{Name: "hotkeys", Description: "Show the keys"}, {Name: "quit", Description: "Exit Pi"},
	}
}
