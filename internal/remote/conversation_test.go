package remote

import (
	"os"
	"path/filepath"
	"testing"
)

type changingTranscriptHost struct{ *fakeHost }

func (h *changingTranscriptHost) Transcript(string) (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return "Pi", h.path
}

func TestConversationSwitchesFile(t *testing.T) {
	s, p, base := pairedPhone(t)
	h := &changingTranscriptHost{base}
	s.SetHost(h)
	p.say(t, request{T: "open", ID: "a1"})
	until(t, p, "chat")
	path := filepath.Join(t.TempDir(), "next.jsonl")
	data := `{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"new session"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.path = path
	h.mu.Unlock()
	for range 3 {
		m := until(t, p, "chat")
		if m["reset"] != true {
			t.Fatal("new session must reset", m)
		}
		if entries, ok := m["entries"].([]any); ok && len(entries) > 0 {
			if len(entries) != 1 || entries[0].(map[string]any)["text"] != "new session" {
				t.Fatal(m)
			}
			return
		}
	}
	t.Fatal("no new session")
}
