package codex

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"carrel/internal/i18n"
)

func prepareGeneration(call func(string, ...string) (string, error), options []string) ([]string, error) { // An empty mcp_servers table is merged with user configuration; it
	// does NOT clear it. Disable every configured server individually.
	out, e := call("", append(append([]string{}, options...), "mcp", "list", "--json")...)
	if e != nil {
		return nil, e
	}
	overrides, e := MCPOverrides(out)
	if e != nil {
		return nil, e
	}
	return overrides, nil
}
func MCPOverrides(out string) ([]string, error) {
	var servers []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &servers); err != nil || strings.TrimSpace(out) == "null" {
		return nil, errors.New(i18n.T("Could not read the agent's MCP configuration"))
	}
	var entries []string
	for _, s := range servers {
		if s.Name == "" {
			return nil, errors.New(i18n.T("Could not read the agent's MCP configuration"))
		}
		// Codex splits dotted override paths literally; quoted path parts
		// become a different server. A TOML inline table preserves names.
		entries = append(entries, strconv.Quote(s.Name)+"={enabled=false,required=false}")
	}
	return []string{"-c", "mcp_servers={" + strings.Join(entries, ",") + "}"}, nil
}
