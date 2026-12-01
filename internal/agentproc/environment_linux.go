package agentproc

import (
	"bytes"
	"os"
	"strconv"
)

func EnvironmentValue(pid int, name string) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return ""
	}
	for _, entry := range bytes.Split(b, []byte{0}) {
		key, value, ok := bytes.Cut(entry, []byte{'='})
		if ok && string(key) == name {
			return string(value)
		}
	}
	return ""
}
