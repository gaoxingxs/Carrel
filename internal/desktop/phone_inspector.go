package desktop

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"carrel/internal/gitrepo"
	"carrel/internal/remote"
	"carrel/internal/workspace"
)

const (
	maxRemoteDirEntries = 2000
	maxRemoteDiffBytes  = 512 << 10
)

func (h phoneHost) checkoutRoot(ctx context.Context, project, checkout string) (string, error) {
	type res struct {
		root string
		err  error
	}
	r, ok := onMain(h.a, func() res {
		if ctx.Err() != nil {
			return res{err: ctx.Err()}
		}
		if project == "" {
			return res{err: errors.New("project_gone")}
		}
		p := h.a.sessionProject(project)
		if p == nil {
			return res{err: errors.New("project_gone")}
		}
		if checkout == "" || checkout == workspace.CheckoutKey(p.ID, "") {
			return res{root: p.Root}
		}
		for _, w := range h.a.state.Worktrees {
			if w.ProjectID == p.ID && workspace.CheckoutKey(w.ProjectID, w.Path) == checkout && !w.Missing {
				return res{root: w.Path}
			}
		}
		return res{err: errors.New("checkout_gone")}
	})
	if !ok {
		return "", errors.New("host_busy")
	}
	if r.err != nil {
		return "", r.err
	}
	if r.root == "" {
		return "", errors.New("checkout_gone")
	}
	return r.root, ctx.Err()
}

// resolveSafeCheckoutPath resolves a POSIX-style relative path inside root,
// rejecting absolute paths, drive letters, traversal segments, and symlink
// escapes outside root.
func resolveSafeCheckoutPath(root, relPath string) (string, string, error) {
	if strings.ContainsRune(relPath, 0) {
		return "", "", errors.New("invalid_path")
	}
	norm := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	if norm == "." || norm == "./" {
		norm = ""
	}
	if norm != "" {
		if strings.HasPrefix(norm, "/") || filepath.IsAbs(norm) || filepath.VolumeName(norm) != "" {
			return "", "", errors.New("invalid_path")
		}
		cleaned := path.Clean(norm)
		if cleaned == "." {
			cleaned = ""
		} else if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
			return "", "", errors.New("path_outside_root")
		}
		norm = cleaned
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	realRoot = filepath.Clean(realRoot)
	full := realRoot
	if norm != "" {
		full = filepath.Join(realRoot, filepath.FromSlash(norm))
	}
	realTarget, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", "", err
	}
	realTarget = filepath.Clean(realTarget)
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path_outside_root")
	}
	return realTarget, norm, nil
}

func (h phoneHost) ListFiles(ctx context.Context, project, checkout, relPath string) ([]remote.FileEntry, error) {
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return nil, err
	}
	target, norm, err := resolveSafeCheckoutPath(root, relPath)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	entries := make([]remote.FileEntry, 0, min(len(items), maxRemoteDirEntries))
	for _, it := range items {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		name := it.Name()
		if name == ".git" {
			continue
		}
		entryPath := name
		if norm != "" {
			entryPath = norm + "/" + name
		}
		var size, modTime int64
		if info, infoErr := it.Info(); infoErr == nil {
			size = info.Size()
			modTime = info.ModTime().UnixMilli()
		}
		entries = append(entries, remote.FileEntry{
			Name:    name,
			Path:    entryPath,
			Dir:     it.IsDir(),
			Size:    size,
			ModTime: modTime,
		})
		if len(entries) >= maxRemoteDirEntries {
			break
		}
	}
	slices.SortFunc(entries, func(a, b remote.FileEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return entries, nil
}

func (h phoneHost) ReadFile(ctx context.Context, project, checkout, relPath string, maxBytes int) (remote.FileContent, error) {
	if strings.TrimSpace(relPath) == "" {
		return remote.FileContent{}, errors.New("invalid_path")
	}
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return remote.FileContent{}, err
	}
	target, norm, err := resolveSafeCheckoutPath(root, relPath)
	if err != nil {
		return remote.FileContent{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return remote.FileContent{}, err
	}
	if info.IsDir() {
		return remote.FileContent{}, errors.New("is_directory")
	}
	f, err := os.Open(target)
	if err != nil {
		return remote.FileContent{}, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return remote.FileContent{}, err
	}
	if ctx.Err() != nil {
		return remote.FileContent{}, ctx.Err()
	}
	truncated := len(buf) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
	}
	probe := buf
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	if bytes.IndexByte(probe, 0) >= 0 || (len(probe) > 0 && !utf8.Valid(probe)) {
		return remote.FileContent{Path: norm, Binary: true, Size: info.Size()}, nil
	}
	return remote.FileContent{
		Path:      norm,
		Content:   string(buf),
		Truncated: truncated,
		Size:      info.Size(),
	}, nil
}

