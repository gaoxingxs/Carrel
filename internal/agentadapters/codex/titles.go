package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"carrel/internal/agentapi"
)

func titles(root string) map[string]agentapi.SessionTitle {
	f, err := os.Open(filepath.Join(root, "session_index.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string]agentapi.SessionTitle{}
	// The index contains metadata alone. Bound even a corrupt index.
	s := bufio.NewScanner(io.LimitReader(f, 16<<20))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var t agentapi.SessionTitle
		if json.Unmarshal(s.Bytes(), &t) == nil && t.ID != "" {
			out[t.ID] = t
		}
	}
	return out
}
