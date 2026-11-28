package agents

import (
	"path/filepath"

	"carrel/internal/agentadapters/antigravity"
	"carrel/internal/agentregistry"
)

const antigravityAgent = "Antigravity CLI"

func antigravityIndexPath(root string) string {
	return filepath.Join(root, "cache", "conversation_metadata.json")
}
func (r Roots) antigravityFile(path string) bool {
	return agentregistry.Get("antigravity").Sessions.IndexFile(r.Antigravity, path)
}
func readAntigravity(root string) ([]Record, error) {
	return agentregistry.Get("antigravity").Sessions.Index(root)
}
func workspacePath(uris []string) string { return antigravity.WorkspacePath(uris) }
func userRequest(content string) string  { return antigravity.UserRequest(content) }
