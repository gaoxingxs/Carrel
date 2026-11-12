package gitrepo

import (
	"agentdesk/internal/i18n"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// toplevels are the repository roots found, by directory: a directory
// stays in its repository while the app runs.
var toplevels sync.Map

// Toplevel is the root of the repository containing dir.
func Toplevel(ctx context.Context, dir string) (string, error) {
	if top, ok := toplevels.Load(dir); ok {
		return top.(string), nil
	}
	out, err := Run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	top := filepath.Clean(strings.TrimSpace(out))
	toplevels.Store(dir, top)
	return top, nil
}

// Show is a file's text at a commit or tree, by its path from the
// repository's root.
func Show(ctx context.Context, root, rev, path string) (string, error) {
	return Run(ctx, root, "show", "--no-textconv", rev+":"+filepath.ToSlash(path))
}

// Snapshot records the working tree as it is, untracked files included and
// ignored ones left out, as a tree object. It works on a copy of the index,
// so the person's index, branch and files are untouched; the snapshot only
// adds objects that Git's garbage collection removes once unreferenced.
func Snapshot(ctx context.Context, root string) (string, error) {
	gitDir, err := Run(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "agentdesk-index-*")
	if err != nil {
		return "", err
	}
	index := tmp.Name()
	defer os.Remove(index)
	// Starting from the real index reuses its file stat cache: only files
	// changed since Git last looked are read again.
	if src, err := os.Open(filepath.Join(strings.TrimSpace(gitDir), "index")); err == nil {
		_, err = io.Copy(tmp, src)
		src.Close()
		if err != nil {
			tmp.Close()
			return "", err
		}
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err = runEnv(ctx, root, env, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	tree, err := runEnv(ctx, root, env, "write-tree")
	if err != nil {
		return "", err
	}
	tree = strings.TrimSpace(tree)
	if tree == "" {
		return "", errors.New(i18n.T("Git: couldn't record the working tree"))
	}
	return tree, nil
}

// ChangedSince lists what differs between a snapshot and the working tree
// now, and returns the current snapshot for DiffSince.
func ChangedSince(ctx context.Context, root, base string) ([]Change, string, error) {
	now, err := Snapshot(ctx, root)
	if err != nil {
		return nil, "", err
	}
	out, err := Run(ctx, root, "diff", "--name-status", "-z", "-M", "--no-ext-diff", base, now)
	if err != nil {
		return nil, "", err
	}
	return parseNameStatus(out), now, nil
}

// parseNameStatus reads `git diff --name-status -z`: a status, then one path,
// or two for a rename or copy.
func parseNameStatus(text string) []Change {
	var changes []Change
	parts := strings.Split(text, "\x00")
	for i := 0; i+1 < len(parts); i++ {
		status := parts[i]
		if status == "" {
			continue
		}
		ch := Change{Index: status[:1], Worktree: " "}
		if (status[0] == 'R' || status[0] == 'C') && i+2 < len(parts) {
			ch.Original, ch.Path = parts[i+1], parts[i+2]
			i += 2
		} else {
			ch.Path = parts[i+1]
			i++
		}
		changes = append(changes, ch)
	}
	return changes
}

// Repositories are those whose changes a folder shows: the one it is in,
// else those in the folders right under it, by name. Deeper ones are not
// looked for.
func Repositories(ctx context.Context, dir string) []string {
	if _, err := Toplevel(ctx, dir); err == nil {
		return []string{dir}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var repos []string
	for _, e := range entries {
		sub := filepath.Join(dir, e.Name())
		if _, err := os.Lstat(filepath.Join(sub, ".git")); e.IsDir() && err == nil {
			repos = append(repos, sub)
		}
	}
	return repos
}
