//go:build windows

package desktop

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

func observeProcessExit(pid int, started time.Time) (func(context.Context) error, func(), error) {
	if pid <= 0 {
		return nil, nil, errors.New("process_not_identified")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil, nil, err
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil || started.IsZero() || !time.Unix(0, created.Nanoseconds()).Equal(started) {
		windows.CloseHandle(h)
		return nil, nil, errors.New("process_identity_changed")
	}
	return func(ctx context.Context) error {
		for ctx.Err() == nil {
			status, err := windows.WaitForSingleObject(h, 50)
			if err != nil {
				return err
			}
			if status == windows.WAIT_OBJECT_0 {
				return nil
			}
			if status != uint32(windows.WAIT_TIMEOUT) {
				return errors.New("process_wait_failed")
			}
		}
		return ctx.Err()
	}, func() { _ = windows.CloseHandle(h) }, nil
}
