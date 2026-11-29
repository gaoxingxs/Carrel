package quota

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const validatedSHA256 = "a3c1da45993afff85849d15c0c0bdfef1eed8d048489f9c03f046ec3f8d3221d"

type location struct {
	cache, base uint64
	attempted   time.Time
	status      Status
	valid       bool
}
type windowsObserver struct{ locations map[string]*location }

func NewObserver() Observer { return &windowsObserver{locations: map[string]*location{}} }

type processMemory struct {
	ctx    context.Context
	handle windows.Handle
	bytes  int
	limit  int
	budget *int
}

func (m *processMemory) Read(addr uint64, n int) ([]byte, error) {
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	if !pointer(addr) || n < 1 || n > 1<<20 || addr+uint64(n) > 0x0000800000000000 || m.bytes+n > m.limit {
		return nil, errLayout
	}
	if m.budget != nil {
		if n > *m.budget {
			return nil, errLayout
		}
		*m.budget -= n
	}
	m.bytes += n
	b := make([]byte, n)
	var read uintptr
	if err := windows.ReadProcessMemory(m.handle, uintptr(addr), &b[0], uintptr(n), &read); err != nil {
		return nil, err
	}
	if read != uintptr(n) {
		return nil, errLayout
	}
	return b, nil
}

func (o *windowsObserver) Observe(ctx context.Context) Result {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result := Result{Status: NotRunning}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return Result{Status: Denied}
	}
	defer windows.CloseHandle(snap)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	seen := map[string]bool{}
	budget := 256 << 20
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if ctx.Err() != nil {
			break
		}
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "antigravity-cli.exe") {
			continue
		}
		s, status, scope := o.observeProcess(ctx, entry.ProcessID, &budget)
		if scope != "" {
			seen[scope] = true
		}
		result.Status = status
		if status == Available {
			result.Snapshots = append(result.Snapshots, s)
		}
	}
	if ctx.Err() == nil {
		for key := range o.locations {
			if !seen[key] {
				delete(o.locations, key)
			}
		}
	}
	if len(result.Snapshots) > 0 {
		result.Status = Available
	}
	return result
}

func (o *windowsObserver) observeProcess(ctx context.Context, pid uint32, budget *int) (Snapshot, Status, string) {
	var empty Snapshot
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		return empty, Denied, ""
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return empty, Denied, ""
	}
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%d", pid, created.HighDateTime, created.LowDateTime))))
	l := o.locations[scope]
	if l == nil {
		l = &location{}
		o.locations[scope] = l
	}
	if l.cache == 0 && time.Since(l.attempted) < 5*time.Minute {
		return empty, l.status, scope
	}
	if l.cache == 0 && *budget < 1<<20 {
		return empty, NoCache, scope
	}
	m := &processMemory{ctx: ctx, handle: h, limit: *budget, budget: budget}
	if !l.valid {
		l.attempted = time.Now()
		l.status = Unsupported
		base, ok := validateProcess(m)
		if !ok {
			return empty, l.status, scope
		}
		l.base = base
		l.valid = true
	}
	if l.cache != 0 {
		m.limit = 256 << 10
		s, err := readSnapshot(m, l.cache, l.base, time.Now())
		if err == nil {
			s.Scope = scope
			s.PID = pid
			return s, Available, scope
		}
		// Do not rescan a changing heap at polling frequency.
		l.cache = 0
		l.attempted = time.Now()
		l.status = NoCache
		return empty, NoCache, scope
	}
	l.attempted = time.Now()
	l.status = NoCache
	cache, s, err := locateCache(m, l.base)
	if err != nil {
		return empty, l.status, scope
	}
	l.cache = cache
	l.status = Available
	s.Scope = scope
	s.PID = pid
	return s, Available, scope
}

func validateProcess(m *processMemory) (uint64, bool) {
	var modules [1024]windows.Handle
	var needed uint32
	if windows.EnumProcessModules(m.handle, &modules[0], uint32(unsafe.Sizeof(modules)), &needed) != nil || needed == 0 {
		return 0, false
	}
	base := uint64(modules[0])
	var path [32768]uint16
	if windows.GetModuleFileNameEx(m.handle, modules[0], &path[0], uint32(len(path))) != nil {
		return 0, false
	}
	f, err := os.Open(windows.UTF16ToString(path[:]))
	if err != nil {
		return 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 512<<20 {
		return 0, false
	}
	hash := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if m.ctx.Err() != nil {
			return 0, false
		}
		n, e := f.Read(buf)
		hash.Write(buf[:n])
		if e == io.EOF {
			break
		}
		if e != nil {
			return 0, false
		}
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != validatedSHA256 {
		return 0, false
	}
	p, err := pe.NewFile(f)
	if err != nil {
		return 0, false
	}
	opt, ok := p.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || p.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return 0, false
	}
	header, err := m.Read(base, 64)
	if err != nil || string(header[:2]) != "MZ" {
		return 0, false
	}
	off := binary.LittleEndian.Uint32(header[60:])
	if off > 1<<20 {
		return 0, false
	}
	nt, err := m.Read(base+uint64(off), 88)
	if err != nil || string(nt[:4]) != "PE\x00\x00" || binary.LittleEndian.Uint32(nt[8:]) != p.TimeDateStamp || binary.LittleEndian.Uint32(nt[80:]) != opt.SizeOfImage {
		return 0, false
	}
	name, err := m.Read(base+cacheNameRVA, 24)
	return base, err == nil && string(name) == "retrieveUserQuotaSummary"
}

func locateCache(m *processMemory, base uint64) (uint64, Snapshot, error) {
	needle := binary.LittleEndian.AppendUint64(nil, base+cacheNameRVA)
	needle = binary.LittleEndian.AppendUint64(needle, 24)
	var addr uint64
	for addr < 0x0000800000000000 && m.bytes < m.limit && m.ctx.Err() == nil {
		var info windows.MemoryBasicInformation
		if windows.VirtualQueryEx(m.handle, uintptr(addr), &info, unsafe.Sizeof(info)) != nil {
			break
		}
		start, size := uint64(info.BaseAddress), uint64(info.RegionSize)
		if size == 0 || start+size <= addr {
			break
		}
		addr = start + size
		protect := info.Protect & 0xff
		if info.State != windows.MEM_COMMIT || info.Type != 0x20000 /* MEM_PRIVATE */ || info.Protect&windows.PAGE_GUARD != 0 || !(protect == 2 || protect == 4 || protect == 8 || protect == 32 || protect == 64 || protect == 128) {
			continue
		}
		for pos := start; pos < addr && m.bytes+64 < m.limit && m.ctx.Err() == nil; {
			n := int(min(uint64(1<<20), addr-pos, uint64(m.limit-m.bytes)))
			b, err := m.Read(pos, n)
			if err == nil {
				for offset := 0; offset < len(b); {
					found := bytes.Index(b[offset:], needle)
					if found < 0 {
						break
					}
					offset += found
					candidate := pos + uint64(offset)
					if s, e := readSnapshot(m, candidate, base, time.Now()); e == nil {
						return candidate, s, nil
					}
					offset++
				}
			}
			step := n
			if pos+uint64(n) < addr && n > 15 {
				step -= 15
			}
			if step == 0 {
				break
			}
			pos += uint64(step)
		}
	}
	return 0, Snapshot{}, errLayout
}
