package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

// Device is a phone or browser paired with Carrel: its own static key,
// which it proves on every connection.
type Device struct {
	ID    string `json:"id"`
	Key   []byte `json:"key"`
	Label string `json:"label"`
	// Role is "" for a device that answers agents, RoleWatch for one that
	// only watches them.
	Role string `json:"role,omitempty"`
	// Push is where its push alerts go, when it asked for them.
	Push         *PushSub  `json:"push,omitempty"`
	PushRevision uint64    `json:"pushRevision,omitempty"`
	Added        time.Time `json:"added"`
	Seen         time.Time `json:"seen"`
}

// deviceID names a key for the list: short, and the same for the same key.
func deviceID(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:6])
}

// cleanLabel keeps what a device calls itself printable and short.
func cleanLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// The files live in the data folder's "phone" folder, apart from
// workspace.json: the key is a secret, and the devices hold who gets in.
const (
	keyFile     = "key.json"
	devicesFile = "devices.json"
)

type keyRecord struct {
	Private string `json:"private"`
}

// loadKey reads Carrel's static key, making one the first time.
func loadKey(dir string) (noise.DHKey, error) {
	path := filepath.Join(dir, keyFile)
	data, err := os.ReadFile(path)
	if err == nil {
		var r keyRecord
		if err = json.Unmarshal(data, &r); err == nil {
			var priv []byte
			if priv, err = base64.RawURLEncoding.DecodeString(r.Private); err == nil && len(priv) == 32 {
				pub, err := curve25519.X25519(priv, curve25519.Basepoint)
				if err != nil {
					return noise.DHKey{}, err
				}
				return noise.DHKey{Private: priv, Public: pub}, nil
			}
		}
		return noise.DHKey{}, errors.New("phone access: the key file is damaged: " + path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return noise.DHKey{}, err
	}
	key, err := noise.DH25519.GenerateKeypair(rand.Reader)
	if err != nil {
		return noise.DHKey{}, err
	}
	data, _ = json.Marshal(keyRecord{Private: base64.RawURLEncoding.EncodeToString(key.Private)})
	if err := writeFile(path, data); err != nil {
		return noise.DHKey{}, err
	}
	return key, nil
}

func loadDevices(dir string) ([]Device, error) {
	data, err := os.ReadFile(filepath.Join(dir, devicesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Device
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func saveDevices(dir string, list []Device) error {
	if list == nil {
		list = []Device{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, devicesFile), data)
}

// writeFile replaces path whole, readable by its owner only.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".carrel-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, 0o600)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}
