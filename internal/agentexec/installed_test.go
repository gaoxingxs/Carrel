package agentexec

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Opt-in, read-only CLI compatibility check. --help and mcp list never send a
// model request. Normal tests use the fake CLI in generate_test.go.
func TestInstalledAgentCompatibility(t *testing.T) {
	if os.Getenv("CARREL_AGENTEXEC_INSTALLED_HELP") != "1" {
		t.Skip("opt-in local CLI help check")
	}
	for name, program := range map[string]string{"Codex": "codex", "Claude Code": "claude", "Pi": "pi", "CodeBuddy Code": "cbc"} {
		t.Run(name, func(t *testing.T) {
			command, options, err := resolveCommand(name, []string{program})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			args, _, err := arguments(name, options, filepath.Join(dir, "unused-message.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := run(ctx, dir, command, append(args, "--help"), ""); err != nil {
				t.Fatal(err)
			}
			if name != "Codex" {
				return
			}
			list, err := run(ctx, dir, command, []string{"mcp", "list", "--json"}, "")
			if err != nil {
				t.Fatal(err)
			}
			overrides, err := codexMCPOverrides(list)
			if err != nil {
				t.Fatal(err)
			}
			list, err = run(ctx, dir, command, append(overrides, "mcp", "list", "--json"), "")
			if err != nil {
				t.Fatal(err)
			}
			var servers []struct {
				Enabled bool `json:"enabled"`
			}
			if err := json.Unmarshal([]byte(list), &servers); err != nil {
				t.Fatal(err)
			}
			for _, server := range servers {
				if server.Enabled {
					t.Fatal("MCP override did not disable every server")
				}
			}
		})
	}
}
