package gitrepo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"carrel/internal/i18n"
)

func (ch Change) Conflicted() bool {
	return strings.Contains(ch.Index+ch.Worktree, "U") || ch.Index+ch.Worktree == "AA" || ch.Index+ch.Worktree == "DD"
}

func (ch Change) Staged() bool {
	return ch.Index != "" && ch.Index != " " && ch.Index != "?" && ch.Index != "!" && !ch.Conflicted()
}

func StageAll(ctx context.Context, root string) error {
	_, err := Run(ctx, root, "add", "--all")
	return err
}

// CommitStaged preserves the working tree and uses Git's real index, hooks,
// identity and signing configuration. The message is data, never shell code.
func CommitStaged(ctx context.Context, root, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return errors.New(i18n.T("Enter a commit message"))
	}
	status, err := ReadStatus(ctx, root)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(status.Changes, Change.Conflicted) {
		return errors.New(i18n.T("Resolve conflicts before committing"))
	}
	if !slices.ContainsFunc(status.Changes, Change.Staged) {
		return errors.New(i18n.T("Stage changes before committing"))
	}
	_, err = runInput(ctx, 2*time.Minute, root, syncEnv, strings.NewReader(message), "commit", "--file=-")
	return err
}

// PushPlan is read only when the person opens Push. Branch and Head pin what
// they reviewed, independently of the branch used to filter the graph.
type PushPlan struct {
	Branch, Head, Remote, Target string
	Remotes                      []string
	SetUpstream                  bool
}

func pushHead(ctx context.Context, root string) (branch, head string, err error) {
	branch, err = Run(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", "", errors.New(i18n.T("Check out a branch before pushing"))
	}
	head, err = Run(ctx, root, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", "", errors.New(i18n.T("Create a commit before pushing"))
	}
	return strings.TrimSpace(branch), strings.TrimSpace(head), nil
}

func ReadPushPlan(ctx context.Context, root string) (PushPlan, error) {
	var p PushPlan
	var err error
	p.Branch, p.Head, err = pushHead(ctx, root)
	if err != nil {
		return p, err
	}
	out, err := Run(ctx, root, "remote")
	if err != nil {
		return p, err
	}
	for _, name := range strings.Split(strings.TrimSpace(out), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			p.Remotes = append(p.Remotes, name)
		}
	}
	if len(p.Remotes) == 0 {
		return p, errors.New(i18n.T("No Git remotes configured"))
	}
	p.Remote, p.Target, p.SetUpstream = p.Remotes[0], p.Branch, true
	if slices.Contains(p.Remotes, "origin") {
		p.Remote = "origin"
	}
	out, err = Run(ctx, root, "for-each-ref", "--format=%(refname)%00%(upstream:remotename)%00%(upstream:remoteref)", "refs/heads/"+p.Branch)
	if err != nil {
		return p, err
	}
	for _, row := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.Split(row, "\x00")
		if len(parts) == 3 && parts[0] == "refs/heads/"+p.Branch && slices.Contains(p.Remotes, parts[1]) && strings.HasPrefix(parts[2], "refs/heads/") {
			p.Remote, p.Target, p.SetUpstream = parts[1], strings.TrimPrefix(parts[2], "refs/heads/"), false
		}
	}
	return p, nil
}

// Push updates exactly one branch, without force, tags or submodule pushes.
// A changed checkout needs a new preview instead of pushing unseen commits.
func Push(ctx context.Context, root string, p PushPlan) error {
	branch, head, err := pushHead(ctx, root)
	if err != nil {
		return err
	}
	if branch != p.Branch || head != p.Head {
		return errors.New(i18n.T("The branch changed; reopen Push to review it"))
	}
	remotes, err := Run(ctx, root, "remote")
	if err != nil {
		return err
	}
	if p.Remote == "" || strings.HasPrefix(p.Remote, "-") || !slices.Contains(strings.Split(strings.TrimSpace(remotes), "\n"), p.Remote) {
		return errors.New(i18n.T("Choose a configured remote"))
	}
	if p.Target == "" || strings.HasPrefix(p.Target, "-") {
		return errors.New(i18n.T("Enter a valid remote branch"))
	}
	if _, err = Run(ctx, root, "check-ref-format", "refs/heads/"+p.Target); err != nil {
		return errors.New(i18n.T("Enter a valid remote branch"))
	}
	args := []string{"-c", "remote." + p.Remote + ".mirror=false", "push", "--porcelain", "--no-force", "--no-follow-tags", "--recurse-submodules=no"}
	if p.SetUpstream {
		args = append(args, "--set-upstream")
	}
	args = append(args, "--", p.Remote, "refs/heads/"+p.Branch+":refs/heads/"+p.Target)
	_, err = runTimed(ctx, 2*time.Minute, root, syncEnv, args...)
	return err
}
