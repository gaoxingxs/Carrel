package agentproc

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
)

// CodexTranscripts reads only the agent's open files, including the native
// binary under its launcher. Do not walk tool processes: they may run a
// different Codex. Writable handles distinguish the rollout writer from a
// history browser or a tool reading another conversation.
func CodexTranscripts(ctx context.Context, pid int, processes []Process) []string {
	var paths []string
	seen := map[int]bool{}
	var visit func(int)
	visit = func(pid int) {
		if seen[pid] || ctx.Err() != nil {
			return
		}
		seen[pid] = true
		paths = append(paths, openRollouts(ctx, pid)...)
		for _, p := range processes {
			if p.Parent == pid && strings.EqualFold(strings.TrimSuffix(filepath.Base(p.Name), ".exe"), "codex") {
				visit(p.PID)
			}
		}
	}
	visit(pid)
	slices.Sort(paths)
	return slices.Compact(paths)
}

func rolloutPath(path string) bool {
	name := filepath.Base(path)
	return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
}
