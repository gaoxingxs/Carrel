//go:build windows

package hc

import (
	"os/exec"
	"syscall"

	"carrel/internal/procjob"
)

// hc is a console program; a GUI app must not open a window for it. The
// server it starts outlives Carrel, so it leaves Carrel's job.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	procjob.Detach(cmd)
}
