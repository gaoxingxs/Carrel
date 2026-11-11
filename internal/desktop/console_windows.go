//go:build windows

package desktop

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

var setConsoleCtrlHandler = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")

// restoreCtrlC undoes an inherited "ignore Ctrl+C". Local terminals inherit
// it from this process, and their programs would then never be interrupted:
// a launch from some shells, scripts and IDE tasks passes it down.
func restoreCtrlC() { _, _, _ = setConsoleCtrlHandler.Call(0, 0) }

// hideConsole keeps a console program run in the background from opening a
// window of its own.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
