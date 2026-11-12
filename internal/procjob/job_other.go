//go:build !windows

package procjob

import "os/exec"

// Contain does nothing here: a terminal's programs end with its hangup.
func Contain() {}

// Detach does nothing here.
func Detach(*exec.Cmd) {}
