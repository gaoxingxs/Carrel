package agents

import "carrel/internal/agentregistry"

func CodexSession(path string) (Record, bool) {
	return agentregistry.Get("codex").Sessions.Metadata(path)
}
