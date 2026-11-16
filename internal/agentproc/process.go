package agentproc

import (
	"path/filepath"
	"strings"
	"time"
)

type Process struct {
	PID, Parent   int
	Name, Command string
}
type Agent struct {
	PID                 int
	Name, ResumeID, Cwd string
	Started             time.Time
	// Continue: it went on with an earlier conversation it did not name,
	// the latest (-c, resume --last) or one picked (-r, resume).
	Continue bool
}

func Identify(p Process) Agent {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(p.Name)), ".exe")
	args := splitArgs(p.Command)
	cmd := ""
	if len(args) > 1 {
		cmd = strings.ToLower(args[1])
	}
	agent := ""
	switch name {
	case "codex":
		agent = "Codex"
	case "claude":
		agent = "Claude Code"
	case "gemini":
		agent = "Gemini CLI"
	case "opencode":
		agent = "OpenCode"
	case "pi":
		agent = "Pi"
	case "agy", "antigravity-cli":
		agent = "Antigravity CLI"
	case "codebuddy", "cbc", "codebuddy-code":
		agent = "CodeBuddy Code"
	case "node", "bun":
		// Node hosts many programs. Require the actual installed CLI package path.
		switch {
		case strings.Contains(cmd, "@anthropic-ai/claude-code/") || strings.Contains(cmd, `@anthropic-ai\claude-code\`):
			agent = "Claude Code"
		case strings.Contains(cmd, "@openai/codex/") || strings.Contains(cmd, `@openai\codex\`):
			agent = "Codex"
		case strings.Contains(cmd, "@google/gemini-cli/") || strings.Contains(cmd, `@google\gemini-cli\`):
			agent = "Gemini CLI"
		case strings.Contains(cmd, "opencode-ai/") || strings.Contains(cmd, `opencode-ai\`):
			agent = "OpenCode"
		case strings.Contains(cmd, "/pi-coding-agent/") || strings.Contains(cmd, `\pi-coding-agent\`):
			agent = "Pi"
		case strings.Contains(cmd, "@tencent-ai/codebuddy-code/") || strings.Contains(cmd, `@tencent-ai\codebuddy-code\`):
			agent = "CodeBuddy Code"
		}
	}
	if agent == "" {
		return Agent{}
	}
	for _, arg := range args[1:] {
		switch arg {
		case "--help", "-h", "--version", "-V", "-v", "exec", "app-server", "exec-server", "mcp", "doctor", "update", "login", "logout", "completion", "--print":
			return Agent{}
		}
		if arg == "-p" && (agent == "Claude Code" || agent == "Gemini CLI" || agent == "Pi" || agent == "Antigravity CLI" || agent == "CodeBuddy Code") {
			return Agent{}
		}
	}
	resume := ""
	for i, arg := range args {
		if (arg == "resume" || arg == "--resume" || arg == "-r" || arg == "--session-id" || arg == "--session" || arg == "--conversation") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			resume = args[i+1]
		}
		for _, flag := range []string{"--resume=", "--session-id=", "--session=", "--conversation="} {
			if strings.HasPrefix(arg, flag) {
				resume = strings.TrimPrefix(arg, flag)
			}
		}
	}
	continued := false
	for _, arg := range args[1:] {
		switch arg {
		case "-r", "--resume":
			continued = true
		case "resume":
			continued = continued || agent == "Codex"
		case "-c", "--continue":
			// Codex's -c sets a config value.
			continued = continued || agent != "Codex"
		}
	}
	return Agent{PID: p.PID, Name: agent, ResumeID: resume, Continue: continued && resume == ""}
}
func splitArgs(s string) []string {
	if args := SplitArgs(s); len(args) > 0 {
		return args
	}
	return []string{""}
}

// SplitArgs splits a command line at the spaces outside quotes.
func SplitArgs(s string) []string {
	var args []string
	var part strings.Builder
	var quote rune
	for _, r := range s {
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				part.WriteRune(r)
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' {
			if part.Len() > 0 {
				args = append(args, part.String())
				part.Reset()
			}
		} else {
			part.WriteRune(r)
		}
	}
	if part.Len() > 0 {
		args = append(args, part.String())
	}
	return args
}

// DescendantAgents visits only the terminal's process subtree. Parent helpers
// and native CLI children are collapsed into one running agent identity.
func DescendantAgents(root int, processes []Process, command func(int) string) []Agent {
	children := map[int][]Process{}
	byID := map[int]Process{}
	for _, p := range processes {
		children[p.Parent] = append(children[p.Parent], p)
		byID[p.PID] = p
	}
	seen := map[int]bool{}
	var found []Agent
	var walk func(Process)
	walk = func(p Process) {
		if seen[p.PID] {
			return
		}
		seen[p.PID] = true
		if p.Command == "" {
			p.Command = command(p.PID)
		}
		a := Identify(p)
		if a.Name != "" {
			found = append(found, a)
			return
		}
		for _, child := range children[p.PID] {
			walk(child)
		}
	}
	if p, ok := byID[root]; ok {
		walk(p)
	}
	return found
}
