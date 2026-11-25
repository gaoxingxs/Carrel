package main

import (
	"bytes"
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
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is out of date (%v): run go run ./tools/icon -syso", name, err)
		}
	}
}
