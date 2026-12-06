package tunnel

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"carrel/internal/relay"
)

type RelayOptions struct {
	URL string
}

// RelayURL validates and normalizes a custom WSS relay URL.
func RelayURL(raw string) (string, error) {
	return relay.NormalizeURL(raw)
}

func validRelayToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if len(token) < 8 || len(token) > 2048 || strings.ContainsAny(token, " \t\r\n\x00") {
		return "", errors.New("enter a relay token (at least 8 characters, no spaces)")
	}
	return token, nil
}

// SaveRelayToken stores the custom relay token outside workspace.json using
// the same OS-protected mechanism as Cloudflare tunnel tokens.
func SaveRelayToken(dir, token string) error {
	token, err := validRelayToken(token)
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
	f, err := os.CreateTemp(dir, ".relay-token-*")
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
	return os.Rename(f.Name(), filepath.Join(dir, "relay-token"))
}

// LoadRelayToken reads the saved custom relay token from dir.
func LoadRelayToken(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "relay-token"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (16<<10)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 16<<10 {
		return "", errors.New("invalid saved relay token")
	}
	plain, err := unprotectToken(data)
	if err != nil {
		return "", err
	}
	return validRelayToken(string(plain))
}

// RunRelay connects outbound to a self-hosted carrel-relay server and forwards
// incoming HTTP and WebSocket traffic to 127.0.0.1:port.
func RunRelay(ctx context.Context, port int, opts RelayOptions, token string, ready func(string)) error {
	return relay.Connect(ctx, opts.URL, token, port, ready)
}
