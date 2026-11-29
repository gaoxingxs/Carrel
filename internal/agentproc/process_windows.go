//go:build windows

package agentproc

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// EnvironmentValue reads one bounded environment value from our child's PEB.
// Callers first restrict candidates to this process's direct children. Nothing
// else from the environment is returned or logged. An unreadable process never
// falls back to a guessed terminal identity.
func EnvironmentValue(pid int, name string) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var basic windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&basic), uint32(unsafe.Sizeof(basic)), nil) != nil {
		return ""
	}
	width := int(unsafe.Sizeof(uintptr(0)))
	peb := uintptr(unsafe.Pointer(basic.PebBaseAddress))
	paramsOffset, envOffset := uintptr(unsafe.Offsetof(windows.PEB{}.ProcessParameters)), uintptr(unsafe.Offsetof(windows.RTL_USER_PROCESS_PARAMETERS{}.Environment))
	var wow uintptr
	if width == 8 && windows.NtQueryInformationProcess(h, windows.ProcessWow64Information, unsafe.Pointer(&wow), uint32(unsafe.Sizeof(wow)), nil) == nil && wow != 0 {
		peb, width, paramsOffset, envOffset = wow, 4, 0x10, 0x48
	}
	readPointer := func(address uintptr) uintptr {
		var bytes [8]byte
		if windows.ReadProcessMemory(h, address, &bytes[0], uintptr(width), nil) != nil {
			return 0
		}
		if width == 4 {
			return uintptr(binary.LittleEndian.Uint32(bytes[:4]))
		}
		return uintptr(binary.LittleEndian.Uint64(bytes[:]))
	}
	params := readPointer(peb + paramsOffset)
	if params == 0 {
		return ""
	}
	env := readPointer(params + envOffset)
	if env == 0 {
		return ""
	}
	var line []uint16
	// Read up to the next page boundary so the terminating page never needs
	// an inaccessible neighbour; Windows environment blocks are UTF-16.
	for read := uintptr(0); read < 1<<20; {
		n := min(uintptr(4096)-(env+read)%4096, (1<<20)-read)
		bytes := make([]byte, n)
		if windows.ReadProcessMemory(h, env+read, &bytes[0], n, nil) != nil {
			return ""
		}
		for at := 0; at+1 < len(bytes); at += 2 {
			ch := binary.LittleEndian.Uint16(bytes[at:])
			if ch != 0 {
				line = append(line, ch)
				continue
			}
			if len(line) == 0 {
				return ""
			}
			key, value, _ := strings.Cut(windows.UTF16ToString(line), "=")
			if strings.EqualFold(key, name) {
				return value
			}
			line = line[:0]
		}
		read += n
	}
	return ""
}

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
