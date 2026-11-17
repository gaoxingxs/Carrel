// Package datadir changes storage only between app runs, after the writer and
// native window have closed. The launcher anchor remains fixed, even with --data.
package datadir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"carrel/internal/i18n"
	"carrel/internal/workspace"
)

type Mode int

const (
	KeepWorktrees Mode = iota
	MoveWorktrees
	Independent
)

type Change struct {
	ID            string `json:"id"`
	Target        string `json:"target"`
	Mode          Mode   `json:"mode"`
	RepairStarted bool   `json:"repairStarted,omitempty"`
}

type Location struct {
	Current string  `json:"current"`
	Pending *Change `json:"pending,omitempty"`
}

const locationFile = "data-location.json"

func Read(anchor string) (Location, error) {
	anchor, err := filepath.Abs(anchor)
	if err != nil {
		return Location{}, err
	}
	l := Location{Current: anchor}
	b, err := os.ReadFile(filepath.Join(anchor, locationFile))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err = json.Unmarshal(b, &l); err != nil {
		return l, err
	}
	if !filepath.IsAbs(l.Current) {
		return l, errors.New(i18n.T("Invalid data directory"))
	}
	if l.Pending != nil && (!filepath.IsAbs(l.Pending.Target) || len(l.Pending.ID) != 32 || l.Pending.Mode < KeepWorktrees || l.Pending.Mode > Independent) {
		return l, errors.New(i18n.T("Invalid data directory"))
	}
	return l, nil
}

// Schedule records intent only. Copying is deferred until the next launch.
func Schedule(anchor, current, target string, mode Mode) (*Change, error) {
	if mode < KeepWorktrees || mode > Independent {
		return nil, errors.New(i18n.T("Invalid data directory"))
	}
	current, err := filepath.EvalSymlinks(current)
	if err != nil {
		return nil, err
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return nil, err
	}
	current, err = filepath.Abs(current)
	if err != nil {
		return nil, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if err = validateTarget(current, target, mode); err != nil {
		return nil, err
	}
	c := &Change{ID: workspace.ID(), Target: target, Mode: mode}
	return c, writeJSON(filepath.Join(anchor, locationFile), Location{Current: current, Pending: c})
}

func Cancel(anchor, current string) error {
	return writeJSON(filepath.Join(anchor, locationFile), Location{Current: current})
}

func validateTarget(current, target string, mode Mode) error {
	actual, err := filepath.EvalSymlinks(target)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(target) || !workspace.SamePath(actual, target) {
		return errors.New(i18n.T("Invalid data directory"))
	}
	if workspace.Within(current, target) || workspace.Within(target, current) {
		return errors.New(i18n.T("Choose a data directory outside the current one"))
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	if mode != Independent && len(entries) != 0 {
		return errors.New(i18n.T("Choose an empty folder to migrate data"))
	}
	// A zero-byte probe verifies permission without allocating a checkout.
	f, err := os.CreateTemp(target, ".carrel-write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	err = f.Close()
	if removeErr := os.Remove(name); err == nil {
		err = removeErr
	}
	return err
}

// Resolve runs before the UI and core reconnect. A failed transfer preserves
// the original data and reports the failure in the original workspace.
func Resolve(ctx context.Context, anchor string) (dir, warning string, err error) {
	return ResolveChecked(ctx, anchor, nil)
}

// ResolveChecked rechecks users of managed worktrees before moving Git paths.
func ResolveChecked(ctx context.Context, anchor string, check func(context.Context, string) error) (dir, warning string, err error) {
	l, err := Read(anchor)
	if err != nil {
		return "", "", err
	}
	if l.Pending == nil {
		return l.Current, "", nil
	}
	if l.Pending.Mode == MoveWorktrees && check != nil {
		err = check(ctx, l.Current)
		if err != nil && l.Pending.RepairStarted {
			return "", "", fmt.Errorf("%w: %v", errRecovery, err)
		}
	}
	if err == nil {
		if l.Pending.Mode == Independent {
			err = validateTarget(l.Current, l.Pending.Target, Independent)
		} else {
			err = transfer(ctx, anchor, l)
		}
	}
	if err != nil {
		if errors.Is(err, errRecovery) {
			return "", "", err
		}
		warning = fmt.Sprintf(i18n.T("Data directory unchanged: %v"), err)
		if cancelErr := Cancel(anchor, l.Current); cancelErr != nil {
			return "", "", cancelErr
		}
		return l.Current, warning, nil
	}
	if l.Pending.Mode == Independent {
		if err = Cancel(anchor, l.Pending.Target); err != nil {
			return "", "", err
		}
	}
	return l.Pending.Target, "", nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".carrel-location-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