func (h phoneHost) GitStatus(ctx context.Context, project, checkout string) (remote.GitStatus, error) {
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return remote.GitStatus{}, err
	}
	st, err := gitrepo.ReadStatus(ctx, root)
	if err != nil {
		return remote.GitStatus{}, err
	}
	out := remote.GitStatus{
		Branch:  st.Branch,
		Changes: make([]remote.GitChange, len(st.Changes)),
	}
	for i, c := range st.Changes {
		out.Changes[i] = remote.GitChange{
			Path:     c.Path,
			Original: c.Original,
			Index:    c.Index,
			Worktree: c.Worktree,
		}
	}
	return out, nil
}

func (h phoneHost) GitDiff(ctx context.Context, project, checkout, relPath string, staged bool) (string, bool, error) {
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return "", false, err
	}
	var norm string
	if strings.TrimSpace(relPath) != "" {
		// Validate syntax without requiring the file to still exist (deleted files still have diffs).
		clean := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
		if strings.ContainsRune(clean, 0) || strings.HasPrefix(clean, "/") || filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
			return "", false, errors.New("invalid_path")
		}
		clean = path.Clean(clean)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return "", false, errors.New("path_outside_root")
		}
		norm = clean
	}
	args := []string{"diff", "--no-ext-diff"}
	if staged {
		args = append(args, "--cached")
	}
	if norm != "" {
		args = append(args, "--", norm)
	}
	diff, err := gitrepo.Run(ctx, root, args...)
	if err != nil {
		return "", false, err
	}
	// If unstaged diff is empty for a single untracked file, preview its content as added lines.
	if diff == "" && !staged && norm != "" {
		if fc, readErr := h.ReadFile(ctx, project, checkout, norm, maxRemoteDiffBytes/2); readErr == nil && !fc.Binary && fc.Content != "" {
			var b strings.Builder
			b.WriteString("--- /dev/null\n+++ b/" + norm + "\n")
			for _, line := range strings.Split(fc.Content, "\n") {
				b.WriteByte('+')
				b.WriteString(line)
				b.WriteByte('\n')
			}
			diff = b.String()
		}
	}
	truncated := false
	if len(diff) > maxRemoteDiffBytes {
		diff = diff[:maxRemoteDiffBytes]
		truncated = true
	}
	return diff, truncated, nil
}

func (h phoneHost) GitGraph(ctx context.Context, project, checkout string, limit int) ([]remote.GitCommit, error) {
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return nil, err
	}
	commits, err := gitrepo.History(ctx, root)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(commits) > limit {
		commits = commits[:limit]
	}
	out := make([]remote.GitCommit, len(commits))
	for i, c := range commits {
		out[i] = remote.GitCommit{
			Hash:    c.Hash,
			Short:   c.Short,
			Subject: c.Subject,
			Author:  c.Author,
			Refs:    c.Refs,
			Parents: slices.Clone(c.Parents),
			Time:    c.Time.UnixMilli(),
		}
	}
	return out, nil
}

func isValidGitHash(hash string) bool {
	if len(hash) < 4 || len(hash) > 64 {
		return false
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (h phoneHost) GitCommit(ctx context.Context, project, checkout, hash string) (remote.GitCommitDetail, error) {
	if !isValidGitHash(hash) {
		return remote.GitCommitDetail{}, errors.New("invalid_hash")
	}
	root, err := h.checkoutRoot(ctx, project, checkout)
	if err != nil {
		return remote.GitCommitDetail{}, err
	}
	// Resolve parents for ReadCommit.
	parentsOut, err := gitrepo.Run(ctx, root, "rev-list", "--parents", "-n", "1", hash)
	if err != nil {
		return remote.GitCommitDetail{}, err
	}
	fields := strings.Fields(strings.TrimSpace(parentsOut))
	if len(fields) == 0 {
		return remote.GitCommitDetail{}, errors.New("commit_not_found")
	}
	fullHash := fields[0]
	var parents []string
	if len(fields) > 1 {
		parents = fields[1:]
	}
	detail, err := gitrepo.ReadCommit(ctx, root, gitrepo.Commit{Hash: fullHash, Parents: parents})
	if err != nil {
		return remote.GitCommitDetail{}, err
	}
	diff, _ := gitrepo.Run(ctx, root, "show", "--format=", "--no-ext-diff", fullHash)
	if len(diff) > maxRemoteDiffBytes {
		diff = diff[:maxRemoteDiffBytes]
	}
	files := make([]remote.GitChange, len(detail.Files))
	for i, f := range detail.Files {
		files[i] = remote.GitChange{Path: f.Path, Original: f.Original, Index: f.Index, Worktree: f.Worktree}
	}
	return remote.GitCommitDetail{
		Hash:    fullHash,
		Message: detail.Message,
		Email:   detail.Email,
		Files:   files,
		Diff:    diff,
	}, nil
}
