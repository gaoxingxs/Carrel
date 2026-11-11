//go:build !windows

package agentproc

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func Snapshot() ([]Process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "ps", "-ax", "-o", "pid=,ppid=,comm=,args=").Output()
	if err != nil {
		return nil, err
	}
	var items []Process
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, _ := strconv.Atoi(fields[0])
		parent, _ := strconv.Atoi(fields[1])
		items = append(items, Process{PID: pid, Parent: parent, Name: fields[2], Command: strings.Join(fields[3:], " ")})
	}
	return items, nil
}
func CommandLine(int) string  { return "" }
func StartTime(int) time.Time { return time.Time{} }
