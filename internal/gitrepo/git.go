package gitrepo

import (
	"bytes"
	"carrel/internal/i18n"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		return 0, errors.New(i18n.T("Git's output is over 4 MB"))
	}
	return b.Buffer.Write(p)
}

func Run(ctx context.Context, root string, args ...string) (string, error) {
	return runEnv(ctx, root, nil, args...)
}

func runEnv(ctx context.Context, root string, env []string, args ...string) (string, error) {
	return runTimed(ctx, 12*time.Second, root, env, args...)
}

func runTimed(ctx context.Context, timeout time.Duration, root string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base := []string{"--no-optional-locks", "-c", "core.quotepath=false", "-c", "color.ui=false", "-C", root}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	hideWindow(cmd)
	var out limitedBuffer
	out.max = 4 << 20
	var stderr limitedBuffer
	stderr.max = 4 << 20
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("Git: %s", message)
	}
	return out.String(), nil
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
	text, err := Run(ctx, root, "log", "--all", "--topo-order", "-n", "160", "--format=%H%x00%P%x00%h%x00%s%x00%an%x00%at%x00%D%x00")
	if err != nil {
		return nil, err
	}
	return ParseHistory(text), nil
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
