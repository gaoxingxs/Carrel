package desktop

import (
	"strings"

	"carrel/internal/agentadapters/codex"
	"carrel/internal/agentregistry"
)

// briefCodex is agentDef.Brief for Codex: a configuration override of its
// developer instructions, which add to its system prompt.
const briefCodex = "developer_instructions"

// extraBrief are the arguments that tell agent d of the project's extra
// folders, so that it searches them as it does its working directory: none
// without folders, for an agent with no way to be told, or when the
// command or args already give what they would set.
func extraBrief(d agentDef, cmd []string, args string, extra []string) []string {
	return launchBrief(d, cmd, args, extra, false)
}

func launchBrief(d agentDef, cmd []string, args string, extra []string, core bool, configured ...bool) []string {
	if len(extra) == 0 && !core || d.Brief == "" {
		return nil
	}
	// One line: a batch shim on Windows passes no line breaks through.
	text := ""
	if len(extra) > 0 {
		text = "Besides the working directory, this project includes these folders: " + strings.Join(extra, "; ") +
			". They are part of its code: when looking for files, code or references, search them as well, giving their paths to your search tools, and read and edit files in them as in the working directory."
	}
	if core {
		text = strings.TrimSpace(text + " " + coreBrief)
	}
	adapter := agentregistry.Get(d.Name)
	if adapter == nil || adapter.Launch.Instructions == nil {
		return nil
	}
	var known *bool
	if len(configured) > 0 {
		known = &configured[0]
	}
	return adapter.Launch.Instructions(append(cmd[1:len(cmd):len(cmd)], strings.Fields(args)...), text, known)
}

const coreBrief = "This terminal runs in Carrel through herdr-core. When delegation is authorized, read `hc --skill` for the installed CLI's instructions. Start interactive subagents with `hc run --bg` in this HC_SESSION, give each a scoped task in its launch command, and preserve HC_TERMINAL_ID so parentage is automatic. Carrel shows their sessions under yours. Use hc send and hc wait to coordinate; do not use print mode or --rm for work that must remain inspectable. Ask children to report back to your terminal address and include: You are a subagent. Don't write memories. Do not delegate unless the user's task and project rules allow it."

// codexHasInstructions: Codex's configuration sets developer instructions.
func codexHasInstructions() bool { return codex.HasInstructions() }
