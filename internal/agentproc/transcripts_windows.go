package agentproc

import (
	"context"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessHandleInformation is a per-process snapshot (Windows 8+), not a
// system-wide handle scan. Layout: phnt/ntpsapi.h, PROCESS_HANDLE_TABLE_ENTRY_INFO.
type processHandleEntry struct {
	Value                              windows.Handle
	HandleCount, PointerCount          uintptr
	Access, Type, Attributes, Reserved uint32
}

func openRollouts(ctx context.Context, pid int) []string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_DUP_HANDLE, false, uint32(pid))
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(process)
	var buffer []byte
	for size := uint32(16 << 10); size <= 4<<20; {
		buffer = make([]byte, size)
		var needed uint32
		err = windows.NtQueryInformationProcess(process, windows.ProcessHandleInformation, unsafe.Pointer(&buffer[0]), size, &needed)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) || ctx.Err() != nil {
			return nil
		}
		size = max(size*2, needed)
	}
	if err != nil {
		return nil
	}
	header := 2 * int(unsafe.Sizeof(uintptr(0)))
	count := *(*uintptr)(unsafe.Pointer(&buffer[0]))
	entrySize := int(unsafe.Sizeof(processHandleEntry{}))
	if count > uintptr((len(buffer)-header)/entrySize) {
		return nil
	}
	var paths []string
	name := make([]uint16, 32768)
	for i := 0; i < int(count) && ctx.Err() == nil; i++ {
		e := (*processHandleEntry)(unsafe.Pointer(&buffer[header+i*entrySize]))
		if e.Access&(windows.FILE_WRITE_DATA|windows.FILE_APPEND_DATA) == 0 {
			continue
		}
		var handle windows.Handle
		if windows.DuplicateHandle(process, e.Value, windows.CurrentProcess(), &handle, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
			continue
		}
		path := rolloutHandlePath(handle, name)
		windows.CloseHandle(handle)
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

func rolloutHandlePath(handle windows.Handle, name []uint16) string {
	// Never query pipe names: that can block on a synchronous pipe operation.
	kind, err := windows.GetFileType(handle)
	if err != nil || kind != windows.FILE_TYPE_DISK {
		return ""
	}
	n, err := windows.GetFinalPathNameByHandle(handle, &name[0], uint32(len(name)), 8) // FILE_NAME_OPENED
	if err != nil || n == 0 || n >= uint32(len(name)) {
		return ""
	}
	path := windows.UTF16ToString(name[:n])
	if strings.HasPrefix(path, `\\?\UNC\`) {
		path = `\\` + strings.TrimPrefix(path, `\\?\UNC\`)
	} else {
		path = strings.TrimPrefix(path, `\\?\`)
	}
	if rolloutPath(path) {
		return path
	}
	return ""
}
