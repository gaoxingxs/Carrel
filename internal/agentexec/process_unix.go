//go:build !windows

package agentexec

import (
	"os/exec"
	"syscall"
)

func startProcess(cmd *exec.Cmd) (stop, cleanup func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	stop = func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return stop, stop, nil
}
