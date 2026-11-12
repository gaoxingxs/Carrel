package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Project struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Root  string   `json:"root"`
	Extra []string `json:"extra,omitempty"`
}

func (p Project) Roots() []string { return append([]string{p.Root}, p.Extra...) }

type Session struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"projectId"`
	Name       string    `json:"name"`
	Agent      string    `json:"agent"`
	Command    []string  `json:"command,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	Cols       int       `json:"cols,omitempty"`
	Rows       int       `json:"rows,omitempty"`
	ExternalID string    `json:"externalId,omitempty"`
	Cwd        string    `json:"cwd,omitempty"`
	SourcePath string    `json:"sourcePath,omitempty"`
	Origin     string    `json:"origin,omitempty"`
	CustomName bool      `json:"customName,omitempty"`
	// Baseline is a snapshot of the repository at BaselineRoot taken when
	// the agent last started, so its own changes can be reviewed apart from
	// the person's.
	Baseline     string `json:"baseline,omitempty"`
	BaselineRoot string `json:"baselineRoot,omitempty"`
}

type State struct {
	Version       int       `json:"version"`
	Projects      []Project `json:"projects"`
	Sessions      []Session `json:"sessions"`
	ActiveProject string    `json:"activeProject,omitempty"`
	ActiveSession string    `json:"activeSession,omitempty"`
	SidebarWidth  float32   `json:"sidebarWidth"`
	CenterPercent float32   `json:"centerPercent"`
	FontSize      float32   `json:"fontSize"`
	// Theme is "dark", "light", or "" to follow the system.
	Theme string `json:"theme,omitempty"`
	// Shell is the program new terminals run; empty is the system's shell.
	Shell []string `json:"shell,omitempty"`
	// Quiet turns off desktop notifications for agents.
	Quiet bool `json:"quiet,omitempty"`
	// LastAgent is the agent last started from the dialog, offered first.
	LastAgent string `json:"lastAgent,omitempty"`
	// UIFont and TerminalFont are the font families chosen for the
	// interface and for terminals and code; empty is the platform's.
	UIFont       string `json:"uiFont,omitempty"`
	TerminalFont string `json:"terminalFont,omitempty"`
}

func DefaultState() State {
	return State{Version: 1, SidebarWidth: 252, CenterPercent: 70, FontSize: 14}
}

func ID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func NormalizeProject(p Project) (Project, error) {
	root, err := directory(p.Root)
	if err != nil {
		return p, fmt.Errorf("主目录: %w", err)
	}
	p.Root = root
	if strings.TrimSpace(p.Name) == "" {
		p.Name = filepath.Base(root)
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == "" {
		p.ID = ID()
	}
	seen := map[string]bool{pathKey(root): true}
	extra := []string{}
	for _, path := range p.Extra {
		if strings.TrimSpace(path) == "" {
			continue
		}
		dir, err := directory(path)
		if err != nil {
			return p, fmt.Errorf("附加目录: %w", err)
		}
		if !seen[pathKey(dir)] {
			extra = append(extra, dir)
			seen[pathKey(dir)] = true
		}
	}
	p.Extra = extra
	return p, nil
}

func directory(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("请选择目录")
	}
	path, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("路径不是文件夹")
	}
	return filepath.Clean(path), nil
}

// pathKey folds case where the usual file system ignores it: Windows, and
// macOS's default APFS.
func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

// SamePath reports whether two paths name the same location as written.
func SamePath(a, b string) bool { return pathKey(a) == pathKey(b) }

// canonical resolves symlinks and, on Windows, 8.3 short names.
func canonical(path string) string {
	if c, err := filepath.EvalSymlinks(path); err == nil {
		return c
	}
	return filepath.Clean(path)
}

// Resolve confines reads to configured roots, including symlink resolution.
func Resolve(p Project, root, relative string) (string, error) {
	base := canonical(root)
	allowed := false
	for _, r := range p.Roots() {
		if SamePath(r, root) || SamePath(canonical(r), base) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", errors.New("目录不属于此项目")
	}
	if filepath.IsAbs(relative) {
		return "", errors.New("需要相对路径")
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, relative))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("路径超出项目目录")
	}
	return full, nil
}

func (s *State) Project(id string) *Project {
	for i := range s.Projects {
		if s.Projects[i].ID == id {
			return &s.Projects[i]
		}
	}
	return nil
}

func (s *State) Session(id string) *Session {
	for i := range s.Sessions {
		if s.Sessions[i].ID == id {
			return &s.Sessions[i]
		}
	}
	return nil
}

func (s *State) ProjectSessions(id string) []Session {
	items := []Session{}
	for _, session := range s.Sessions {
		if session.ProjectID == id {
			items = append(items, session)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Updated.After(items[j].Updated) })
	return items
}
