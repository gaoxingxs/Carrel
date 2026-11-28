package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"carrel/internal/agentproc"
	"carrel/internal/agentregistry"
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

var agentDefs = func() []agentDef {
	var out []agentDef
	for a := range agentregistry.Adapters() {
		l := a.Launch
		out = append(out, agentDef{Name: a.Name, Program: l.Program, AddDir: l.AddDir, Brief: l.Brief, Resume: l.Resume, SessionFlag: l.SessionFlag, Indexed: a.Sessions != nil, Retired: a.Retired})
	}
	return out
}()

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
	a := agentregistry.Get(name)
	if a == nil {
		return agentDef{}, false
	}
	l := a.Launch
	return agentDef{Name: a.Name, Program: l.Program, AddDir: l.AddDir, Brief: l.Brief, Resume: l.Resume, SessionFlag: l.SessionFlag, Indexed: a.Sessions != nil, Retired: a.Retired}, true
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
