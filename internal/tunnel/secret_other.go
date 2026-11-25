//go:build !windows

package tunnel

func protectToken(data []byte) ([]byte, error)   { return data, nil }
func unprotectToken(data []byte) ([]byte, error) { return data, nil }
