//go:build windows

// Package procjob ends the programs Carrel starts when Carrel ends,
// however it ends, unless they are meant to outlive it.
package procjob

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// job holds this process and the programs it starts, which Windows ends
// when the last handle to it closes: when this process exits, also killed
// or crashed. A shell in a local terminal would otherwise outlive a hangup
// it ignores, as MyGo kills it only a moment later, in this process.
var job windows.Handle

// Contain puts this process in a job that ends its programs with it.
// Windows 8+ supports nesting inside a launcher's job. Detached children
// leave our immediate job and remain in any outer job that forbids breakaway.
func Contain() {
	if job != 0 {
		return
	}
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err = windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(h)
		return
	}
	if err = windows.AssignProcessToJobObject(h, windows.CurrentProcess()); err != nil {
		windows.CloseHandle(h)
		return
	}
	job = h
}

// Detach starts cmd outside the job, for a program that outlives
// Carrel: the core server, an editor or a file manager it opens.
func Detach(cmd *exec.Cmd) {
	if job == 0 {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_BREAKAWAY_FROM_JOB
}
