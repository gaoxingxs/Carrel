package workspace

import (
	"carrel/internal/i18n"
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

// GeneralProjectID is the virtual project ID for conversations started without
// selecting a user project; their working directory lives under Carrel's data directory.
const GeneralProjectID = "__carrel_general__"

type ProjectGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

type Project struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Root     string   `json:"root"`
	Extra    []string `json:"extra,omitempty"`
	Worktree string   `json:"worktree,omitempty"`
	GroupID  string   `json:"groupId,omitempty"`
}

func (p Project) Roots() []string { return append([]string{p.Root}, p.Extra...) }

type Session struct {
	ID         string    `json:"id"`
	ParentID   string    `json:"parentId,omitempty"`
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
	Tasks []Task `json:"tasks,omitempty"`
	// CoreKey follows the workspace when its data directory changes.
	CoreKey       string         `json:"coreKey,omitempty"`
	Worktrees     []Worktree     `json:"worktrees,omitempty"`
	Version       int            `json:"version"`
	ProjectGroups []ProjectGroup `json:"projectGroups,omitempty"`
	Projects      []Project      `json:"projects"`
	Sessions      []Session      `json:"sessions"`
	ActiveProject string         `json:"activeProject,omitempty"`
	ActiveSession string         `json:"activeSession,omitempty"`
	SidebarWidth  float32        `json:"sidebarWidth"`
	CenterPercent float32        `json:"centerPercent"`
	FontSize      float32        `json:"fontSize"`
	// UIFontSize is the interface's text size, a baseline of 12 to 16;
	// the terminal keeps FontSize.
	UIFontSize float32 `json:"uiFontSize,omitempty"`
	// Theme is "dark", "light", or "" to follow the system.
	Theme string `json:"theme,omitempty"`
	// Backdrop controls translucent window vibrancy behind the sidebar and
	// title bar: "" (default soft/Mica), "frosted" (Acrylic), or "off".
	Backdrop string `json:"backdrop,omitempty"`
	// Palette is the theme preset's ID; "" is Carrel's own.
	Palette string `json:"palette,omitempty"`
	// Shell is the program new terminals run; empty is the system's shell.
	Shell []string `json:"shell,omitempty"`
	// Quiet turns off desktop notifications for agents.
	Quiet bool `json:"quiet,omitempty"`
	// LastAgent is the agent last started from the dialog, offered first.
	LastAgent string `json:"lastAgent,omitempty"`
	// CommitMessageAgent is independent of the agent used for conversations.
	CommitMessageAgent string `json:"commitMessageAgent,omitempty"`
	// AgentCommands are the command lines agents start with, by agent, as
	// "codex --yolo"; an agent missing starts as its program alone.
	AgentCommands map[string]string `json:"agentCommands,omitempty"`
	// UIFont and TerminalFont are the font families chosen for the
	// interface and for terminals and code; empty is the platform's.
	UIFont       string `json:"uiFont,omitempty"`
	TerminalFont string `json:"terminalFont,omitempty"`
	// LetterSpacing is the terminal's cell width in percent of the font's
	// advance; 0 is 100.
	LetterSpacing float32 `json:"letterSpacing,omitempty"`
	// Openers are the apps the title bar opens the project in, in order;
	// null is the defaults, and empty none.
	Openers []string `json:"openers"`
	// Tools are the apps added to open the project in, beside those found.
	Tools []Tool `json:"tools,omitempty"`
	// OpenerIcons are the pictures chosen for the apps, by ID: an image,
	// an .ico, or a program whose icon shows.
	OpenerIcons map[string]string `json:"openerIcons,omitempty"`
	// FilePopup opens files over the window rather than in tabs; AutoSave
	// saves edits as typing pauses; WordWrap wraps long lines.
	FilePopup bool `json:"filePopup,omitempty"`
	AutoSave  bool `json:"autoSave,omitempty"`
	WordWrap  bool `json:"wordWrap,omitempty"`
	// MarkdownSource opens Markdown files as their text rather than as
	// they read.
	MarkdownSource bool `json:"markdownSource,omitempty"`
	// ChangesTree lists changed files by folder.
	ChangesTree bool `json:"changesTree,omitempty"`
	// GitRepos are the repositories chosen in the Git panels, by checkout
	// (CheckoutKey), for a project of several.
	GitRepos map[string]string `json:"gitRepos,omitempty"`
	// AddAction is what a project's + button starts: "" a terminal, else
	// the agent of that name.
	AddAction string `json:"addAction,omitempty"`
	// Language is the interface's: "zh", or "" for English.
	Language string `json:"language,omitempty"`
	// Removed are the agent conversations taken off the list, by session
	// ID, with when: one its agent writes to since comes back.
	Removed map[string]time.Time `json:"removed,omitempty"`
	// LocalTerminals keeps terminals in this process though herdr-core is
	// installed.
	LocalTerminals bool `json:"localTerminals,omitempty"`
	// Phone is phone access; its key and devices are kept apart, in the
	// data folder's "phone" folder.
	Phone PhoneAccess `json:"phone,omitzero"`
}

// PhoneAccess is whether phones may reach Carrel, on which port, and the
// address the pairing link names: "" for the first found on this network,
// else a URL or host as typed, a tunnel's included.
type PhoneAccess struct {
	On      bool   `json:"on,omitempty"`
	Port    int    `json:"port,omitempty"`
	Address string `json:"address,omitempty"`
	// Provider selects a managed tunnel; Address retains the manual choice.
	// Temporary public URLs and CLI credentials are never persisted here.
	Provider         string `json:"provider,omitempty"`
	CloudflareMode   string `json:"cloudflareMode,omitempty"`
	CloudflareTunnel string `json:"cloudflareTunnel,omitempty"`
	CloudflareURL    string `json:"cloudflareURL,omitempty"`
	RelayURL         string `json:"relayURL,omitempty"`
	WebShellURL      string `json:"webShellURL,omitempty"`
}

// Tool is an app added to open the project in: Command, from PATH or a
// path, given Args and then the folders, or the main folder alone with One.
type Tool struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	One     bool     `json:"one,omitempty"`
}

// CheckoutKey names a project's checkout: its main one, or the worktree
// at worktree.
func CheckoutKey(projectID, worktree string) string {
	if worktree == "" {
		return projectID
	}
	return projectID + "|" + worktree
}

func DefaultState() State {
	return State{Version: 1, SidebarWidth: 252, CenterPercent: 70, FontSize: 14, UIFontSize: 14}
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
		return p, fmt.Errorf(i18n.T("Main folder: %w"), err)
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
			return p, fmt.Errorf(i18n.T("Extra folder: %w"), err)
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
		return "", errors.New(i18n.T("Choose a folder"))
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
		return "", errors.New(i18n.T("The path is not a folder"))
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
		return "", errors.New(i18n.T("The folder is not in this project"))
	}
	if filepath.IsAbs(relative) {
		return "", errors.New(i18n.T("A relative path is needed"))
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, relative))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New(i18n.T("The path leads outside the project"))
	}
	return full, nil
}

func (s *State) ProjectGroup(id string) *ProjectGroup {
	for i := range s.ProjectGroups {
		if s.ProjectGroups[i].ID == id {
			return &s.ProjectGroups[i]
		}
	}
	return nil
}

func IsGeneralProject(id string) bool {
	return id == GeneralProjectID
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
