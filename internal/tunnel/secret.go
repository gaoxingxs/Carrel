package tunnel

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func validToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if len(token) < 16 || len(token) > 2048 || strings.ContainsAny(token, " \t\r\n\x00") {
		return "", errors.New("paste the Cloudflare tunnel token, without the install command")
	}
	return token, nil
}

// Tokens live outside workspace.json. Windows encrypts for the current OS
// user; Unix uses a private file, as cloudflared's own credentials do.
func SaveToken(dir, token string) error {
	token, err := validToken(token)
	if err != nil {
		return err
	}
	data, err := protectToken([]byte(token))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".cloudflare-token-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "cloudflare-token"))
}

func LoadToken(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "cloudflare-token"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (16<<10)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 16<<10 {
		return "", errors.New("invalid saved Cloudflare token")
	}
	plain, err := unprotectToken(data)
	if err != nil {
		return "", err
	}
	return validToken(string(plain))
}
