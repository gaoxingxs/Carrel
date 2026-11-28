package agents

import (
	"encoding/json"

	"carrel/internal/agentadapters/format"
	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

type ChatMessage = agentapi.Message

func ChatLine(agent string, line []byte) []ChatMessage { return chatLine(agent, line, nil) }
func chatLine(agent string, line []byte, status *ChatStatus) []ChatMessage {
	return chatLineMode(agent, line, status, false)
}
func chatLineMode(agent string, line []byte, status *ChatStatus, child bool) []ChatMessage {
	return agentregistry.Decode(agent, line, status, child)
}
func chatTime(raw json.RawMessage) int64            { return format.Time(raw) }
func chatBlocks(raw json.RawMessage) []format.Block { return format.Blocks(raw) }
