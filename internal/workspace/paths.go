package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"strings"
)

// StoreKey preserves the namespace used by existing core terminals.
func StoreKey(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	h := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(h[:8])
}
