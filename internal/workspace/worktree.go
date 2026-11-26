package workspace

import (
	"path/filepath"
	"strings"
)

// Worktree is a remembered checkout, not a second project. Missing paths
// remain remembered so resuming a session cannot fall back to the main tree.
type Worktree struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	Source    string `json:"source"`
	Common    string `json:"common"`
	Branch    string `json:"branch,omitempty"`
	// CreatedBranch is the branch Carrel created, independent of the checkout.
	// Empty on legacy/adopted trees: folder ownership is not branch ownership.
	CreatedBranch string `json:"createdBranch,omitempty"`
	Base          string `json:"base,omitempty"`
	Managed       bool   `json:"managed,omitempty"`
	Missing       bool   `json:"missing,omitempty"`
	// ManagedParent is the canonical allocation directory at creation time.
	// Empty identifies worktrees created in the legacy sibling directory.
	ManagedParent string `json:"managedParent,omitempty"`
}

// Within is lexical and performs no disk I/O. Resolve still enforces the
// real filesystem boundary when a file is read or written.
func Within(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	r, p := pathKey(root), pathKey(path)
	if r == p {
		return true
	}
	return strings.HasPrefix(p, strings.TrimRight(r, string(filepath.Separator))+string(filepath.Separator))
}

func (s *State) Worktree(project, path string) *Worktree {
	if path == "" {
		return nil
	}
	for i := range s.Worktrees {
		w := &s.Worktrees[i]
		if w.ProjectID == project && SamePath(w.Path, path) {
			return w
		}
	}
	return nil
}

func (s *State) WorktreeFor(project, cwd string) string {
	best := ""
	for _, w := range s.Worktrees {
		if w.ProjectID == project && len(w.Path) > len(best) && Within(w.Path, cwd) {
			best = w.Path
		}
	}
	return best
}

// InWorktree remaps folders inside the source repository, retaining the
// project's external extra folders as explicitly shared directories.
func InWorktree(p Project, w Worktree) Project {
	p.Root = w.Path
	p.Extra = append([]string(nil), p.Extra...)
	for i, dir := range p.Extra {
		if Within(w.Source, dir) {
			if rel, err := filepath.Rel(w.Source, dir); err == nil {
				p.Extra[i] = filepath.Join(w.Path, rel)
			}
		}
	}
	return p
}
