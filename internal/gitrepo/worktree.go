package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
)

// Worktree is Git's registered checkout, read without inspecting its files.
type Worktree struct {
	Path, Head, Branch               string
	Bare, Detached, Locked, Prunable bool
	Reason                           string
}

func Worktrees(ctx context.Context, root string) ([]Worktree, error) {
	out, err := Run(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(out), nil
}

func parseWorktrees(out string) []Worktree {
	var trees []Worktree
	var w Worktree
	for _, field := range strings.Split(out, "\x00") {
		if field == "" {
			if w.Path != "" {
				trees = append(trees, w)
				w = Worktree{}
			}
			continue
		}
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "worktree":
			w.Path = filepath.Clean(value)
		case "HEAD":
			w.Head = value
		case "branch":
			w.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "bare":
			w.Bare = true
		case "detached":
			w.Detached = true
		case "locked":
			w.Locked, w.Reason = true, value
		case "prunable":
			w.Prunable, w.Reason = true, value
		}
	}
	if w.Path != "" {
		trees = append(trees, w)
	}
	return trees
}

// GitDirs resolves both per-worktree and shared metadata. Do not infer a
// common directory from the location of .git: linked worktrees use gitfiles.
func GitDirs(ctx context.Context, root string) (local, common string, err error) {
	out, err := Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 2 {
		return "", "", errors.New(i18n.T("Couldn't resolve Git metadata"))
	}
	return filepath.Clean(strings.TrimSuffix(lines[0], "\r")), filepath.Clean(strings.TrimSuffix(lines[1], "\r")), nil
}

// AddWorktree pins the starting commit before starting checkout, so a ref
// moving during creation cannot silently change the requested baseline.
// Failures are never followed by a recursive delete or a forced branch reset.
func AddWorktree(ctx context.Context, root, path, branch, base string, existing bool) (string, error) {
	branch = strings.TrimSpace(branch)
	if branch == "" || strings.HasPrefix(branch, "-") || branch == "HEAD" {
		return "", errors.New(i18n.T("Enter a valid branch name"))
	}
	if _, err := Run(ctx, root, "check-ref-format", "refs/heads/"+branch); err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New(i18n.T("The worktree folder already exists"))
	}
	ref := strings.TrimSpace(base)
	if ref == "" {
		ref = "HEAD"
	}
	if existing {
		ref = "refs/heads/" + branch
	}
	commit, err := Run(ctx, root, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	commit = strings.TrimSpace(commit)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	args := []string{"-c", "core.hooksPath=", "worktree", "add"}
	if existing {
		args = append(args, "--", path, branch)
	} else {
		args = append(args, "-b", branch, "--", path, commit)
	}
	_, err = runTimed(ctx, 10*time.Minute, root, nil, args...)
	if err == nil && existing {
		// Git owns the branch checkout lock. Record the HEAD it actually
		// checked out, even if the branch moved before that lock was taken.
		if head, e := Run(ctx, path, "rev-parse", "HEAD"); e == nil {
			commit = strings.TrimSpace(head)
		}
	}
	return commit, err
}

// RemoveWorktree is deliberately conservative: Git rechecks cleanliness,
// and we additionally refuse ignored files that Git would otherwise delete.
// expectedCommon binds the operation to the repository inspected by the UI.
func RemoveWorktree(ctx context.Context, root, path, expectedCommon string) error {
	return removeWorktree(ctx, root, path, expectedCommon, "")
}

// Removal can succeed even when Git refuses branch deletion (for example,
// unmerged commits). Report that separately so the UI still removes the checkout.
func RemoveWorktreeAndBranch(ctx context.Context, root, path, common, branch string) (removeErr, branchErr error) {
	if branch == "" || strings.HasPrefix(branch, "-") || branch == "HEAD" {
		return errors.New(i18n.T("Enter a valid branch name")), nil
	}
	if _, err := Run(ctx, root, "check-ref-format", "refs/heads/"+branch); err != nil {
		return err, nil
	}
	if err := removeWorktree(ctx, root, path, common, branch); err != nil {
		return err, nil
	}
	// `branch -d` checks a tracking branch against its upstream, so a pushed
	// but unmerged branch would pass. Also require it in the main checkout.
	if _, err := Run(ctx, root, "merge-base", "--is-ancestor", "refs/heads/"+branch, "HEAD"); err != nil {
		into := "HEAD"
		if out, err := Run(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
			into = strings.TrimSpace(out)
		}
		return nil, errors.New(i18n.Tf("not merged into %s", into))
	}
	_, err := Run(ctx, root, "branch", "-d", "--", branch)
	return nil, err
}

func removeWorktree(ctx context.Context, root, path, expectedCommon, expectedBranch string) error {
	_, common, err := GitDirs(ctx, root)
	if err != nil {
		return err
	}
	if !workspace.SamePath(common, expectedCommon) {
		return errors.New(i18n.T("The repository changed; refresh worktrees"))
	}
	trees, err := Worktrees(ctx, root)
	if err != nil {
		return err
	}
	index := -1
	for i, w := range trees {
		if workspace.SamePath(w.Path, path) {
			index = i
			break
		}
	}
	if index <= 0 {
		return errors.New(i18n.T("This is not a removable linked worktree"))
	}
	if trees[index].Locked || trees[index].Prunable {
		return errors.New(i18n.T("The worktree is locked or missing"))
	}
	if trees[index].Detached {
		return errors.New(i18n.T("Attach HEAD to a branch before removing this worktree"))
	}
	if expectedBranch != "" && trees[index].Branch != expectedBranch {
		return errors.New(i18n.T("The worktree branch changed; refresh worktrees"))
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if !workspace.SamePath(actual, path) {
		return errors.New(i18n.T("The worktree path changed; refresh worktrees"))
	}
	_, targetCommon, err := GitDirs(ctx, path)
	if err != nil {
		return err
	}
	if !workspace.SamePath(targetCommon, common) {
		return errors.New(i18n.T("The worktree belongs to another repository"))
	}
	// These index flags can hide edits from both status and worktree remove.
	flags, err := runTimed(ctx, time.Minute, path, nil, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	for _, entry := range strings.Split(flags, "\x00") {
		if len(entry) > 0 && (entry[0] == 'S' || entry[0] >= 'a' && entry[0] <= 'z') {
			return errors.New(i18n.T("Clear skip-worktree and assume-unchanged flags before removing this worktree"))
		}
	}
	status, err := runTimed(ctx, time.Minute, path, nil, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	if err != nil {
		return err
	}
	if status != "" {
		return errors.New(i18n.T("Keep or move changed, untracked and ignored files before removing this worktree"))
	}
	_, err = runTimed(ctx, time.Minute, root, nil, "worktree", "remove", "--", path)
	return err
}
