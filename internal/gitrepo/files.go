package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
)

// ListFiles streams the files of the working tree under dir that Git
// would show, relative to dir: tracked ones and untracked ones it does not
// ignore, read from the index rather than by walking the folders. It
// reports false, with no error, when dir is not in a repository.
func ListFiles(ctx context.Context, dir string, fn func(rel string)) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		if name := sc.Text(); name != "" {
			fn(name)
		}
	}
	scanErr := sc.Err()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.Contains(strings.ToLower(stderr.String()), "not a git repository") {
			return false, nil
		}
		return false, err
	}
	return true, scanErr
}
