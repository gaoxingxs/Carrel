//go:build windows

package hc

import (
	"os/exec"
	"syscall"

	"agentdesk/internal/procjob"
)

// hc is a console program; a GUI app must not open a window for it. The
// server it starts outlives AgentDesk, so it leaves AgentDesk's job.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	procjob.Detach(cmd)
}
