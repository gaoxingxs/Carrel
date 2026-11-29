package datadir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"carrel/internal/gitrepo"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
)

const transferFile = ".carrel-transfer.json"

var errRecovery = errors.New("data migration recovery required")

type treeMove struct {
	Before workspace.Worktree `json:"before"`
	After  string             `json:"after"`
}

type receipt struct {
	ID     string     `json:"id"`
	Source string     `json:"source"`
	Trees  []treeMove `json:"trees,omitempty"`
}

// Copy to a staging directory on the destination volume, then publish once.
// No source file is deleted. A durable receipt lets a restarted process finish
// Git repair, or restore every original registration before opening the app.
func transfer(ctx context.Context, anchor string, l Location) (err error) {
	c := l.Pending
	defer func() {
		if err != nil && c.RepairStarted {
			err = fmt.Errorf("%w: %v", errRecovery, err)
		}
	}()
	actual, err := filepath.EvalSymlinks(c.Target)
	if err != nil {
		return err
	}
	if !workspace.SamePath(actual, c.Target) || workspace.Within(l.Current, c.Target) || workspace.Within(c.Target, l.Current) {
		return errors.New(i18n.T("Invalid data directory"))
	}
	r := receipt{}
	b, err := os.ReadFile(filepath.Join(c.Target, transferFile))
	if err == nil {
		if err = json.Unmarshal(b, &r); err != nil {
			return err
		}
		if r.ID != c.ID || !workspace.SamePath(r.Source, l.Current) {
			return errors.New(i18n.T("Choose an empty folder to migrate data"))
		}
	} else {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err = validateTarget(l.Current, c.Target, c.Mode); err != nil {
			return err
		}
		r, err = prepareTransfer(ctx, l)
		if err != nil {
			return err
		}
	}
	rollback := func(cause error) error {
		var failures []error
		for _, m := range r.Trees {
			oldGit := filepath.Join(m.Before.Path, ".git")
			backup := oldGit + ".carrel-backup-" + c.ID
			if _, e := os.Lstat(backup); e == nil {
				if _, e = os.Lstat(oldGit); !errors.Is(e, os.ErrNotExist) {
					failures = append(failures, fmt.Errorf("restore %s: %v", oldGit, e))
					continue
				}
				if e = os.Rename(backup, oldGit); e != nil {
					failures = append(failures, e)
					continue
				}
			}
			if _, e := gitrepo.Run(context.Background(), m.Before.Source, "worktree", "repair", "--", m.Before.Path); e != nil {
				failures = append(failures, e)
			}
		}
		if len(failures) > 0 {
			return fmt.Errorf("%w: %v; %v", errRecovery, cause, errors.Join(failures...))
		}
		c.RepairStarted = false
		return cause
	}
	if len(r.Trees) > 0 && !c.RepairStarted {
		c.RepairStarted = true
		if err = writeJSON(filepath.Join(anchor, locationFile), l); err != nil {
			return err
		}
	}
	for _, m := range r.Trees {
		actual, e := filepath.EvalSymlinks(m.After)
		if e != nil {
			return rollback(e)
		}
		if !workspace.Within(filepath.Join(c.Target, "worktrees"), actual) || !workspace.SamePath(actual, m.After) {
			return rollback(errors.New(i18n.T("The worktree path changed; refresh worktrees")))
		}
		if _, err = gitrepo.Run(ctx, m.Before.Source, "worktree", "repair", "--", m.After); err != nil {
			return rollback(err)
		}
		_, common, e := gitrepo.GitDirs(ctx, m.After)
		if e != nil {
			return rollback(e)
		}
		if !workspace.SamePath(common, m.Before.Common) {
			return rollback(errors.New(i18n.T("The worktree belongs to another repository")))
		}
	}
	for _, m := range r.Trees {
		oldGit := filepath.Join(m.Before.Path, ".git")
		backup := oldGit + ".carrel-backup-" + c.ID
		if _, e := os.Lstat(backup); errors.Is(e, os.ErrNotExist) {
			if err = os.Rename(oldGit, backup); err != nil {
				return rollback(err)
			}
		} else if e != nil {
			return rollback(e)
		}
	}
	if err = Cancel(anchor, c.Target); err != nil {
		return rollback(err)
	}
	return nil
}

