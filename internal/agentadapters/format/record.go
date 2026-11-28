package format

import (
	"encoding/json"

	"carrel/internal/agentapi"
)

type Record struct {
	Type, ID, UUID, ParentID, ParentUUID, Role, Name    string
	CallID                                              string `json:"call_id"`
	CallIDCamel                                         string `json:"callId"`
	Timestamp                                           json.RawMessage
	IsSidechain, IsMeta                                 bool
	IsAPIErrorMessage                                   bool
	Message, Payload, Content, Arguments, Input, Output json.RawMessage
	ModelID, Provider, ThinkingLevel, Effort            json.RawMessage
	ProviderData                                        struct {
		SkipRun         bool
		Error           json.RawMessage
		Model, RawUsage json.RawMessage
	}
}

func (r Record) Base() agentapi.Message {
	id := r.UUID
	if id == "" {
		id = r.ID
	}
	parent := r.ParentUUID
	if parent == "" {
		parent = r.ParentID
	}
	return agentapi.Message{ID: id, ParentID: parent, At: Time(r.Timestamp)}
}
