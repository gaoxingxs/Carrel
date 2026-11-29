package remote

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"carrel/internal/agentadapters/opencode/testfixture"
)

type adapterChatHost struct {
	directoryTestHost
	agent string
}

func (h *adapterChatHost) Conversation(context.Context, string) (ConversationSource, error) {
	return ConversationSource{Agent: h.agent, Path: h.path}, nil
}

func TestNewAdaptersEncryptedHistory(t *testing.T) {
	for _, agent := range []string{"OpenCode", "Antigravity CLI"} {
		t.Run(agent, func(t *testing.T) {
			s, _ := start(t)
			h := &adapterChatHost{agent: agent}
			if agent == "OpenCode" {
				_, _, h.path = testfixture.New(t)
			} else {
				h.path = filepath.Join(t.TempDir(), "transcript.jsonl")
				if err := os.WriteFile(h.path, []byte(`{"step_index":0,"type":"USER_INPUT","content":"hello"}`+"\n"+`{"step_index":1,"type":"PLANNER_RESPONSE","content":"reply"}`+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.SetHost(h)
			code, _ := s.Code()
			p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityHistory}})
			if err != nil {
				t.Fatal(err)
			}
			defer p.ws.CloseNow()
			p.say(t, request{T: "open", ID: "history"})
			chat := until(t, p, "chat")
			if chat["snapshot"] != true || chat["error"] != nil || len(chat["entries"].([]any)) != 2 {
				t.Fatal(chat)
			}
		})
	}
}
