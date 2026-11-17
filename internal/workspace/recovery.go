package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Draft holds an immutable editor snapshot. Recovery never writes its Path.
type Draft struct {
	Path string
	Text io.WriterTo
}

type recoveryFile struct {
	Original string `json:"original"`
	Backup   string `json:"backup"`
}

// SaveRecovery writes readable copies in a separate batch, with a manifest
// mapping them to their original files. Older copies are never overwritten.
// It streams snapshots to disk, so shutting down need not copy large buffers.
func (s *Store) SaveRecovery(drafts []Draft) (string, error) {
	if len(drafts) == 0 {
		return "", nil
	}
	root := filepath.Join(s.Dir, "recovery")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return "", err
	}
	files := make([]recoveryFile, len(drafts))
	for i, d := range drafts {
		files[i] = recoveryFile{Original: d.Path, Backup: fmt.Sprintf("%04d-%s", i+1, filepath.Base(d.Path))}
	}
	// Write the index first: even if the OS stops us mid-batch, the files
	// already copied can be matched to their originals.
	b, err := json.MarshalIndent(files, "", "  ")
	if err == nil {
		err = atomicWrite(filepath.Join(dir, "index.json"), b)
	}
	if err != nil {
		return dir, err
	}
	var failures []error
	for i, d := range drafts {
		if err := atomicWriteFrom(filepath.Join(dir, files[i].Backup), d.Text); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", d.Path, err))
		}
	}
	return dir, errors.Join(failures...)
}

// RecoveryDir returns the folder of retained recovery batches, if any.
func (s *Store) RecoveryDir() (string, error) {
	root := filepath.Join(s.Dir, "recovery")
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return root, nil
		}
	}
	return "", nil
}
