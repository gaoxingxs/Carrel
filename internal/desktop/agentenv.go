package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// sessionMarks are the variables an agent sets for the programs it runs,
// which tell an agent started below it that it is a child session. Claude
// Code keeps no transcript of a child session, so it has no title and
// cannot be resumed. A terminal of Carrel is no agent's child, though
// Carrel, or the herdr-core server it reuses, may have been started from
// within an agent's session and inherited them.
var sessionMarks = []string{
	"CLAUDECODE", "CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_ENTRYPOINT",
	"CLAUDE_CODE_SESSION_ATTENDED", "CLAUDE_CODE_SKIP_PROMPT_HISTORY", "CLAUDE_CODE_MESSAGING_SOCKET",
	"CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_EXECPATH", "CLAUDE_PID", "AI_AGENT",
}

// inheritedSettings are what an agent passes its children besides the
// marks: removed from Carrel's own environment only when the marks show
// they came from an agent, as the person may set them themselves.
var inheritedSettings = []string{"CLAUDE_EFFORT", "CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY"}

// leaveAgentSession removes what Carrel inherited from an agent's session,
// so that its local terminals, and a herdr-core server it starts, are not
// children of that session.
func leaveAgentSession() {
	if os.Getenv("CLAUDECODE") == "" && os.Getenv("CLAUDE_CODE_CHILD_SESSION") == "" {
		return
	}
	for _, k := range append(sessionMarks, inheritedSettings...) {
		_ = os.Unsetenv(k)
	}
}

// clearSessionMarks sets each mark empty in env, a terminal's variables,
// for a server whose own environment has them: agents read an empty
// variable as one not set. The settings an agent passes on are Carrel's
// own, rather than the server's.
func clearSessionMarks(env map[string]string) map[string]string {
	for _, k := range sessionMarks {
		env[k] = ""
	}
	for _, k := range inheritedSettings {
		env[k] = os.Getenv(k)
	}
	return env
}

// titleName is a name for a conversation from the title its agent gave the
// terminal (OSC 0 or 2), as Claude Code titles it by its topic behind a
// spinner; "" for a title that names no conversation: the agent's, a
// program's or a folder's.
func titleName(title, agent, cwd string) string {
	t := strings.TrimSpace(strings.TrimLeftFunc(title, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
	// Codex appends " | <working directory>" to its terminal title.
	// Strip only a suffix matching the known directory, before compacting
	// or comparing it with the conversation name; pipes can be topic text.
	if agent == "Codex" && cwd != "" {
		t = strings.TrimSpace(strings.TrimSuffix(t, " | "+filepath.Base(filepath.Clean(cwd))))
	}
	if t == "" || strings.ContainsAny(t, `\/`) || strings.HasSuffix(strings.ToLower(t), ".exe") {
		return ""
	}
	lower := strings.ToLower(t)
	for _, generic := range []string{strings.ToLower(agent), "claude", "claude code", "codex", "gemini", "opencode", "pi", "agy", "antigravity", "antigravity cli", "codebuddy", "codebuddy code", "cbc", "powershell", "windows powershell", "cmd", "bash", "zsh", "pwsh"} {
		if lower == generic {
			return ""
		}
	}
	return compactTitle(t)
}

// compactTitle keeps a title to one line of reasonable length.
func compactTitle(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 90 {
		return string(r[:90]) + "…"
	}
	return string(r)
}
