package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"carrel/internal/agentproc"
)

// agentDef is an agent CLI Carrel starts: its program, the flag that gives
// it a project's extra folders, and the arguments before a conversation's
// ID that resume it.
type agentDef struct {
	Name, Program string
	AddDir        string // repeated per extra folder; "" when it has none
	// Brief is the flag that adds to the agent's system prompt, where it
	// is told of the project's extra folders: AddDir only lets it reach
	// them, and it searches the working directory alone unless told. For
	// Codex it is briefCodex, its developer instructions; "" for an agent
	// told nothing.
	Brief  string
	Resume []string
	// SessionFlag names a new conversation's ID at its start, which Carrel
	// then knows before the agent writes its transcript.
	SessionFlag string
	// Indexed: the catalog reads its transcripts, which are then the
	// conversations; one found running is only a placeholder until its
	// transcript is.
	Indexed bool
	// Retired: no longer offered, but its sessions still resume.
	Retired bool
}

var agentDefs = []agentDef{
	{Name: "Claude Code", Program: "claude", AddDir: "--add-dir", Brief: "--append-system-prompt", Resume: []string{"--resume"}, SessionFlag: "--session-id", Indexed: true},
	{Name: "Codex", Program: "codex", AddDir: "--add-dir", Brief: briefCodex, Resume: []string{"resume"}, Indexed: true},
	// Its --add-dir makes the folder part of the workspace it searches.
	{Name: "Antigravity CLI", Program: "agy", AddDir: "--add-dir", Resume: []string{"--conversation"}, Indexed: true},
	{Name: "CodeBuddy Code", Program: "cbc", AddDir: "--add-dir", Brief: "--append-system-prompt", Resume: []string{"--resume"}, SessionFlag: "--session-id", Indexed: true},
	// Pi reaches any folder; it only needs telling.
	{Name: "Pi", Program: "pi", Brief: "--append-system-prompt", Resume: []string{"--session"}, SessionFlag: "--session-id", Indexed: true},
	{Name: "OpenCode", Program: "opencode", Resume: []string{"--session"}},
	{Name: "Gemini CLI", Program: "gemini", Resume: []string{"--resume"}, Retired: true},
}

// indexedAgent: the catalog reads the agent's transcripts.
func indexedAgent(name string) bool {
	d, ok := findAgentDef(name)
	return ok && d.Indexed
}

// newSessionArgs names the conversation an agent starts with, for one that
// takes its ID, unless the command or args already pick one, as a resume.
func newSessionArgs(d agentDef, launch []string, args string) string {
	if d.SessionFlag == "" {
		return args
	}
	for _, arg := range append(slices.Clone(launch), strings.Fields(args)...) {
		switch arg {
		case "-c", "--continue", "-r", "--resume", "--session-id", "--fork-session":
			return args
		}
		if strings.HasPrefix(arg, "--resume=") || strings.HasPrefix(arg, "--session-id=") {
			return args
		}
	}
	return strings.TrimSpace(args + "\n" + d.SessionFlag + "\n" + newUUID())
}

// newUUID is a random UUID (version 4), as agents take for a session's ID.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// defaultAgents are the agents offered, in order.
var defaultAgents = func() []string {
	var names []string
	for _, d := range agentDefs {
		if !d.Retired {
			names = append(names, d.Name)
		}
	}
	return names
}()

// agentNames are the choices of the new session dialog.
var agentNames = append(append([]string{"Shell"}, defaultAgents...), agentCustom)

func findAgentDef(name string) (agentDef, bool) {
	i := slices.IndexFunc(agentDefs, func(d agentDef) bool { return d.Name == name })
	if i < 0 {
		return agentDef{}, false
	}
	return agentDefs[i], true
}

// agentLaunch is how an agent starts: the command set for it in Settings,
// else its program alone.
func (a *App) agentLaunch(name string) []string {
	if line := strings.TrimSpace(a.state.AgentCommands[name]); line != "" {
		if argv := agentproc.SplitArgs(line); len(argv) > 0 {
			return argv
		}
	}
	if d, ok := findAgentDef(name); ok {
		return []string{d.Program}
	}
	return nil
}

// agentProgram is the program an agent starts with.
func (a *App) agentProgram(name string) string {
	if argv := a.agentLaunch(name); len(argv) > 0 {
		return argv[0]
	}
	return ""
}
