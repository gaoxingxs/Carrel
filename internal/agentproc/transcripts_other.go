//go:build !windows

package agentproc

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func openRollouts(ctx context.Context, pid int) []string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	// -b avoids blocking kernel calls; -nP avoids hostname/service lookups.
	b, _ := exec.CommandContext(ctx, "lsof", "-b", "-nP", "-a", "-p", strconv.Itoa(pid), "-Ffan").Output()
	var paths []string
	writable := false
	for _, field := range strings.Split(string(b), "\n") {
		if len(field) < 2 {
			continue
		}
		switch field[0] {
		case 'f':
			writable = false
		case 'a':
			writable = field[1:] == "w" || field[1:] == "u"
		case 'n':
			if writable && rolloutPath(field[1:]) {
				paths = append(paths, field[1:])
			}
		}
	}
	return paths
}
