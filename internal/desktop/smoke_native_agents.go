package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Exercise the native window with provider-shaped fixtures and the existing
// self-test shell. No model, Agent task, or provider-owned file is touched.
func (a *App) smokeNativeAgents(dir, id string) bool {
	path := filepath.Join(dir, "native-agents-fixture.jsonl")
	data := `{"type":"user","uuid":"native-request","message":{"content":"Review the parser"}}
{"type":"assistant","uuid":"native-call","message":{"content":[{"type":"tool_use","id":"native-call","name":"Agent","input":{"description":"Review parser","subagent_type":"Reviewer"}}]}}
{"type":"user","uuid":"native-result","toolUseResult":{"agentId":"native-child","status":"completed"},"message":{"content":[{"type":"tool_result","tool_use_id":"native-call","content":"Review complete"}]}}
`
	childDir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	if os.MkdirAll(childDir, 0700) != nil || os.WriteFile(path, []byte(data), 0600) != nil {
		return false
	}
	childPath := filepath.Join(childDir, "agent-native-child.jsonl")
	if os.WriteFile(childPath, []byte(`{"type":"user","uuid":"child-task","isSidechain":true,"message":{"content":"Review parser"}}
{"type":"assistant","uuid":"child-answer","isSidechain":true,"message":{"content":"Native subagent transcript is readable.\n\n- The parent and child keep separate histories.\n- This view uses the same native message list."}}
`), 0600) != nil {
		return false
	}
	check := func(fn func() bool) bool {
		result := make(chan bool, 1)
		a.post(func() { result <- fn() })
		select {
		case ok := <-result:
			return ok
		case <-time.After(3 * time.Second):
			return false
		}
	}
	if !check(func() bool {
		s := a.state.Session(id)
		if s == nil {
			return false
		}
		s.Agent, s.SourcePath = "Claude Code", path
		a.overview = false
		a.chatFor(id).terminal = false
		return true
	}) {
		return false
	}
	opened := false
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		if check(func() bool {
			v := a.chats[id]
			if v == nil || len(v.native) != 1 {
				return false
			}
			v.nativeOpen = true
			a.openNativeChat(id, v, v.native[0])
			return true
		}) {
			opened = true
			break
		}
	}
	if !opened {
		return false
	}
	loaded := false
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		if check(func() bool {
			v := a.chats[id].childView
			return v != nil && len(v.refs) == 2 && len(v.bodies) > 0 && !a.canChatSend(id, v)
		}) {
			loaded = true
			break
		}
	}
	time.Sleep(250 * time.Millisecond)
	if b, err := a.win.CapturePage(); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "native-subagents.png"), b, 0600)
	}
	closed := check(func() bool {
		v := a.chats[id]
		v.closeNativeChat()
		v.terminal = true
		return v.childView == nil && a.live[id].Running
	})
	return loaded && closed
}