func prepareTransfer(ctx context.Context, l Location) (receipt, error) {
	c := l.Pending
	r := receipt{ID: c.ID, Source: l.Current}
	b, err := os.ReadFile(filepath.Join(l.Current, "workspace.json"))
	if err != nil {
		return r, err
	}
	var state workspace.State
	if err = json.Unmarshal(b, &state); err != nil {
		return r, err
	}
	if state.Version != 1 {
		return r, errors.New(i18n.T("The workspace data is damaged"))
	}
	if state.CoreKey == "" {
		state.CoreKey = workspace.StoreKey(l.Current)
	}
	for _, p := range state.Projects {
		for _, root := range p.Roots() {
			if workspace.Within(root, c.Target) {
				return r, errors.New(i18n.T("Choose a data directory outside project folders"))
			}
		}
	}
	if c.Mode == MoveWorktrees {
		for _, w := range state.Worktrees {
			if !w.Managed || w.Missing {
				continue
			}
			if err = validateTree(ctx, w); err != nil {
				return r, err
			}
			after := filepath.Join(c.Target, "worktrees", workspace.StoreKey(w.Source), filepath.Base(w.Path))
			if workspace.Within(w.Path, after) || workspace.Within(after, w.Path) {
				return r, errors.New(i18n.T("Choose a data directory outside project folders"))
			}
			r.Trees = append(r.Trees, treeMove{w, after})
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(c.Target), ".carrel-transfer-*")
	if err != nil {
		return r, err
	}
	// Incomplete staging data is retained on failure for manual recovery.
	buffer := make([]byte, 128<<10)
	for _, name := range []string{"workspace.json", "history", "recovery", "window-state.json", "agent-catalog.json", "usage", "phone", "connections", ".adopted"} {
		src := filepath.Join(l.Current, name)
		if _, e := os.Lstat(src); errors.Is(e, os.ErrNotExist) {
			continue
		}
		if err = copyEntry(ctx, src, filepath.Join(stage, name), false, buffer); err != nil {
			return r, err
		}
	}
	for _, m := range r.Trees {
		rel, _ := filepath.Rel(c.Target, m.After)
		if err = copyEntry(ctx, m.Before.Path, filepath.Join(stage, rel), true, buffer); err != nil {
			return r, err
		}
	}
	remapState(&state, r.Trees)
	if err = writeJSON(filepath.Join(stage, "workspace.json"), state); err != nil {
		return r, err
	}
	if err = writeJSON(filepath.Join(stage, transferFile), r); err != nil {
		return r, err
	}
	// Recheck for a concurrently populated target; Remove only accepts an empty directory.
	if err = os.Remove(c.Target); err != nil {
		return r, err
	}
	if err = os.Rename(stage, c.Target); err != nil {
		return r, err
	}
	return r, nil
}

func validateTree(ctx context.Context, w workspace.Worktree) error {
	parent := w.ManagedParent
	if parent == "" {
		parent = filepath.Join(filepath.Dir(w.Source), ".carrel-worktrees", workspace.StoreKey(w.Source))
	}
	if !w.Managed || !workspace.SamePath(filepath.Dir(w.Path), parent) || !allocatedID.MatchString(filepath.Base(w.Path)) {
		return errors.New(i18n.T("The worktree path changed; refresh worktrees"))
	}
	actual, err := filepath.EvalSymlinks(w.Path)
	if err != nil {
		return err
	}
	if !workspace.SamePath(actual, w.Path) {
		return errors.New(i18n.T("The worktree path changed; refresh worktrees"))
	}
	info, err := os.Lstat(filepath.Join(w.Path, ".git"))
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New(i18n.T("This is not a removable linked worktree"))
	}
	_, common, err := gitrepo.GitDirs(ctx, w.Path)
	if err != nil {
		return err
	}
	if !workspace.SamePath(common, w.Common) {
		return errors.New(i18n.T("The worktree belongs to another repository"))
	}
	trees, err := gitrepo.Worktrees(ctx, w.Source)
	if err != nil {
		return err
	}
	found := false
	for i, tree := range trees {
		if workspace.SamePath(tree.Path, w.Path) && i > 0 && !tree.Locked && !tree.Prunable {
			found = true
		}
	}
	if !found {
		return errors.New(i18n.T("The worktree is locked or missing"))
	}
	index, err := gitrepo.Run(ctx, w.Path, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(index, "\x00") {
		if strings.HasPrefix(entry, "160000 ") {
			return errors.New(i18n.T("Keep worktrees with submodules in their current location"))
		}
	}
	return nil
}

var allocatedID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func remapState(s *workspace.State, moves []treeMove) {
	remap := func(path string) string {
		for _, m := range moves {
			if workspace.Within(m.Before.Path, path) {
				rel, _ := filepath.Rel(m.Before.Path, path)
				return filepath.Join(m.After, rel)
			}
		}
		return path
	}
	for i := range s.Projects {
		p := &s.Projects[i]
		p.Root, p.Worktree = remap(p.Root), remap(p.Worktree)
		for j := range p.Extra {
			p.Extra[j] = remap(p.Extra[j])
		}
	}
	for i := range s.Sessions {
		t := &s.Sessions[i]
		t.Cwd, t.BaselineRoot, t.SourcePath = remap(t.Cwd), remap(t.BaselineRoot), remap(t.SourcePath)
	}
	for i := range s.Tasks {
		s.Tasks[i].Worktree = remap(s.Tasks[i].Worktree)
	}
	for i := range s.Worktrees {
		w := &s.Worktrees[i]
		if path := remap(w.Path); path != w.Path {
			w.Path, w.ManagedParent = path, filepath.Dir(path)
		}
	}
}

// Copy one file at a time with a bounded buffer. Preserve checkout symlinks
// without following them; app metadata symlinks are rejected.
func copyEntry(ctx context.Context, src, dst string, links bool, buffer []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if !links {
			return fmt.Errorf("%s: %s", i18n.T("Cannot migrate linked app data"), src)
		}
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(link, dst)
	}
	if info.IsDir() {
		if err = os.MkdirAll(dst, info.Mode().Perm()|0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err = copyEntry(ctx, filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), links, buffer); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: %s", i18n.T("Cannot migrate a special file"), src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(struct{ io.Writer }{out}, contextReader{ctx, in}, buffer)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	after, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !os.SameFile(info, after) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return fmt.Errorf("%s: %s", i18n.T("A file changed during migration"), src)
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
