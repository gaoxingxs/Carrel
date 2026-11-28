package codex

import (
	"encoding/json"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
)

func activity(line []byte) agentapi.ActivityObservation {
	var meta struct {
		Type                string
		Timestamp           json.RawMessage
		IsSidechain, IsMeta bool
		Payload             struct {
			Type, Phase      string
			LastAgentMessage string `json:"last_agent_message"`
		}
		Message struct {
			StopReason string
			ClaudeStop string `json:"stop_reason"`
		}
		ProviderData struct{ SkipRun bool }
	}
	if json.Unmarshal(line, &meta) != nil || meta.IsSidechain || meta.IsMeta || meta.ProviderData.SkipRun {
		return agentapi.ActivityObservation{Skip: true}
	}
	o := agentapi.ActivityObservation{At: format.Time(meta.Timestamp)}
	if meta.Type == "event_msg" {
		o.Handled = true
		switch meta.Payload.Type {
		case "task_started":
			o.State = "processing"
		case "task_complete", "task_completed":
			o.State = "finished"
			o.Text = meta.Payload.LastAgentMessage
		case "turn_aborted":
			o.State = "interrupted"
		}
		return o
	}
	o.Final = meta.Payload.Phase == "final" || meta.Payload.Phase == "final_answer"
	return o
}
