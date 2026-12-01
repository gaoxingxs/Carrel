package agentproc

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// Read only the requested value from a direct child's initial environment.
// Shell names are not identities: /bin/sh can appear as bash in macOS ps.
func EnvironmentValue(pid int, name string) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 4 {
		return ""
	}
	argc := int(binary.NativeEndian.Uint32(b[:4]))
	return processArgumentEnvironment(b[4:], argc, name)
}

// KERN_PROCARGS2 contains the executable path, NUL padding, argc arguments,
// then NUL-separated environment entries. Arguments may themselves contain '='.
func processArgumentEnvironment(b []byte, argc int, name string) string {
	end := bytes.IndexByte(b, 0)
	if end < 0 || argc <= 0 {
		return ""
	}
	b = bytes.TrimLeft(b[end+1:], "\x00")
	for range argc {
		end = bytes.IndexByte(b, 0)
		if end < 0 {
			return ""
		}
		b = b[end+1:]
	}
	for _, entry := range bytes.Split(b, []byte{0}) {
		key, value, ok := bytes.Cut(entry, []byte{'='})
		if ok && string(key) == name {
			return string(value)
		}
	}
	return ""
}
