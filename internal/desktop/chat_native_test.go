package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
)

func nativeDesktopFixture(t *testing.T) (*App, string, string) {
	t.Helper()
	a, id, _ := chatFixture(t, 1)
	path := a.state.Sessions[0].SourcePath
	parent := `{"type":"assistant","uuid":"spawn","message":{"content":[{"type":"tool_use","id":"c1","name":"Agent","input":{"description":"Check parsing","subagent_type":"Reviewer"}}]}}
{"type":"user","uuid":"spawn-result","toolUseResult":{"agentId":"child-one","status":"async_launched","isAsync":true},"message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"Started"}]}}
`
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(parent)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	childPath := filepath.Join(dir, "agent-child-one.jsonl")
	data := `{"type":"user","uuid":"child-task","isSidechain":true,"message":{"content":"Please check parsing"}}
{"type":"assistant","uuid":"child-reply","isSidechain":true,"message":{"content":"Child conversation is visible"}}
`
	if err = os.WriteFile(childPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return a, id, childPath
}

func TestChatNativeSubagentReadOnlyAndLifecycle(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, childPath := nativeDesktopFixture(t)
	tt := newTester(t, a.view, 1400, 1000)
	v := waitChat(t, a, id, tt, 1)
	waitUI(t, tt, func() bool { return len(v.native) == 1 })
	if v.childView != nil {
		t.Fatal("closed child eagerly loaded")
	}
	mainRows, terminals := len(v.refs), len(a.terminals)
	click(t, tt, "View subagent Reviewer")
	waitUI(t, tt, func() bool { return v.childView != nil && tt.HasText("Child conversation is visible") })
	child := v.childView
	if child == v || len(child.users) != 1 || len(v.refs) != mainRows || len(a.terminals) != terminals {
		t.Fatal("child mixed with main session")
	}
	if a.canChatSend(id, child) {
		t.Fatal("child accepted user input")
	}
	if !tt.HasText("Read only") {
		t.Fatal(tt.Texts())
	}
	f, err := os.OpenFile(childPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"assistant","uuid":"follow-up","isSidechain":true,"message":{"content":"Incremental child update"}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return tt.HasText("Incremental child update") })
	shotTo(t, tt, "CARREL_SCREENSHOT_NATIVE_AGENTS")
	click(t, tt, "Close subagents")
	publishFrame(tt)
	tt.Advance(time.Second)
	if v.childView != nil || a.nativeChatCurrent(id, child) {
		t.Fatal("closed reader still attached")
	}
	click(t, tt, "Subagents (1)")
	click(t, tt, "View subagent Reviewer")
	waitUI(t, tt, func() bool { return tt.HasText("Incremental child update") })
	if v.childView == child {
		t.Fatal("closed cache retained")
	}
	v.terminal = true
	publishFrame(tt)
	if v.childView != nil || v.nativeOpen {
		t.Fatal("hidden chat kept child reader")
	}
}

func TestChatNativeSubagentMissingAndDelayedTranscript(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 1)
	tt := newTester(t, a.view, 1300, 950)
	v := waitChat(t, a, id, tt, 1)
	child := agents.Subagent{ID: "late", Name: "Late child", State: "running"}
	v.native = []agents.Subagent{child}
	v.nativeOpen = true
	a.openNativeChat(id, v, child)
	waitUI(t, tt, func() bool { return v.childView != nil && !v.childView.loading })
	if !tt.HasText("The agent has not saved a child conversation yet") {
		t.Fatal(tt.Texts())
	}
	dir := filepath.Join(strings.TrimSuffix(v.path, ".jsonl"), "subagents")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent-late.jsonl"), []byte(`{"type":"assistant","uuid":"late-reply","isSidechain":true,"message":{"content":"Saved after opening"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return tt.HasText("Saved after opening") })
}

func TestChatNativeSubagentBuiltInCompatibility(t *testing.T) {
	ui.TakeTurn(t)
	for _, d := range agentDefs {
		if d.Retired {
			continue
		}
		t.Run(d.Name, func(t *testing.T) {
			a, id, _ := chatFixture(t, 1)
			a.state.Sessions[0].Agent = d.Name
			v := a.chatFor(id)
			if agents.HasConversation(d.Name) {
				if v == nil {
					t.Fatal("existing chat provider lost")
				}
			} else if v != nil {
				t.Fatal("unsupported provider silently got a fake chat")
			}
		})
	}
}

func TestChatNativeSubagentNested(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, path := nativeDesktopFixture(t)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"assistant","isSidechain":true,"uuid":"nested-call","message":{"content":[{"type":"tool_use","name":"Agent","id":"nested","input":{"subagent_type":"Tester"}}]}}
{"type":"user","isSidechain":true,"uuid":"nested-result","toolUseResult":{"agentId":"grandchild","status":"completed"},"message":{"content":[{"type":"tool_result","tool_use_id":"nested","content":"Done"}]}}
`)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(filepath.Dir(path), "agent-grandchild.jsonl"), []byte(`{"type":"assistant","isSidechain":true,"uuid":"grandchild-reply","message":{"content":"Nested conversation"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1400, 1000)
	v := waitChat(t, a, id, tt, 1)
	click(t, tt, "View subagent Reviewer")
	waitUI(t, tt, func() bool { return v.childView != nil && len(v.childView.native) > 0 && tt.HasText("Tester") })
	child := v.childView
	click(t, tt, "View subagent Tester")
	waitUI(t, tt, func() bool { return child.childView != nil && tt.HasText("Nested conversation") })
	before := child.childView
	a.openNativeChat(id, child, *child.child)
	if child.childView != before {
		t.Fatal("cycle was opened")
	}
	v.closeNativeChat()
	publishFrame(tt)
	if v.childView != nil || a.nativeChatCurrent(id, before) {
		t.Fatal("nested reader not released")
	}
}

func TestChatNativeSubagentPendingID(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a, id, _ := chatFixture(t, 1)
	path := a.state.Sessions[0].SourcePath
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"assistant","uuid":"pending","message":{"content":[{"type":"tool_use","id":"pending","name":"Agent","input":{"subagent_type":"Pending"}}]}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1300, 950)
	v := waitChat(t, a, id, tt, 1)
	click(t, tt, "View subagent Pending")
	waitUI(t, tt, func() bool { return v.childView != nil && !v.childView.loading })
	if v.childView.child.ID != "" {
		t.Fatal("fixture unexpectedly has ID")
	}
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "agent-bound.jsonl"), []byte(`{"type":"assistant","isSidechain":true,"uuid":"bound-answer","message":{"content":"Bound after spawn"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"user","uuid":"pending-result","toolUseResult":{"agentId":"bound","status":"completed"},"message":{"content":[{"type":"tool_result","tool_use_id":"pending","content":"Done"}]}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool {
		return v.childView != nil && v.childView.child.ID == "bound" && tt.HasText("Bound after spawn")
	})
}

func BenchmarkChatNativeSubagentList1000(b *testing.B) {
	a, id, _ := chatFixture(b, 1)
	v := a.chatFor(id)
	for i := range 1000 {
		v.native = append(v.native, agents.Subagent{ID: fmt.Sprint(i), Name: fmt.Sprintf("Review %d", i), State: "completed"})
	}
	v.nativeOpen = true
	tt := newTester(b, func() { a.nativeChatDialog(id, v) }, 1400, 1000)
	tt.Frame()
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}
