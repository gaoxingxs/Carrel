package gitrepo

import (
	"context"
	"errors"
	"strings"

	"carrel/internal/i18n"
)

// SwitchBranch checks the branch the chooser saw and leaves Git to reject
// overwritten changes or a branch occupied by another worktree. No hooks,
// remote guessing, force checkout, reset, clean or automatic stashing.
func SwitchBranch(ctx context.Context, root, expected, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || branch == "HEAD" {
		return errors.New(i18n.T("Enter a valid branch name"))
	}
	if _, err := Run(ctx, root, "check-ref-format", "refs/heads/"+branch); err != nil {
		return err
	}
	current, _ := Run(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if strings.TrimSpace(current) != expected {
		return errors.New(i18n.T("The branch changed; reopen the branch chooser"))
	}
	if _, err := Run(ctx, root, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return err
	}
	_, err := Run(ctx, root, "-c", "core.hooksPath=", "switch", "--no-guess", "--", branch)
	return err
}
