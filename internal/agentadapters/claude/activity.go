package claude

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
	o.Final = meta.Message.ClaudeStop == "end_turn"
	return o
}
