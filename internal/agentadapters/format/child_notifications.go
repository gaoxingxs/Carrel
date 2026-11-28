package format

import (
	"strings"

	"carrel/internal/agentapi"
)

func ChildNotifications(r ChildRecord, messages []agentapi.Message, emit func(agentapi.ChildEvent)) {
	put := func(child agentapi.Child) { emit(agentapi.ChildEvent{Child: child}) }
	if r.ToolUseResult.AgentID != "" {
		callID := ""
		failed := false
		for _, m := range messages {
			if m.Kind == "result" {
				callID = m.CallID
				failed = m.Error
				break
			}
		}
		state := ChildState(r.ToolUseResult.Status)
		if r.ToolUseResult.IsAsync {
			state = "running"
		}
		if state == "" && callID != "" {
			state = "completed"
		}
		if failed {
			state = "failed"
		}
		put(agentapi.Child{ID: r.ToolUseResult.AgentID, CallID: callID, Task: TargetLine(r.ToolUseResult.Description), State: state})
	}
	if r.Data.Type == "agent_progress" && r.Data.AgentID != "" {
		put(agentapi.Child{ID: r.Data.AgentID, CallID: r.ParentToolUseID, State: "running"})
	}
	// Notifications are intentionally excluded from main chat prose but still
	// carry the background task's explicit completion state.
	for _, block := range Blocks(r.Message.Content) {
		if !strings.HasPrefix(strings.TrimSpace(block.Text), "<task-notification>") {
			continue
		}
		id, state := XMLField(block.Text, "task-id"), ChildState(XMLField(block.Text, "status"))
		if state != "" {
			emit(agentapi.ChildEvent{Child: agentapi.Child{ID: id, State: state}, ExistingOnly: true})
		}
	}
}
