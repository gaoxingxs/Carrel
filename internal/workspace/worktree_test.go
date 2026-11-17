package workspace

import (
	"path/filepath"
	"testing"
)

func TestWorktreeMappingAndPersistence(t *testing.T) {
	root := filepath.Join(t.TempDir(), "main")
	path := filepath.Join(filepath.Dir(root), "linked")
	p := Project{ID: ID(), Root: root, Extra: []string{filepath.Join(root, "pkg"), root + "-other"}, Worktree: path}
	w := Worktree{ProjectID: p.ID, Source: root, Path: path, Managed: true, ManagedParent: filepath.Dir(path), Branch: "feat/work"}
	view := InWorktree(p, w)
	if view.Root != path || view.Extra[0] != filepath.Join(path, "pkg") || view.Extra[1] != p.Extra[1] || p.Extra[0] != filepath.Join(root, "pkg") {
		t.Fatalf("mapping: %+v original: %+v", view, p)
	}
	if Within(root, root+"-other") || !Within(root, filepath.Join(root, "child")) || Within("", root) {
		t.Fatal("path boundary")
	}
	store, state, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state.Projects = []Project{p}
	state.Worktrees = []Worktree{w}
	if err = store.Save(state); err != nil {
		t.Fatal(err)
	}
	_, saved, err := OpenStore(store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Projects[0].Worktree != path || !saved.Worktrees[0].Managed || saved.Worktrees[0].ManagedParent != w.ManagedParent || saved.WorktreeFor(p.ID, filepath.Join(path, "missing")) != path || saved.WorktreeFor(p.ID, path+"-other") != "" {
		t.Fatalf("persistence: %+v", saved)
	}
}
