package claude

import (
	"bytes"
	"encoding/json"
	"strings"
)

func receipt(line []byte, want string) bool {
	if !bytes.Contains(line, []byte(`"queue-operation"`)) {
		return false
	}
	var q struct{ Type, Operation, Content string }
	return json.Unmarshal(line, &q) == nil && q.Type == "queue-operation" && q.Operation == "enqueue" && strings.Join(strings.Fields(q.Content), " ") == want
}
