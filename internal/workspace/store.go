package workspace

import (
	"bytes"
	"carrel/internal/i18n"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Store struct {
	Dir string
	// Anchor is the launcher's data location file, independent of Dir after relocation.
	Anchor string
	// Warning says why the saved workspace could not be used.
	Warning string
	mu      sync.Mutex
}

func OpenStore(dir string) (*Store, State, error) {
	s := &Store{Dir: dir}
	state := DefaultState()
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0700); err != nil {
		return s, state, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, state, nil
	}
	if err != nil {
		return s, state, err
	}
	reason := ""
	if err = json.Unmarshal(b, &state); err != nil {
		reason = i18n.T("The workspace data is damaged")
	} else if state.Version != 1 {
		reason = i18n.Tf("Workspace data version %d is not supported", state.Version)
	}
	if reason != "" {
		// Keep the file for recovery and open an empty workspace.
		backup := filepath.Join(dir, "workspace.json."+time.Now().Format("20060102-150405")+".bad")
		if err = os.Rename(filepath.Join(dir, "workspace.json"), backup); err != nil {
			return s, DefaultState(), fmt.Errorf(i18n.T("%s, and couldn't be set aside: %w"), reason, err)
		}
		s.Warning = i18n.Tf("%s; set aside as %s", reason, filepath.Base(backup))
		return s, DefaultState(), nil
	}
	state.SidebarWidth = max(200, min(state.SidebarWidth, 440))
	state.CenterPercent = max(45, min(state.CenterPercent, 82))
	state.FontSize = max(10, min(state.FontSize, 24))
	if state.UIFontSize == 0 {
		state.UIFontSize = 14
	}
	state.UIFontSize = max(12, min(state.UIFontSize, 16))
	return s, state, nil
}

func (s *Store) Save(state State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.Dir, "workspace.json"), b)
}

var safeID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (s *Store) SaveHistory(id string, data []byte) error {
	if !safeID.MatchString(id) {
		return errors.New(i18n.T("Invalid session ID"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return atomicWrite(filepath.Join(s.Dir, "history", id+".vt"), data)
}

func (s *Store) History(id string) ([]byte, error) {
	if !safeID.MatchString(id) {
		return nil, errors.New(i18n.T("Invalid session ID"))
	}
	f, err := os.Open(filepath.Join(s.Dir, "history", id+".vt"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > 32<<20 {
		return nil, errors.New(i18n.T("The history snapshot is over 32 MB"))
	}
	return os.ReadFile(f.Name())
}

func (s *Store) DeleteHistory(id string) error {
	if !safeID.MatchString(id) {
		return errors.New(i18n.T("Invalid session ID"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.Dir, "history", id+".vt")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Sweep deletes snapshots of sessions not in keep and temporary files, all
// older than before, and the process markers earlier versions kept.
func (s *Store) Sweep(keep map[string]bool, before time.Time) error {
	_ = os.RemoveAll(filepath.Join(s.Dir, "runtime"))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, dir := range []string{filepath.Join(s.Dir, "history"), s.Dir} {
		items, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, item := range items {
			name := item.Name()
			id, snapshot := strings.CutSuffix(name, ".vt")
			stale := (snapshot && dir != s.Dir && !keep[id]) || strings.HasPrefix(name, ".carrel-") || strings.HasPrefix(name, ".agentdesk-")
			if !stale || item.IsDir() {
				continue
			}
			if info, err := item.Info(); err == nil && info.ModTime().Before(before) {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
	return nil
}

func atomicWrite(path string, data []byte) error {
	return atomicWriteFrom(path, bytes.NewReader(data))
}

func atomicWriteFrom(path string, data io.WriterTo) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".carrel-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0600); err == nil {
		_, err = data.WriteTo(f)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}
