package agentproc

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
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
	var def *agentapi.Adapter
	for a := range agentregistry.Adapters() {
		if slices.Contains(a.Launch.Executables, name) {
			def = a
			break
		}
		if name == "node" || name == "bun" {
			for _, pkg := range a.Launch.Packages {
				if strings.Contains(strings.ReplaceAll(cmd, `\`, "/"), pkg) {
					def = a
					break
				}
			}
		}
		if def != nil {
			break
		}
	}
	if def == nil {
		return Agent{}
	}
	agent := def.Name
	for _, arg := range args[1:] {
		switch arg {
		case "--help", "-h", "--version", "-V", "-v", "exec", "app-server", "exec-server", "mcp", "doctor", "update", "login", "logout", "completion", "--print":
			return Agent{}
		}
		if arg == "-p" && def.Launch.PrintFlag == "-p" {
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
			continued = continued || def.Launch.ResumeCommand == "resume"
		case "-c", "--continue":
			// Codex's -c sets a config value.
			continued = continued || def.Launch.ContinueFlag == "-c"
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
