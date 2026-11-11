//go:build !windows

package hc

import "os/exec"

func hideWindow(*exec.Cmd) {}
