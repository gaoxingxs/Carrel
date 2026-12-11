package gitrepo

import (
	"bytes"
	"carrel/internal/i18n"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Change struct{ Path, Original, Index, Worktree string }
type Commit struct {
	Hash, Short, Subject, Author, Refs string
	Parents                            []string
	Time                               time.Time
}
type Status struct {
	Branch  string
	Changes []Change
}

type limitedBuffer struct {
	bytes.Buffer
	max                 int
	truncate, truncated bool
}

// Do not inherit bytes.Buffer.ReadFrom: io.Copy would bypass Write's limit.
func (b *limitedBuffer) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{b}, r)
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		if b.truncate {
			n := len(p)
			b.Buffer.Write(p[:max(0, b.max-b.Len())])
			b.truncated = true
			return n, nil
		}
		return 0, errors.New(i18n.T("Git's output is over 4 MB"))
	}
	return b.Buffer.Write(p)
}

func Run(ctx context.Context, root string, args ...string) (string, error) {
	return runEnv(ctx, root, nil, args...)
}

func RunTruncated(ctx context.Context, root string, limit int, args ...string) (string, bool, error) {
	return runOutput(ctx, 12*time.Second, root, nil, nil, limit, true, args...)
}

func runEnv(ctx context.Context, root string, env []string, args ...string) (string, error) {
	return runTimed(ctx, 12*time.Second, root, env, args...)
}

func runTimed(ctx context.Context, timeout time.Duration, root string, env []string, args ...string) (string, error) {
	return runInput(ctx, timeout, root, env, nil, args...)
}

func runInput(ctx context.Context, timeout time.Duration, root string, env []string, input io.Reader, args ...string) (string, error) {
	out, _, err := runOutput(ctx, timeout, root, env, input, 4<<20, false, args...)
	return out, err
}

func runOutput(ctx context.Context, timeout time.Duration, root string, env []string, input io.Reader, limit int, truncate bool, args ...string) (string, bool, error) {
	// Interactive writes may wait for hooks, credentials or signing. Their
	// caller owns cancellation; only bounded reads add a deadline.
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	base := []string{"--no-optional-locks", "-c", "core.quotepath=false", "-c", "color.ui=false", "-C", root}
	if runtime.GOOS == "windows" {
		// Worktree paths and ref names can exceed MAX_PATH. Do not depend
		// on the user's global Git configuration to read those repositories.
		base = append(base, "-c", "core.longpaths=true")
	}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Stdin = input
	cmd.WaitDelay = 2 * time.Second
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	hideWindow(cmd)
	var out limitedBuffer
	out.max, out.truncate = limit, truncate
	var stderr limitedBuffer
	stderr.max = 4 << 20
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return "", false, fmt.Errorf("Git: %s", message)
	}
	return out.String(), out.truncated, nil
}

func ReadStatus(ctx context.Context, root string) (Status, error) {
	// Every entry is opened and counted as a file. The default "normal"
	// collapses untracked directories to a single, unopenable "dir/" entry.
	text, err := Run(ctx, root, "status", "--porcelain=v1", "-z", "--branch", "--untracked-files=all")
	if err != nil {
		return Status{}, err
	}
	return ParseStatus(text), nil
}

func ParseStatus(text string) Status {
	var status Status
	parts := strings.Split(text, "\x00")
	for i := 0; i < len(parts); i++ {
		s := parts[i]
		if strings.HasPrefix(s, "## ") {
			status.Branch = strings.TrimPrefix(s, "## ")
			continue
		}
		if len(s) < 4 {
			continue
		}
		ch := Change{Index: s[:1], Worktree: s[1:2], Path: s[3:]}
		if strings.ContainsAny(s[:2], "RC") && i+1 < len(parts) {
			i++
			ch.Original = parts[i]
		}
		status.Changes = append(status.Changes, ch)
	}
	return status
}

func History(ctx context.Context, root string) ([]Commit, error) {
	return HistoryOf(ctx, root, "")
}

// HistoryOf is the history reaching a full ref, as refs/heads/main, or of
// every ref when it is "".
func HistoryOf(ctx context.Context, root, ref string) ([]Commit, error) {
	args := []string{"log", "--topo-order", "--decorate=full", "-n", "160", "--format=%H%x00%P%x00%h%x00%s%x00%an%x00%at%x00%D%x00"}
	switch {
	case ref == "":
		args = append(args, "--all")
	case !strings.HasPrefix(ref, "refs/"):
		return nil, errors.New("not a full ref: " + ref)
	default:
		args = append(args, "--end-of-options", ref)
	}
	text, err := Run(ctx, root, args...)
	if err != nil {
		return nil, err
	}
	return ParseHistory(text), nil
}

// syncEnv keeps Git from asking for credentials on a terminal it has not:
// a credential helper still may, in its own window.
var syncEnv = []string{"GIT_TERMINAL_PROMPT=0"}

// Fetch brings every remote's branches up to date, dropping those gone.
func Fetch(ctx context.Context, root string) error {
	_, err := runTimed(ctx, 2*time.Minute, root, syncEnv, "fetch", "--all", "--prune")
	return err
}

