package agentexec

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"carrel/internal/i18n"
)

// Only model/provider selection survives interactive launch settings. Resume,
// tool grants, arbitrary config overrides and prompts cannot enter this run.
func resolveCommand(agent string, launch []string) ([]string, []string, error) {
	if len(launch) == 0 {
		return nil, nil, errors.New(i18n.T("Choose an installed agent"))
	}
	program, err := exec.LookPath(launch[0])
	if err != nil {
		return nil, nil, err
	}
	program, err = filepath.Abs(program)
	if err != nil {
		return nil, nil, err
	}
	command, rest := []string{program}, launch[1:]
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(program), ".exe"))
	if base == "node" && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		script, e := filepath.Abs(rest[0])
		if e != nil {
			return nil, nil, e
		}
		command, rest = append(command, script), rest[1:]
	} else if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(program))
		if ext == ".cmd" || ext == ".bat" || ext == ".ps1" {
			command, err = npmCommand(agent, program)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	allowed := map[string]bool{"--model": true}
	switch agent {
	case "Codex":
		allowed["-m"], allowed["--profile"], allowed["-p"] = true, true, true
	case "Pi":
		allowed["--provider"], allowed["--thinking"] = true, true
	}
	var options []string
	for i := 0; i < len(rest); i++ {
		key, value, joined := strings.Cut(rest[i], "=")
		if !allowed[key] {
			continue
		}
		if !joined && i+1 < len(rest) && !strings.HasPrefix(rest[i+1], "-") {
			i++
			value = rest[i]
		}
		if value != "" {
			options = append(options, key, value)
		}
	}
	return command, options, nil
}

// npm shims route to Node or a native exe. Bypass cmd/PowerShell so empty
// arguments, Unicode and stdin are preserved; no prompt enters a shell.
func npmCommand(agent, shim string) ([]string, error) {
	paths := map[string][]string{
		"Codex":          {"@openai/codex/bin/codex.js"},
		"Claude Code":    {"@anthropic-ai/claude-code/bin/claude.exe", "@anthropic-ai/claude-code/cli.js"},
		"Pi":             {"@earendil-works/pi-coding-agent/dist/bundle/cli.js", "@mariozechner/pi-coding-agent/dist/cli.js"},
		"CodeBuddy Code": {"@tencent-ai/codebuddy-code/bin/codebuddy"},
	}
	data, err := os.ReadFile(shim)
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(data), "\\", "/")
	for _, rel := range paths[agent] {
		rel = "node_modules/" + rel
		if !strings.Contains(text, rel) {
			continue
		}
		entry := filepath.Join(filepath.Dir(shim), filepath.FromSlash(rel))
		if info, e := os.Stat(entry); e != nil || info.IsDir() {
			continue
		}
		if strings.HasSuffix(entry, ".exe") {
			return []string{entry}, nil
		}
		node := filepath.Join(filepath.Dir(shim), "node.exe")
		if _, e := os.Stat(node); e != nil {
			node, err = exec.LookPath("node")
		}
		if err != nil {
			return nil, err
		}
		return []string{node, entry}, nil
	}
	return nil, fmt.Errorf(i18n.T("Cannot use this agent wrapper for generation; configure its executable directly: %s"), shim)
}
