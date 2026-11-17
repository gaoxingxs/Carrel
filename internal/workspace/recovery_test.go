package workspace

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryKeepsOriginalsAndSameNamedDrafts(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	paths := []string{filepath.Join(t.TempDir(), "notes.md"), filepath.Join(t.TempDir(), "notes.md")}
	var drafts []Draft
	for i, path := range paths {
		if err := os.WriteFile(path, []byte("external edit"), 0600); err != nil {
			t.Fatal(err)
		}
		drafts = append(drafts, Draft{Path: path, Text: strings.NewReader(strings.Repeat("draft\r\n", i+1))})
	}
	dir, err := s.SaveRecovery(drafts)
	if err != nil {
		t.Fatal(err)
	}
	var files []recoveryFile
	b, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil || json.Unmarshal(b, &files) != nil || len(files) != 2 {
		t.Fatalf("index: %s %v", b, err)
	}
	for i, f := range files {
		if f.Original != paths[i] {
			t.Fatal("original path lost", f)
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Backup))
		if err != nil || string(b) != strings.Repeat("draft\r\n", i+1) {
			t.Fatalf("copy: %q %v", b, err)
		}
		if b, err := os.ReadFile(f.Original); err != nil || string(b) != "external edit" {
			t.Fatalf("original overwritten: %q %v", b, err)
		}
	}
	if root, err := s.RecoveryDir(); err != nil || root != filepath.Dir(dir) {
		t.Fatalf("recovery location: %q %v", root, err)
	}
	// A later shutdown must not replace an earlier recovery batch.
	other, err := s.SaveRecovery([]Draft{{Path: paths[0], Text: strings.NewReader("later")}})
	if err != nil || other == dir {
		t.Fatalf("later batch: %q %v", other, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, files[0].Backup)); string(b) != "draft\r\n" {
		t.Fatalf("old copy changed: %q", b)
	}
}

type brokenDraft struct{}

func (brokenDraft) WriteTo(w io.Writer) (int64, error) {
	n, _ := w.Write([]byte("partial"))
	return int64(n), errors.New("write failed")
}

func TestRecoveryContinuesAfterOneCopyFails(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	dir, err := s.SaveRecovery([]Draft{{Path: "bad.txt", Text: brokenDraft{}}, {Path: "good.txt", Text: strings.NewReader("kept")}})
	if err == nil {
		t.Fatal("copy failure hidden")
	}
	if _, err := os.Stat(filepath.Join(dir, "0001-bad.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial copy published", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "0002-good.txt")); err != nil || string(b) != "kept" {
		t.Fatalf("later copy lost: %q %v", b, err)
	}
	if dir, err := s.SaveRecovery(nil); dir != "" || err != nil {
		t.Fatal("empty backup", dir, err)
	}
}
