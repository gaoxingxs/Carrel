package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexProcessMetadata(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout-owned.jsonl")
	for _, source := range []any{"cli", map[string]any{"subagent": map[string]string{"parent_thread_id": "parent"}}} {
		line, err := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": "owned", "cwd": root, "source": source, "base_instructions": strings.Repeat("x", metadataWindow+100)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(line, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		r, ok := CodexSession(path)
		want := source == "cli"
		if ok != want {
			t.Fatalf("source %v: %v", source, ok)
		}
		if want {
			if r.ID != "owned" || r.Cwd != root || r.Path != path {
				t.Fatalf("metadata %+v", r)
			}
			c := New(Roots{}, "")
			c.read(path, "Codex")
			if c.cache[path].Record.ID != "owned" {
				t.Fatal("large metadata was lost by the catalog")
			}
		}
	}
	writeFixture(t, path, `{"type":"session_meta","payload":`)
	if _, ok := CodexSession(path); ok {
		t.Fatal("partial metadata accepted")
	}
}
