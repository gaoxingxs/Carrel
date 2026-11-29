//go:build !windows

package remote

import "bytes"

// writeFile uses 0600 files in a 0700 directory on Unix platforms.
func protectClientKey(data []byte) ([]byte, error)   { return bytes.Clone(data), nil }
func unprotectClientKey(data []byte) ([]byte, error) { return bytes.Clone(data), nil }
