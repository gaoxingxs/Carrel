//go:build !windows

package desktop

import (
	"context"
	"errors"
	"time"

	"carrel/internal/agentproc"
)

func observeProcessExit(pid int, _ time.Time) (func(context.Context) error, func(), error) {
	if pid <= 0 {
		return nil, nil, errors.New("process_not_identified")
	}
	return func(ctx context.Context) error {
		for {
			processes, err := agentproc.Snapshot()
			if err != nil {
				return err
			}
			present := false
			for _, process := range processes {
				if process.PID == pid {
					present = true
					break
				}
			}
			if !present {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}, func() {}, nil
}
