// Package agentexec runs a short, independent CLI request without a terminal.
package agentexec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"carrel/internal/agentadapters/codex"
	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
	"carrel/internal/i18n"
)

var Names = func() []string {
	names := agentregistry.Names(func(a *agentapi.Adapter) bool { return a.Generate != nil })
	slices.SortStableFunc(names, func(a, b string) int {
		return agentregistry.Get(a).Generate.Order - agentregistry.Get(b).Generate.Order
	})
	return names
}()

const messageLimit = 16 << 10

// Generate preserves CLI authentication/configuration, but constructs its own
// noninteractive arguments. Nothing executes until the caller requests it.
func Generate(ctx context.Context, agent string, launch []string, prompt string) (string, error) {
	a := agentregistry.Get(agent)
	if a == nil || a.Generate == nil {
		return "", fmt.Errorf(i18n.T("Commit message generation is not supported for %s"), agent)
	}
	g := a.Generate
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
	help, err := call("", g.Help...)
	if err != nil {
		return "", err
	}
	for _, flag := range required {
		if !strings.Contains(help, flag) {
			return "", fmt.Errorf(i18n.T("Update %s: this version does not support %s"), agent, flag)
		}
	}
	if g.Prepare != nil {
		overrides, e := g.Prepare(call, options)
		if e != nil {
			return "", e
		}
		args = append(overrides, args...)
	}

	out, err := call(prompt, args...)
	if err != nil {
		return "", err
	}
	out, err = g.Result(out, filepath.Join(dir, "message.txt"))
	if err != nil {
		return "", err
	}
	return cleanMessage(out)
}

func arguments(agent string, options []string, output string) ([]string, []string, error) {
	a := agentregistry.Get(agent)
	if a == nil || a.Generate == nil {
		return nil, nil, fmt.Errorf(i18n.T("Commit message generation is not supported for %s"), agent)
	}
	args, required := a.Generate.Arguments(options, output)
	return args, required, nil
}

func codexMCPOverrides(out string) ([]string, error) { return codex.MCPOverrides(out) }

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
