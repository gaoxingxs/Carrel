//go:build !windows

package desktop

import "os/exec"

func restoreCtrlC() {}

func hideConsole(*exec.Cmd) {}
