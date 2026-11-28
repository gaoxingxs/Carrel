package antigravity

import "path/filepath"

func root(home string, getenv func(string) string) string {
	env := func(key, fallback string) string {
		if s := getenv(key); s != "" {
			return s
		}
		return fallback
	}
	return filepath.Join(env("ANTIGRAVITY_GEMINI_DIR", filepath.Join(home, ".gemini")), "antigravity-cli")
}
