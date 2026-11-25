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
	if len(extra) == 0 || d.Brief == "" {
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
	text := "Besides the working directory, this project includes these folders: " + strings.Join(extra, "; ") +
		". They are part of its code: when looking for files, code or references, search them as well, giving their paths to your search tools, and read and edit files in them as in the working directory."
	if d.Brief == briefCodex {
		// An override would replace instructions of the person's own.
		if codexHasInstructions() {
			return nil
		}
		return []string{"-c", briefCodex + "=" + tomlString(text)}
	}
	return []string{d.Brief, text}
}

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
