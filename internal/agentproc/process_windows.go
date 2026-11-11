//go:build windows

package agentproc

import (
	"golang.org/x/sys/windows"
	"syscall"
	"time"
	"unsafe"
)

// Creation time prevents a stale runtime marker from following a reused PID.
func StartTime(pid int) time.Time {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return time.Time{}
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return time.Time{}
	}
	return time.Unix(0, created.Nanoseconds()).UTC()
}

func Snapshot() ([]Process, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var items []Process
	for err = windows.Process32First(h, &entry); err == nil; err = windows.Process32Next(h, &entry) {
		items = append(items, Process{PID: int(entry.ProcessID), Parent: int(entry.ParentProcessID), Name: windows.UTF16ToString(entry.ExeFile[:])})
	}
	return items, nil
}

var ntQuery = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryInformationProcess")

func CommandLine(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var needed uint32
	_, _, _ = ntQuery.Call(uintptr(h), 60, 0, 0, uintptr(unsafe.Pointer(&needed)))
	if needed < 16 || needed > 128<<10 {
		return ""
	}
	buffer := make([]byte, needed)
	status, _, _ := ntQuery.Call(uintptr(h), 60, uintptr(unsafe.Pointer(&buffer[0])), uintptr(needed), uintptr(unsafe.Pointer(&needed)))
	if status != 0 {
		return ""
	}
	u := (*struct {
		Length, MaximumLength uint16
		Buffer                *uint16
	})(unsafe.Pointer(&buffer[0]))
	if u.Buffer == nil || u.Length == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(u.Buffer, int(u.Length)/2))
}
