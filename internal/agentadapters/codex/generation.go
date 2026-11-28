package codex

import (
	"fmt"
	"io"
	"os"

	"carrel/internal/agentapi"
	"carrel/internal/i18n"
)

func generation() *agentapi.Generation {
	return &agentapi.Generation{AllowedOptions: []string{"--model", "-m", "--profile", "-p"}, Packages: []string{"@openai/codex/bin/codex.js"}, Help: []string{"exec", "--help"}, Arguments: func(options []string, output string) ([]string, []string) {
		args := append([]string{}, options...)
		var required []string
		args = append(args, "exec", "--ephemeral", "--ignore-rules", "--sandbox", "read-only", "--skip-git-repo-check", "--color", "never",
			"--disable", "shell_tool", "--disable", "hooks", "--disable", "apps", "--disable", "multi_agent", "--disable", "multi_agent_v2",
			"-c", `web_search="disabled"`, "-c", "project_doc_max_bytes=0", "-c", "notify=[]", "--output-last-message", output, "-")
		required = []string{"--ephemeral", "--ignore-rules", "--sandbox", "--output-last-message"}
		return args, required
	}, Result: func(stdout, output string) (string, error) {
		f, e := os.Open(output)
		if e != nil {
			return "", fmt.Errorf(i18n.T("The agent did not return a commit message: %w"), e)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, (16<<10)+1))
		return string(b), e
	}, Prepare: prepareGeneration}
}
