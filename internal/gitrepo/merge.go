package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
)

// MergePlan pins both checkouts, including their branches and repository.
// Inspection and execution run only on explicit user actions, never per frame.
type MergePlan struct {
	Root, Source, Common, From, Into, SourceHead, TargetHead string
	MergeHead                                                string
	Ahead                                                    int
	Ignored                                                  []string
	Files, SourceDirty, TargetDirty, Conflicts               []string
}

func ReadMergePlan(ctx context.Context, root, source string) (MergePlan, error) {
	p := MergePlan{Root: root, Source: source}
	rootPath, err := filepath.EvalSymlinks(root)
	if err != nil {
		return p, err
	}
	sourcePath, err := filepath.EvalSymlinks(source)
	if err != nil {
		return p, err
	}
	if workspace.SamePath(rootPath, sourcePath) {
		return p, errors.New(i18n.T("Choose a linked task worktree to merge"))
	}
	rootGit, common, err := GitDirs(ctx, root)
	if err != nil {
		return p, err
	}
	p.Common = common
	sourceGit, sourceCommon, err := GitDirs(ctx, source)
	if err != nil {
		return p, err
	}
	if !workspace.SamePath(common, sourceCommon) {
		return p, errors.New(i18n.T("The worktree belongs to another repository"))
	}
	trees, err := Worktrees(ctx, root)
	if err != nil {
		return p, err
	}
	for _, w := range trees {
		if !workspace.SamePath(w.Path, rootPath) && !workspace.SamePath(w.Path, sourcePath) {
			continue
		}
		if w.Bare || w.Detached || w.Locked || w.Prunable || w.Branch == "" {
			return p, errors.New(i18n.T("Both merge checkouts must have an available branch"))
		}
		if workspace.SamePath(w.Path, sourcePath) {
			p.From, p.SourceHead = w.Branch, w.Head
		} else {
			p.Into, p.TargetHead = w.Branch, w.Head
		}
	}
	if p.From == "" || p.Into == "" || p.From == p.Into {
		return p, errors.New(i18n.T("Both merge checkouts must have an available branch"))
	}
	for _, path := range []string{source, root} {
		local := rootGit
		if path == source {
			local = sourceGit
		}
		for _, name := range []string{"rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "MERGE_AUTOSTASH"} {
			if _, e := os.Stat(filepath.Join(local, name)); e == nil {
				return p, errors.New(i18n.T("Finish the existing Git operation before merging"))
			} else if !errors.Is(e, os.ErrNotExist) {
				return p, e
			}
		}
		if data, e := os.ReadFile(filepath.Join(local, "MERGE_HEAD")); e == nil {
			if path == source {
				return p, errors.New(i18n.T("Finish the existing Git operation before merging"))
			}
			p.MergeHead = strings.TrimSpace(string(data))
		} else if !errors.Is(e, os.ErrNotExist) {
			return p, e
		}
		flags, e := Run(ctx, path, "ls-files", "-v", "-z")
		if e != nil {
			return p, e
		}
		for _, flag := range strings.Split(flags, "\x00") {
			if len(flag) > 0 && (flag[0] == 'S' || flag[0] >= 'a' && flag[0] <= 'z') {
				return p, errors.New(i18n.T("Clear hidden index flags before merging"))
			}
		}
		out, e := Run(ctx, path, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none")
		if e != nil {
			return p, e
		}
		for _, ch := range ParseStatus(out).Changes {
			if path == source {
				p.SourceDirty = append(p.SourceDirty, ch.Path)
			} else {
				p.TargetDirty = append(p.TargetDirty, ch.Path)
				if ch.Conflicted() {
					p.Conflicts = append(p.Conflicts, ch.Path)
				}
			}
		}
	}
	queries := [][]string{
		{"rev-list", "--count", p.TargetHead + ".." + p.SourceHead, "--"},
		{"diff", "--no-ext-diff", "--name-only", "-z", p.TargetHead + "..." + p.SourceHead, "--"},
		{"ls-files", "--others", "--ignored", "--exclude-standard", "-z"},
	}
	var outputs [3]string
	var queryErrors [3]error
	var reads sync.WaitGroup
	for i, args := range queries {
		reads.Add(1)
		go func() { defer reads.Done(); outputs[i], queryErrors[i] = Run(ctx, root, args...) }()
	}
	reads.Wait()
	for _, e := range queryErrors {
		if e != nil {
			return p, e
		}
	}
	p.Ahead, err = strconv.Atoi(strings.TrimSpace(outputs[0]))
	if err != nil {
		return p, err
	}
	for _, name := range strings.Split(outputs[1], "\x00") {
		if name != "" {
			p.Files = append(p.Files, name)
		}
	}
	// Non-fast-forward merge strategies may replace ignored paths even with
	// --no-overwrite-ignore. Check incoming paths explicitly as well.
	key := func(path string) string {
		path = filepath.Clean(filepath.FromSlash(path))
		if runtime.GOOS == "windows" {
			path = strings.ToLower(path)
		}
		return path
	}
	incoming, parents := map[string]bool{}, map[string]bool{}
	for _, name := range p.Files {
		n := key(name)
		incoming[n] = true
		for n != "." && n != filepath.Dir(n) {
			parents[n] = true
			n = filepath.Dir(n)
		}
	}
	for _, name := range strings.Split(outputs[2], "\x00") {
		if name == "" {
			continue
		}
		n := key(name)
		overlap := parents[n]
		for !overlap && n != "." && n != filepath.Dir(n) {
			overlap = incoming[n]
			n = filepath.Dir(n)
		}
		if overlap {
			p.Ignored = append(p.Ignored, name)
		}
	}
	return p, nil
}

func sameMergePlan(x, y MergePlan) bool {
	return workspace.SamePath(x.Common, y.Common) && x.From == y.From && x.Into == y.Into && x.SourceHead == y.SourceHead && x.TargetHead == y.TargetHead && x.MergeHead == y.MergeHead
}

// MergeWorktree requires a fresh, clean pair of checkouts. It preserves hooks,
// signing, the source branch, and both directories. On conflicts or hook failure
// Git's merge state remains available for inspection, completion or explicit abort.
func MergeWorktree(ctx context.Context, plan MergePlan, message string) (string, error) {
	now, err := ReadMergePlan(ctx, plan.Root, plan.Source)
	if err != nil {
		return "", err
	}
	if !sameMergePlan(now, plan) {
		return "", errors.New(i18n.T("Branches changed; refresh the merge preview"))
	}
	if len(now.SourceDirty) > 0 {
		return "", errors.New(i18n.Tf("Commit or stash task changes first: %s", PathList(now.SourceDirty)))
	}
	if now.MergeHead != "" {
		return "", errors.New(i18n.T("Finish the existing Git operation before merging"))
	}
	if len(now.TargetDirty) > 0 {
		return "", errors.New(i18n.Tf("Commit or stash target changes first: %s", PathList(now.TargetDirty)))
	}
	if len(now.Ignored) > 0 {
		return "", errors.New(i18n.Tf("Move ignored files that overlap the merge: %s", PathList(now.Ignored)))
	}
	if now.Ahead == 0 {
		return now.TargetHead, nil
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New(i18n.T("Enter a commit message"))
	}
	_, err = runTimed(ctx, 0, now.Root, syncEnv, "merge", "--no-ff", "--no-commit", "--no-autostash", "--no-overwrite-ignore", "--", now.SourceHead)
	if err != nil {
		return "", err
	}
	return FinishTaskMerge(ctx, now, message)
}

// Both finish and abort are bound to the exact merge this task initiated.
func ownedTaskMerge(ctx context.Context, plan MergePlan) error {
	local, common, err := GitDirs(ctx, plan.Root)
	if err != nil {
		return err
	}
	branch, head, err := pushHead(ctx, plan.Root)
	if err != nil {
		return err
	}
	merge, err := os.ReadFile(filepath.Join(local, "MERGE_HEAD"))
	if err != nil {
		return err
	}
	if !workspace.SamePath(common, plan.Common) || branch != plan.Into || head != plan.TargetHead || strings.TrimSpace(string(merge)) != plan.SourceHead {
		return errors.New(i18n.T("The pending merge changed; inspect the main workspace"))
	}
	return nil
}

func FinishTaskMerge(ctx context.Context, plan MergePlan, message string) (string, error) {
	if err := ownedTaskMerge(ctx, plan); err != nil {
		return "", err
	}
	status, err := ReadStatus(ctx, plan.Root)
	if err != nil {
		return "", err
	}
	for _, ch := range status.Changes {
		if ch.Conflicted() {
			return "", errors.New(i18n.T("Resolve conflicts before committing"))
		}
		if ch.Worktree != " " || ch.Index == "?" {
			return "", errors.New(i18n.T("Stage resolved files before finishing the merge"))
		}
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New(i18n.T("Enter a commit message"))
	}
	if _, err = runInput(ctx, 0, plan.Root, syncEnv, strings.NewReader(message), "commit", "--file=-"); err != nil {
		return "", err
	}
	head, err := Run(ctx, plan.Root, "rev-parse", "HEAD")
	return strings.TrimSpace(head), err
}

func AbortTaskMerge(ctx context.Context, plan MergePlan) error {
	if err := ownedTaskMerge(ctx, plan); err != nil {
		return err
	}
	_, err := runTimed(ctx, time.Minute, plan.Root, syncEnv, "merge", "--abort")
	return err
}
