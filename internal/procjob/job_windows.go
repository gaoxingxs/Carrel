//go:build windows

// Package procjob ends the programs AgentDesk starts when AgentDesk ends,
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

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

// Contain puts this process in a job that ends its programs with it. It
// does nothing where a program could then not leave the job, inside a job
// of another's that forbids it: the core server must outlive the window.
func Contain() {
	if job != 0 {
		return
	}
	var inJob int32
	if ok, _, _ := isProcessInJob.Call(uintptr(windows.CurrentProcess()), 0, uintptr(unsafe.Pointer(&inJob))); ok == 0 {
		return
	}
	if inJob != 0 {
		var outer windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		if windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&outer)), uint32(unsafe.Sizeof(outer)), nil) != nil ||
			outer.BasicLimitInformation.LimitFlags&(windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK|windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK) == 0 {
			return
		}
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
// AgentDesk: the core server, an editor or a file manager it opens.
func Detach(cmd *exec.Cmd) {
	if job == 0 {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_BREAKAWAY_FROM_JOB
}
