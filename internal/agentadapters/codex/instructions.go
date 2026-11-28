package codex

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

const briefCodex = "developer_instructions"

func HasInstructions() bool {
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
func instructions(argv []string, text string, configured *bool) []string {
	for _, arg := range argv {
		if strings.HasPrefix(arg, "developer_instructions=") {
			return nil
		}
	}
	present := false
	if configured != nil {
		present = *configured
	} else {
		present = HasInstructions()
	}
	if present {
		return nil
	}
	return []string{"-c", briefCodex + "=" + tomlString(text)}
}
