package gitrepo

import (
	"context"
	"strings"
)

// ChangeIndex applies one Git invocation to explicit literal paths.
// NUL-delimited stdin avoids command-line limits and wildcard pathspecs.
func ChangeIndex(ctx context.Context, root string, changes []Change, stage bool) error {
	if len(changes) == 0 {
		return nil
	}
	top, err := Toplevel(ctx, root)
	if err != nil {
		return err
	}
	var paths strings.Builder
	seen := map[string]bool{}
	add := func(path string) {
		if path != "" && !seen[path] {
			seen[path] = true
			paths.WriteString(path)
			paths.WriteByte(0)
		}
	}
	for _, ch := range changes {
		add(ch.Path)
		if !stage && ch.Index == "R" || stage && ch.Worktree == "R" {
			add(ch.Original)
		}
	}
	if paths.Len() == 0 {
		return nil
	}
	args := []string{"--literal-pathspecs", "add"}
	if !stage {
		if _, err := Run(ctx, top, "rev-parse", "--verify", "HEAD"); err == nil {
			args = []string{"--literal-pathspecs", "restore", "--staged"}
		} else {
			args = []string{"--literal-pathspecs", "rm", "--cached", "--force", "--ignore-unmatch"}
		}
	}
	args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
	_, err = runInput(ctx, 0, top, nil, strings.NewReader(paths.String()), args...)
	return err
}
