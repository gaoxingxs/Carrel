//go:build !windows

package desktop

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// refreshPath gives an app started from the Dock or a desktop launcher the
// PATH of the person's login shell, where Homebrew, npm and ~/.local/bin put
// agent CLIs and hc.
func refreshPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Markers: a login profile may print its own lines.
	out, err := exec.CommandContext(ctx, shell, "-l", "-c", `printf '\n__AGENTDESK_PATH__%s__AGENTDESK_END__\n' "$PATH"`).Output()
	if err != nil {
		return
	}
	s := string(out)
	start := strings.Index(s, "__AGENTDESK_PATH__")
	end := strings.Index(s, "__AGENTDESK_END__")
	if start < 0 || end < start {
		return
	}
	mergePath(strings.Split(s[start+len("__AGENTDESK_PATH__"):end], ":"))
}

func mergePath(found []string) {
	current := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))
	seen := map[string]bool{}
	for _, p := range current {
		seen[p] = true
	}
	added := false
	for _, p := range found {
		if p != "" && !seen[p] {
			current = append(current, p)
			seen[p] = true
			added = true
		}
	}
	if added {
		_ = os.Setenv("PATH", strings.Join(current, string(os.PathListSeparator)))
	}
}
