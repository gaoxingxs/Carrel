package desktop

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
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
	flag := d.Brief
	if flag == briefCodex {
		flag = "developer_instructions="
	}
	for _, arg := range append(cmd[1:len(cmd):len(cmd)], strings.Fields(args)...) {
		if arg == flag || strings.HasPrefix(arg, flag) {
			return nil
		}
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
	if d.Brief == briefCodex {
		// An override would replace instructions of the person's own.
		hasInstructions := true
		if len(configured) > 0 {
			hasInstructions = configured[0]
		} else {
			// Command preparation on a background worker can read it freshly.
			hasInstructions = codexHasInstructions()
		}
		if hasInstructions {
			return nil
		}
		return []string{"-c", briefCodex + "=" + tomlString(text)}
	}
	return []string{d.Brief, text}
}

const coreBrief = "This terminal runs in Carrel through herdr-core. When delegation is authorized, read `hc --skill` for the installed CLI's instructions. Start interactive subagents with `hc run --bg` in this HC_SESSION, give each a scoped task in its launch command, and preserve HC_TERMINAL_ID so parentage is automatic. Carrel shows their sessions under yours. Use hc send and hc wait to coordinate; do not use print mode or --rm for work that must remain inspectable. Ask children to report back to your terminal address and include: You are a subagent. Don't write memories. Do not delegate unless the user's task and project rules allow it."

// codexHasInstructions: Codex's configuration sets developer instructions.
func codexHasInstructions() bool {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		home = filepath.Join(dir, ".codex")
	}
	f, err := os.Open(filepath.Join(home, "config.toml"))
	if err != nil {
		return false
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		key, _, ok := strings.Cut(lines.Text(), "=")
		if ok && strings.TrimSpace(key) == briefCodex {
			return true
		}
	}
	return false
}

// tomlString is s as a TOML basic string, as Codex reads an override's
// value.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			b.WriteString(`\u00`)
			b.WriteByte("0123456789abcdef"[r>>4])
			b.WriteByte("0123456789abcdef"[r&15])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
