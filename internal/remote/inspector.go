package remote

import (
	"context"
	"time"
)

const (
	CapabilityFiles = "files/1"
	CapabilityGit   = "git/1"

	defaultFileReadMax = 256 << 10
	maxFileReadBytes   = 512 << 10
	defaultGraphLimit  = 80
	maxGraphLimit      = 200
)

type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir,omitempty"`
	Size    int64  `json:"size,omitempty"`
	ModTime int64  `json:"modTime,omitempty"`
}

type FileContent struct {
	Path      string `json:"path"`
	Content   string `json:"content,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Size      int64  `json:"size,omitempty"`
}

// FilesHost serves read-only root-jailed file listing and bounded file previews
// for an authorized project or worktree checkout.
type FilesHost interface {
	ListFiles(ctx context.Context, project, checkout, relPath string) ([]FileEntry, error)
	ReadFile(ctx context.Context, project, checkout, relPath string, maxBytes int) (FileContent, error)
}

type GitChange struct {
	Path     string `json:"path"`
	Original string `json:"original,omitempty"`
	Index    string `json:"index,omitempty"`
	Worktree string `json:"worktree,omitempty"`
}

type GitStatus struct {
	Branch  string      `json:"branch,omitempty"`
	Changes []GitChange `json:"changes,omitempty"`
}

type GitCommit struct {
	Hash    string   `json:"hash"`
	Short   string   `json:"short"`
	Subject string   `json:"subject"`
	Author  string   `json:"author,omitempty"`
	Refs    string   `json:"refs,omitempty"`
	Parents []string `json:"parents,omitempty"`
	Time    int64    `json:"time,omitempty"`
}

type GitCommitDetail struct {
	Hash      string      `json:"hash"`
	Message   string      `json:"message,omitempty"`
	Email     string      `json:"email,omitempty"`
	Files     []GitChange `json:"files,omitempty"`
	Diff      string      `json:"diff,omitempty"`
	Truncated bool        `json:"truncated,omitempty"`
}

// GitHost serves read-only Git status, diff, graph, and commit details for an
// authorized project or worktree checkout.
type GitHost interface {
	GitStatus(ctx context.Context, project, checkout string) (GitStatus, error)
	GitDiff(ctx context.Context, project, checkout, relPath string, staged bool) (diff string, truncated bool, err error)
	GitGraph(ctx context.Context, project, checkout string, limit int) ([]GitCommit, error)
	GitCommit(ctx context.Context, project, checkout, hash string) (GitCommitDetail, error)
}

type FilesListResponse struct {
	T       string      `json:"t"`
	Token   string      `json:"token,omitempty"`
	HostID  string      `json:"hostId,omitempty"`
	Epoch   string      `json:"serverEpoch,omitempty"`
	Path    string      `json:"path,omitempty"`
	Entries []FileEntry `json:"entries,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type FilesReadResponse struct {
	T      string `json:"t"`
	Token  string `json:"token,omitempty"`
	HostID string `json:"hostId,omitempty"`
	Epoch  string `json:"serverEpoch,omitempty"`
	FileContent
	Error string `json:"error,omitempty"`
}

type GitStatusResponse struct {
	T      string `json:"t"`
	Token  string `json:"token,omitempty"`
	HostID string `json:"hostId,omitempty"`
	Epoch  string `json:"serverEpoch,omitempty"`
	GitStatus
	Error string `json:"error,omitempty"`
}

type GitDiffResponse struct {
	T         string `json:"t"`
	Token     string `json:"token,omitempty"`
	HostID    string `json:"hostId,omitempty"`
	Epoch     string `json:"serverEpoch,omitempty"`
	Path      string `json:"path,omitempty"`
	Staged    bool   `json:"staged,omitempty"`
	Diff      string `json:"diff,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Error     string `json:"error,omitempty"`
}

type GitGraphResponse struct {
	T       string      `json:"t"`
	Token   string      `json:"token,omitempty"`
	HostID  string      `json:"hostId,omitempty"`
	Epoch   string      `json:"serverEpoch,omitempty"`
	Commits []GitCommit `json:"commits,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type GitCommitResponse struct {
	T      string `json:"t"`
	Token  string `json:"token,omitempty"`
	HostID string `json:"hostId,omitempty"`
	Epoch  string `json:"serverEpoch,omitempty"`
	GitCommitDetail
	Error string `json:"error,omitempty"`
}

