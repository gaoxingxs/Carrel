//go:build windows

package tunnel

import (
	"os/exec"
	"syscall"
)

func configureProcess(cmd *exec.Cmd) {
	// Native clients run directly, without a shell or a console window. They
	// inherit Carrel's kill-on-close job, including any descendants.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
