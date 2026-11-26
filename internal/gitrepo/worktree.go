package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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

// DirtyWorktreeError names what keeps a worktree from being removed.
// Changed are modified, staged, untracked or conflicted paths, which always
// keep it; Ignored are ignored paths, which only a removal confirmed for
// exactly them deletes.
type DirtyWorktreeError struct{ Changed, Ignored []string }

func (e *DirtyWorktreeError) Error() string {
	if len(e.Changed) > 0 {
		return i18n.Tf("Commit, stash or move these files before removing this worktree: %s", PathList(e.Changed))
	}
	return i18n.Tf("Ignored files would be deleted with this worktree: %s", PathList(e.Ignored))
}

// PathList shows the first few paths, and how many more there are.
func PathList(paths []string) string {
	const most = 5
	if len(paths) <= most {
		return strings.Join(paths, ", ")
	}
	return i18n.Tf("%s and %d more", strings.Join(paths[:most], ", "), len(paths)-most)
}

// worktreeDirt reads porcelain v1 -z status: "!!" entries are ignored, all
// others changed; a rename or copy carries its source as a second entry.
func worktreeDirt(status string) (changed, ignored []string) {
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		code, name := e[:2], e[3:]
		if code == "!!" {
			ignored = append(ignored, name)
			continue
		}
		changed = append(changed, name)
		if code[0] == 'R' || code[0] == 'C' {
			i++
		}
	}
	slices.Sort(ignored)
	return changed, ignored
}

// RemoveWorktree is deliberately conservative: Git rechecks cleanliness,
// and we additionally refuse ignored files that Git would otherwise delete,
// unless deleteIgnored names exactly the ignored paths there now: the ones
// the person was shown. expectedCommon binds the operation to the
// repository inspected by the UI. It returns the branch the worktree had
// checked out.
func RemoveWorktree(ctx context.Context, root, path, expectedCommon string, deleteIgnored []string) (string, error) {
	_, common, err := GitDirs(ctx, root)
	if err != nil {
		return "", err
	}
	if !workspace.SamePath(common, expectedCommon) {
		return "", errors.New(i18n.T("The repository changed; refresh worktrees"))
	}
	trees, err := Worktrees(ctx, root)
	if err != nil {
		return "", err
	}
	index := -1
	for i, w := range trees {
		if workspace.SamePath(w.Path, path) {
			index = i
			break
		}
	}
	if index != 0 && folderGone(path) && (index < 0 || trees[index].Prunable) {
		return "", ErrWorktreeGone
	}
	if index <= 0 {
		return "", errors.New(i18n.T("This is not a removable linked worktree"))
	}
	if trees[index].Locked || trees[index].Prunable {
		return "", errors.New(i18n.T("The worktree is locked or missing"))
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !workspace.SamePath(actual, path) {
		return "", errors.New(i18n.T("The worktree path changed; refresh worktrees"))
	}
	_, targetCommon, err := GitDirs(ctx, path)
	if err != nil {
		return "", err
	}
	if !workspace.SamePath(targetCommon, common) {
		return "", errors.New(i18n.T("The worktree belongs to another repository"))
	}
	// These index flags can hide edits from both status and worktree remove.
	flags, err := runTimed(ctx, time.Minute, path, nil, "ls-files", "-v", "-z")
	if err != nil {
		return "", err
	}
	for _, entry := range strings.Split(flags, "\x00") {
		if len(entry) > 0 && (entry[0] == 'S' || entry[0] >= 'a' && entry[0] <= 'z') {
			return "", errors.New(i18n.T("Clear skip-worktree and assume-unchanged flags before removing this worktree"))
		}
	}
	status, err := runTimed(ctx, time.Minute, path, nil, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
	if err != nil {
		return "", err
	}
	changed, ignored := worktreeDirt(status)
	confirmed := slices.Sorted(slices.Values(deleteIgnored))
	if len(changed) > 0 || len(ignored) > 0 && !slices.Equal(ignored, confirmed) {
		return "", &DirtyWorktreeError{Changed: changed, Ignored: ignored}
	}
	if trees[index].Detached {
		// A detached checkout is disposable when a branch (local or remote)
		// or tag already retains its history. Other worktree HEADs and reflogs
		// are temporary too, so they must not count as preserved history.
		unretained, err := Run(ctx, path, "rev-list", "--max-count=1", "HEAD", "--not", "--branches", "--tags", "--remotes", "--")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(unretained) != "" {
			return "", errors.New(i18n.T("This detached worktree has commits not saved on any branch or tag. Create a branch or tag before removing it"))
		}
	}
	if _, err = runTimed(ctx, time.Minute, root, nil, "worktree", "remove", "--", path); err != nil {
		return "", err
	}
	return trees[index].Branch, nil
}

// ErrWorktreeGone: the worktree's folder is gone, and Git lists it no
// more or only as prunable, as when another tool removed it. Nothing is
// left of it but Git's record, which PruneWorktrees drops.
var ErrWorktreeGone = errors.New("worktree gone")

func folderGone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

// PruneWorktrees drops Git's records of worktrees whose folders are gone.
func PruneWorktrees(ctx context.Context, root string) error {
	_, err := runTimed(ctx, time.Minute, root, nil, "worktree", "prune")
	return err
}

// UnmergedCommits counts the commits of a local branch that the HEAD of the
// checkout at root does not have, and names that HEAD: 0 means deleting the
// branch loses nothing it holds. It is a warning, not a guard.
func UnmergedCommits(ctx context.Context, root, branch string) (n int, into string, err error) {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return 0, "", errors.New(i18n.T("Enter a valid branch name"))
	}
	into = "HEAD"
	if out, err := Run(ctx, root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
		into = strings.TrimSpace(out)
	}
	out, err := Run(ctx, root, "rev-list", "--count", "HEAD..refs/heads/"+branch, "--")
	if err != nil {
		return 0, into, err
	}
	n, err = strconv.Atoi(strings.TrimSpace(out))
	return n, into, err
}

// DeleteBranch deletes a local branch, merged or not; Git still refuses one
// checked out in any worktree. Git's note names the commit it was at, which
// gets it back.
func DeleteBranch(ctx context.Context, root, branch string) (string, error) {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return "", errors.New(i18n.T("Enter a valid branch name"))
	}
	out, err := runTimed(ctx, time.Minute, root, nil, "-c", "core.hooksPath=", "branch", "-D", "--", branch)
	return strings.TrimSpace(out), err
}

// Branches lists a repository's local branches, then its remote ones, each
// most recently committed first.
func Branches(ctx context.Context, root string) (local, remote []string, err error) {
	out, err := Run(ctx, root, "for-each-ref", "--sort=-committerdate", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, nil, err
	}
	for _, ref := range strings.Split(out, "\n") {
		ref = strings.TrimSpace(ref)
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			local = append(local, strings.TrimPrefix(ref, "refs/heads/"))
		case strings.HasPrefix(ref, "refs/remotes/") && !strings.HasSuffix(ref, "/HEAD"):
			remote = append(remote, strings.TrimPrefix(ref, "refs/remotes/"))
		}
	}
	return local, remote, nil
}