// Pull brings the branch checked out up to its upstream by fast-forward
// only: it never merges, rebases or leaves conflicts. It reports whether
// the branch moved.
func Pull(ctx context.Context, root string) (bool, error) {
	before, _ := Run(ctx, root, "rev-parse", "HEAD")
	if _, err := runTimed(ctx, 2*time.Minute, root, syncEnv, "pull", "--ff-only"); err != nil {
		return false, err
	}
	after, err := Run(ctx, root, "rev-parse", "HEAD")
	return err == nil && strings.TrimSpace(before) != strings.TrimSpace(after), err
}

func ParseHistory(text string) []Commit {
	commits := []Commit{}
	parts := strings.Split(text, "\x00")
	for len(parts) >= 8 {
		ts, _ := strconv.ParseInt(parts[5], 10, 64)
		commits = append(commits, Commit{Hash: strings.TrimSpace(parts[0]), Parents: strings.Fields(parts[1]), Short: parts[2], Subject: parts[3], Author: parts[4], Time: time.Unix(ts, 0), Refs: parts[6]})
		parts = parts[7:]
	}
	return commits
}

func Stage(ctx context.Context, root, path string) error {
	_, err := Run(ctx, root, "add", "--", path)
	return err
}
func Unstage(ctx context.Context, root, path string) error {
	_, err := Run(ctx, root, "restore", "--staged", "--", path)
	if err != nil {
		// An unborn branch has no HEAD. Removing from the index preserves the file.
		if _, headErr := Run(ctx, root, "rev-parse", "--verify", "HEAD"); headErr != nil {
			_, err = Run(ctx, root, "rm", "--cached", "--", path)
		}
	}
	return err
}

// CommitDetail is what a commit holds beyond its line in the history: its
// whole message, its author's address and its files, as changed from its
// first parent, or from nothing for a root commit.
type CommitDetail struct {
	Message, Email string
	Files          []Change
}

// ReadCommit reads a commit's message and files, with two Git processes at
// once, as Git starts slowly on Windows.
func ReadCommit(ctx context.Context, root string, c Commit) (CommitDetail, error) {
	var d CommitDetail
	var files string
	var filesErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		if len(c.Parents) == 0 {
			files, filesErr = Run(ctx, root, "diff-tree", "--root", "-r", "--no-commit-id", "--name-status", "-z", "-M", "--no-ext-diff", c.Hash)
		} else {
			files, filesErr = Run(ctx, root, "diff", "--name-status", "-z", "-M", "--no-ext-diff", c.Parents[0], c.Hash)
		}
	}()
	out, err := Run(ctx, root, "show", "-s", "--format=%ae%x00%B", c.Hash)
	<-done
	if err != nil {
		return d, err
	}
	if filesErr != nil {
		return d, filesErr
	}
	d.Email, d.Message, _ = strings.Cut(out, "\x00")
	d.Message = strings.TrimSpace(d.Message)
	d.Files = parseNameStatus(files)
	return d, nil
}

// RefKind is what a name pointing at a commit is.
type RefKind int

const (
	RefBranch RefKind = iota // a local branch
	RefHead                  // the branch checked out, or a detached HEAD
	RefRemote                // a remote's branch
	RefTag
	RefOther // the stash, notes
)

// Ref is a name pointing at a commit, short as Git shows it.
type Ref struct {
	Name string
	Kind RefKind
}

// ParseRefs reads a commit's decoration, full (log --decorate=full) or
// short: "HEAD -> refs/heads/main, refs/remotes/origin/main, tag:
// refs/tags/v1". A short name read as a branch may be a remote's; remotes'
// own HEADs are left out.
func ParseRefs(decoration string) []Ref {
	var refs []Ref
	for _, part := range strings.Split(decoration, ", ") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case part == "HEAD":
			refs = append(refs, Ref{"HEAD", RefHead})
		case strings.HasPrefix(part, "HEAD -> "):
			refs = append(refs, Ref{strings.TrimPrefix(strings.TrimPrefix(part, "HEAD -> "), "refs/heads/"), RefHead})
		case strings.HasPrefix(part, "tag: "):
			refs = append(refs, Ref{strings.TrimPrefix(strings.TrimPrefix(part, "tag: "), "refs/tags/"), RefTag})
		case strings.HasPrefix(part, "refs/heads/"):
			refs = append(refs, Ref{strings.TrimPrefix(part, "refs/heads/"), RefBranch})
		case strings.HasPrefix(part, "refs/remotes/"):
			if !strings.HasSuffix(part, "/HEAD") {
				refs = append(refs, Ref{strings.TrimPrefix(part, "refs/remotes/"), RefRemote})
			}
		case strings.HasPrefix(part, "refs/"):
			refs = append(refs, Ref{strings.TrimPrefix(part, "refs/"), RefOther})
		default:
			refs = append(refs, Ref{part, RefBranch})
		}
	}
	return refs
}
