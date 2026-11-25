// Package agentexec runs a short, independent CLI request without a terminal.
package agentexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"carrel/internal/i18n"
)

var Names = []string{"Codex", "Claude Code", "Pi", "CodeBuddy Code"}

const messageLimit = 16 << 10

// Generate preserves CLI authentication/configuration, but constructs its own
// noninteractive arguments. Nothing executes until the caller requests it.
func Generate(ctx context.Context, agent string, launch []string, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	command, options, err := resolveCommand(agent, launch)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "carrel-commit-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir) // exclusively our temporary directory
	args, required, err := arguments(agent, options, filepath.Join(dir, "message.txt"))
	if err != nil {
		return "", err
	}
	call := func(input string, args ...string) (string, error) {
		return run(ctx, dir, command, args, input)
	}
	helpArgs := []string{"--help"}
	if agent == "Codex" {
		helpArgs = []string{"exec", "--help"}
	}
	help, err := call("", helpArgs...)
	if err != nil {
		return "", err
	}
	for _, flag := range required {
		if !strings.Contains(help, flag) {
			return "", fmt.Errorf(i18n.T("Update %s: this version does not support %s"), agent, flag)
		}
	}
	if agent == "Codex" {
		// An empty mcp_servers table is merged with user configuration; it
		// does NOT clear it. Disable every configured server individually.
		out, e := call("", append(append([]string{}, options...), "mcp", "list", "--json")...)
		if e != nil {
			return "", e
		}
		overrides, e := codexMCPOverrides(out)
		if e != nil {
			return "", e
		}
		args = append(overrides, args...)
	}
	out, err := call(prompt, args...)
	if err != nil {
		return "", err
	}
	if agent == "Codex" {
		f, e := os.Open(filepath.Join(dir, "message.txt"))
		if e != nil {
			return "", fmt.Errorf(i18n.T("The agent did not return a commit message: %w"), e)
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, messageLimit+1))
		if e != nil {
			return "", e
		}
		out = string(b)
	} else if agent == "Claude Code" || agent == "CodeBuddy Code" {
		var result struct {
			Result  string `json:"result"`
			IsError bool   `json:"is_error"`
			Subtype string `json:"subtype"`
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			return "", errors.New(i18n.T("The agent returned an invalid response"))
		}
		if result.IsError || (result.Subtype != "" && result.Subtype != "success") {
			return "", fmt.Errorf("%s: %s", agent, diagnostic(result.Result))
		}
		out = result.Result
	}
	return cleanMessage(out)
}

func arguments(agent string, options []string, output string) ([]string, []string, error) {
	args := append([]string{}, options...)
	var required []string
	switch agent {
	case "Codex":
		args = append(args, "exec", "--ephemeral", "--ignore-rules", "--sandbox", "read-only", "--skip-git-repo-check", "--color", "never",
			"--disable", "shell_tool", "--disable", "hooks", "--disable", "apps", "--disable", "multi_agent", "--disable", "multi_agent_v2",
			"-c", `web_search="disabled"`, "-c", "project_doc_max_bytes=0", "-c", "notify=[]", "--output-last-message", output, "-")
		required = []string{"--ephemeral", "--ignore-rules", "--sandbox", "--output-last-message"}
	case "Claude Code", "CodeBuddy Code":
		args = append(args, "-p", "--output-format", "json", "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--no-session-persistence", "--settings", `{"disableAllHooks":true}`)
		required = []string{"--tools", "--strict-mcp-config", "--no-session-persistence", "--settings"}
		if agent == "Claude Code" {
			args = append(args, "--safe-mode")
			required = append(required, "--safe-mode")
		} else {
			args = append(args, "--permission-mode", "dontAsk", "--setting-sources", "user")
			required = append(required, "--permission-mode", "--setting-sources")
		}
	case "Pi":
		required = []string{"--no-session", "--no-tools", "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-context-files"}
		args = append(args, "-p")
		args = append(args, required...)
	default:
		return nil, nil, fmt.Errorf(i18n.T("Commit message generation is not supported for %s"), agent)
	}
	return args, required, nil
}

func codexMCPOverrides(out string) ([]string, error) {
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

func cleanMessage(out string) (string, error) {
	if len(out) > messageLimit {
		return "", errors.New(i18n.T("The generated commit message is too long"))
	}
	out = strings.TrimSpace(strings.ReplaceAll(out, "\r\n", "\n"))
	if strings.HasPrefix(out, "```") {
		lines := strings.Split(out, "\n")
		if len(lines) >= 3 && lines[len(lines)-1] == "```" {
			out = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	if out == "" {
		return "", errors.New(i18n.T("The agent returned an empty commit message"))
	}
	for _, r := range out {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || r == unicode.ReplacementChar {
			return "", errors.New(i18n.T("The agent returned an invalid response"))
		}
	}
	return out, nil
}

type cappedBuffer struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (b *cappedBuffer) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{b}, r)
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n > b.limit-b.Len() {
		p = p[:max(0, b.limit-b.Len())]
		b.truncated = true
	}
	b.Buffer.Write(p)
	return n, nil
}

func diagnostic(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2048 {
		s = strings.ToValidUTF8(s[:2048], "") + "…"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func run(ctx context.Context, dir string, command, args []string, input string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cmd := exec.Command(command[0], append(append([]string{}, command[1:]...), args...)...)
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
	cmd.WaitDelay = 2 * time.Second
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "CLAUDECODE", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	var out = cappedBuffer{limit: 1 << 20}
	var stderr = cappedBuffer{limit: 8 << 10}
	cmd.Stdout, cmd.Stderr = &out, &stderr
	stop, cleanup, err := startProcess(cmd)
	if err != nil {
		return "", err
	}
	defer cleanup()
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			stop()
		case <-done:
		}
	}()
	err = cmd.Wait()
	close(done)
	<-exited
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		detail := diagnostic(stderr.String())
		if detail == "" {
			detail = diagnostic(out.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("Agent: %s", detail)
	}
	if out.truncated {
		return "", errors.New(i18n.T("The agent returned too much output"))
	}
	return out.String(), nil
}
