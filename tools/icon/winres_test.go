package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Windows resources are exact, including their version and manifest. Icon
// rendering has a separate ARM64 golden: vector edge coverage differs across
// architectures, so a universal pixel tolerance would hide real icon changes.
func TestResourcesAreCurrent(t *testing.T) {
	root := filepath.Join("..", "..")
	c, err := readConfig(filepath.Join(root, "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.ReadFile(filepath.Join(root, "carrel_windows_amd64.syso"))
	if err != nil {
		t.Fatal(err)
	}
	var images [][]byte
	for i, size := range iconSizes {
		data := iconResource(t, canonical, uint32(i+1))
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("invalid %dpx icon", size)
		}
		images = append(images, data)
	}
	for name, arch := range sysoArchs {
		path := filepath.Join(root, "carrel_windows_"+name+".syso")
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, syso(c, images, arch.machine, arch.relocation)) {
			t.Errorf("%s resources are out of date: run go run ./tools/icon -syso", path)
		}
	}
	rendered, err := sysoFiles(root, "fold")
	if err != nil {
		t.Fatal(err)
	}
	for i, size := range iconSizes {
		want := images[i]
		if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
			want, err = os.ReadFile(filepath.Join("testdata", "darwin-arm64", fmt.Sprintf("fold-%d.png", size)))
			if err != nil {
				t.Fatal(err)
			}
		}
		got := iconResource(t, rendered["carrel_windows_amd64.syso"], uint32(i+1))
		if !bytes.Equal(got, want) {
			dir := filepath.Join(root, "artifacts", "icons")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("fold-%d-rendered.png", size)), got, 0600); err != nil {
				t.Fatal(err)
			}
			t.Errorf("%dpx icon differs from the %s/%s reference; see tools/icon/testdata/README.md", size, runtime.GOOS, runtime.GOARCH)
		}
	}
}

func iconResource(t *testing.T, data []byte, id uint32) []byte {
	t.Helper()
	f, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		t.Fatal("missing resource section")
	}
	raw, err := s.Data()
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	at := uint32(0)
	for _, key := range []uint32{3, id, langEnUS} {
		if uint64(at)+16 > uint64(len(raw)) {
			t.Fatal("invalid resource directory")
		}
		n := int(le.Uint16(raw[at+12:])) + int(le.Uint16(raw[at+14:]))
		found := false
		for i := 0; i < n; i++ {
			entry := int(at) + 16 + 8*i
			if entry+8 > len(raw) {
				t.Fatal("invalid resource entry")
			}
			if le.Uint32(raw[entry:]) == key {
				at = le.Uint32(raw[entry+4:]) & 0x7fffffff
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing resource key %d", key)
		}
	}
	if uint64(at)+16 > uint64(len(raw)) {
		t.Fatal("invalid resource data entry")
	}
	start, size := le.Uint32(raw[at:]), le.Uint32(raw[at+4:])
	if uint64(start)+uint64(size) > uint64(len(raw)) {
		t.Fatal("invalid resource data")
	}
	return raw[start : start+size]
}
