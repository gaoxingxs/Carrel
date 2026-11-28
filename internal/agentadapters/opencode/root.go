package opencode

import "path/filepath"

func root(home string, getenv func(string) string) string {
	env := func(key, fallback string) string {
		if s := getenv(key); s != "" {
			return s
		}
		return fallback
	}
	return filepath.Join(env("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), "opencode")
}
