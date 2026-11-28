package antigravity

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"carrel/internal/agentapi"
)

func usageFolders(root string) map[string]string {
	folders := map[string]string{}
	if root == "" {
		return folders
	}
	var recent map[string]string
	if b, err := os.ReadFile(filepath.Join(root, "cache", "last_conversations.json")); err == nil && json.Unmarshal(b, &recent) == nil {
		for path, id := range recent {
			folders[id] = path
		}
	}
	var index struct {
		Conversations map[string]struct {
			Summary struct{ WorkspaceURIs []string }
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "cache", "conversation_metadata.json")); err == nil && json.Unmarshal(b, &index) == nil {
		for id, c := range index.Conversations {
			for _, raw := range c.Summary.WorkspaceURIs {
				u, err := url.Parse(raw)
				if err != nil || u.Scheme != "file" {
					continue
				}
				path := u.Path
				if runtime.GOOS == "windows" {
					if len(path) > 2 && path[0] == '/' && path[2] == ':' {
						path = path[1:]
					} else if u.Host != "" {
						path = "//" + u.Host + path
					}
				}
				if strings.TrimSpace(path) != "" {
					folders[id] = filepath.Clean(filepath.FromSlash(path))
					break
				}
			}
		}
	}
	return folders
}
func usageInit(p *agentapi.UsageState, source, path string, folders map[string]string) {
	if p.Session == "" {
		rel, _ := filepath.Rel(source, path)
		p.Session = strings.Split(rel, string(os.PathSeparator))[0]
	}
	p.Cwd = folders[p.Session]
}
func usageReset(p, old *agentapi.UsageState) { p.Session, p.Cwd = old.Session, old.Cwd }