func (p *peer) handleFiles(r request, host Host) {
	if !p.supports(CapabilityFiles) {
		return
	}
	h, ok := host.(FilesHost)
	if !ok {
		return
	}
	hostID := HostIdentity(p.s.key.Public)
	epoch := p.epoch
	if p.inspectorSem != nil {
		select {
		case p.inspectorSem <- struct{}{}:
		default:
			if r.T == "files-read" {
				p.deliver(p.ctx, FilesReadResponse{T: "files-read", Token: r.Token, HostID: hostID, Epoch: epoch, FileContent: FileContent{Path: r.Path}, Error: "busy"})
			} else {
				p.deliver(p.ctx, FilesListResponse{T: "files-list", Token: r.Token, HostID: hostID, Epoch: epoch, Path: r.Path, Error: "busy"})
			}
			return
		}
	}
	go func() {
		if p.inspectorSem != nil {
			defer func() { <-p.inspectorSem }()
		}
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		switch r.T {
		case "files-list":
			entries, err := h.ListFiles(ctx, r.Project, r.Checkout, r.Path)
			resp := FilesListResponse{T: "files-list", Token: r.Token, HostID: hostID, Epoch: epoch, Path: r.Path, Entries: entries}
			if err != nil {
				resp.Entries = nil
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		case "files-read":
			limit := r.MaxBytes
			if limit <= 0 {
				limit = defaultFileReadMax
			}
			if limit > maxFileReadBytes {
				limit = maxFileReadBytes
			}
			content, err := h.ReadFile(ctx, r.Project, r.Checkout, r.Path, limit)
			resp := FilesReadResponse{T: "files-read", Token: r.Token, HostID: hostID, Epoch: epoch, FileContent: content}
			if resp.Path == "" {
				resp.Path = r.Path
			}
			if err != nil {
				resp.Content = ""
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		}
	}()
}

func (p *peer) handleGit(r request, host Host) {
	if !p.supports(CapabilityGit) {
		return
	}
	h, ok := host.(GitHost)
	if !ok {
		return
	}
	hostID := HostIdentity(p.s.key.Public)
	epoch := p.epoch
	if p.inspectorSem != nil {
		select {
		case p.inspectorSem <- struct{}{}:
		default:
			switch r.T {
			case "git-status":
				p.deliver(p.ctx, GitStatusResponse{T: "git-status", Token: r.Token, HostID: hostID, Epoch: epoch, Error: "busy"})
			case "git-diff":
				p.deliver(p.ctx, GitDiffResponse{T: "git-diff", Token: r.Token, HostID: hostID, Epoch: epoch, Path: r.Path, Staged: r.Staged, Error: "busy"})
			case "git-graph":
				p.deliver(p.ctx, GitGraphResponse{T: "git-graph", Token: r.Token, HostID: hostID, Epoch: epoch, Error: "busy"})
			case "git-commit":
				p.deliver(p.ctx, GitCommitResponse{T: "git-commit", Token: r.Token, HostID: hostID, Epoch: epoch, GitCommitDetail: GitCommitDetail{Hash: r.Hash}, Error: "busy"})
			}
			return
		}
	}
	go func() {
		if p.inspectorSem != nil {
			defer func() { <-p.inspectorSem }()
		}
		ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
		defer cancel()
		switch r.T {
		case "git-status":
			st, err := h.GitStatus(ctx, r.Project, r.Checkout)
			resp := GitStatusResponse{T: "git-status", Token: r.Token, HostID: hostID, Epoch: epoch, GitStatus: st}
			if err != nil {
				resp.GitStatus = GitStatus{}
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		case "git-diff":
			diff, truncated, err := h.GitDiff(ctx, r.Project, r.Checkout, r.Path, r.Staged)
			resp := GitDiffResponse{T: "git-diff", Token: r.Token, HostID: hostID, Epoch: epoch, Path: r.Path, Staged: r.Staged, Diff: diff, Truncated: truncated}
			if err != nil {
				resp.Diff = ""
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		case "git-graph":
			limit := r.Limit
			if limit <= 0 {
				limit = defaultGraphLimit
			}
			if limit > maxGraphLimit {
				limit = maxGraphLimit
			}
			commits, err := h.GitGraph(ctx, r.Project, r.Checkout, limit)
			resp := GitGraphResponse{T: "git-graph", Token: r.Token, HostID: hostID, Epoch: epoch, Commits: commits}
			if err != nil {
				resp.Commits = nil
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		case "git-commit":
			detail, err := h.GitCommit(ctx, r.Project, r.Checkout, r.Hash)
			resp := GitCommitResponse{T: "git-commit", Token: r.Token, HostID: hostID, Epoch: epoch, GitCommitDetail: detail}
			if resp.Hash == "" {
				resp.Hash = r.Hash
			}
			if err != nil {
				resp.GitCommitDetail = GitCommitDetail{Hash: r.Hash}
				resp.Error = err.Error()
			}
			p.deliver(ctx, resp)
		}
	}()
}
