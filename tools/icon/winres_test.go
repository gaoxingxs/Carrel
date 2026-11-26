package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The resources beside main.go are those mygo.json and the icon make now:
// a new version or icon needs go run ./tools/icon -syso.
func TestResourcesAreCurrent(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := sysoFiles(root, "fold")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(got, want) {
			continue
		}
		// ARM64 and amd64 raster math can round a color channel differently.
		// Compare decoded pixels, then reconstruct all non-image resources
		// byte for byte so version, manifest, dimensions and relocations stay exact.
		var images [][]byte
		for i, size := range iconSizes {
			actual := iconResource(t, got, uint32(i+1))
			expected := iconResource(t, want, uint32(i+1))
			images = append(images, actual)
			a, err := png.Decode(bytes.NewReader(actual))
			if err != nil {
				t.Fatal(err)
			}
			b, err := png.Decode(bytes.NewReader(expected))
			if err != nil || a.Bounds() != b.Bounds() || a.Bounds().Dx() != size || a.Bounds().Dy() != size {
				t.Fatalf("%s: invalid %dpx icon: %v", name, size, err)
			}
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					ar, ag, ab, aa := a.At(x, y).RGBA()
					br, bg, bb, ba := b.At(x, y).RGBA()
					for c, pair := range [][2]uint32{{ar, br}, {ag, bg}, {ab, bb}, {aa, ba}} {
						if d := int(pair[0]) - int(pair[1]); d < -2*257 || d > 2*257 {
							t.Fatalf("%s: %dpx icon at %d,%d channel %d differs by %d: regenerate resources", name, size, x, y, c, d)
						}
					}
				}
			}
		}
		c, err := readConfig(filepath.Join(root, "mygo.json"))
		if err != nil {
			t.Fatal(err)
		}
		arch := sysoArchs["amd64"]
		if name == "carrel_windows_arm64.syso" {
			arch = sysoArchs["arm64"]
		}
		if !bytes.Equal(got, syso(c, images, arch.machine, arch.relocation)) {
			t.Errorf("%s metadata is out of date: run go run ./tools/icon -syso", name)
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
