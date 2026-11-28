package claude

import "path/filepath"

func root(home string, getenv func(string) string) string {
	env := func(key, fallback string) string {
		if s := getenv(key); s != "" {
			return s
		}
		return fallback
	}
	return env("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
}
