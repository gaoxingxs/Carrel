//go:build windows

package hc

import (
	"os/exec"
	"syscall"
)

// hc is a console program; a GUI app must not open a window for it.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
