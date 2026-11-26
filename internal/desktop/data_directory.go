package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/datadir"
	"carrel/internal/hc"
	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func checkDataMoveTerminals(ctx context.Context, dir string) error {
	path := findHC()
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if err != nil {
		return err
	}
	var s workspace.State
	if err = json.Unmarshal(b, &s); err != nil {
		return err
	}
	managed := false
	for _, w := range s.Worktrees {
		managed = managed || w.Managed && !w.Missing
	}
	if !managed {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	statusOut, err := hc.Command(ctx, path, "server", "status").Output()
	if err != nil {
		var failure struct {
			Error struct{ Kind, Message string }
		}
		if json.Unmarshal(statusOut, &failure) == nil && failure.Error.Kind == "unavailable" && strings.Contains(failure.Error.Message, "(os error 2)") {
			return nil
		}
		return err
	}
	var status hc.ServerStatus
	if err = json.Unmarshal(statusOut, &status); err != nil {
		return err
	}
	if status.Live == 0 {
		return nil
	}
	out, err := hc.Command(ctx, path, "ls", "--json").Output()
	if err != nil {
		return err
	}
	return checkDataMoveListing(s, out)
}

func checkDataMoveListing(s workspace.State, out []byte) error {
	var result struct {
		// `hc ls` has presentation fields (including a string status) that
		// differ from terminal.list. Decode only the process/path fields.
		Terminals []struct {
			Cwd        string          `json:"cwd"`
			Foreground json.RawMessage `json:"foreground"`
		} `json:"terminals"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return err
	}
	if result.Terminals == nil {
		return errors.New(T("Couldn't read the running terminal list"))
	}
	for _, t := range result.Terminals {
		var foreground struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(t.Foreground, &foreground)
		for _, w := range s.Worktrees {
			if w.Managed && !w.Missing && (workspace.Within(w.Path, t.Cwd) || workspace.Within(w.Path, foreground.Cwd)) {
				return errors.New(T("Stop worktree terminals and save edits before moving data"))
			}
		}
	}
	return nil
}

type dataDirectoryForm struct {
	Open, Busy    bool
	Target, Error string
	Mode          datadir.Mode
	Pending       *datadir.Change
}

func (a *App) dataAnchor() string {
	if a.store.Anchor != "" {
		return a.store.Anchor
	}
	return a.store.Dir
}

func (a *App) dataDirectorySetting(c *ui.Context) {
	f := &a.dataDirectory
	a.settingRow(c, T("Data directory"), func() {
		path := a.store.Dir
		if f.Pending != nil {
			path = f.Pending.Target
		}
		ui.Text(c, path).FontSize(textSmall).TextColor(faint).SingleLine().Grow(1).MinWidth(0).Tooltip(path).Selectable()
		if f.Pending != nil {
			ui.Text(c, T("After restart")).FontSize(textMicro).TextColor(muted)
			button(c, "cancel-data-change", T("Cancel")).Label(T("Cancel data directory change")).Disabled(f.Busy).OnClick(a.cancelDataChange)
		} else {
			button(c, "choose-data", T("Choose…")).Label(T("Choose data directory")).Disabled(f.Busy || a.worktrees.Busy).OnClick(a.pickDataDirectory)
		}
	})
}

func (a *App) pickDataDirectory() {
	if a.dataDirectory.Busy {
		return
	}
	a.dataDirectory.Busy = true
	current := a.store.Dir
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Choose data directory"), DefaultPath: current, Directory: true, CreateDirectories: true})
		a.post(func() {
			a.dataDirectory.Busy = false
			if err != nil {
				a.notify(err.Error())
				return
			}
			if len(paths) > 0 {
				a.beginDataChange(paths[0])
			}
		})
	}()
}

func (a *App) beginDataChange(path string) {
	a.dataDirectory = dataDirectoryForm{Open: true, Target: path, Mode: datadir.KeepWorktrees}
}

func (a *App) scheduleDataChange() {
	f := &a.dataDirectory
	if f.Busy || a.worktrees.Busy || a.taskStart.Busy || a.taskMergeBusy() {
		return
	}
	if f.Mode == datadir.MoveWorktrees {
		for _, w := range a.state.Worktrees {
			if w.Managed && !w.Missing && a.worktreeInUse(w.Path) {
				f.Error = T("Stop worktree terminals and save edits before moving data")
				return
			}
		}
	}
	f.Busy, f.Error = true, ""
	anchor, current, target, mode := a.dataAnchor(), a.store.Dir, f.Target, f.Mode
	go func() {
		pending, err := datadir.Schedule(anchor, current, target, mode)
		a.post(func() {
			f := &a.dataDirectory
			f.Busy = false
			if err != nil {
				f.Error = err.Error()
				return
			}
			f.Open, f.Pending = false, pending
			a.save()
			a.notify(T("The data directory will change on the next start"))
		})
	}()
}

func (a *App) cancelDataChange() {
	if a.dataDirectory.Busy {
		return
	}
	a.dataDirectory.Busy = true
	anchor, current := a.dataAnchor(), a.store.Dir
	go func() {
		err := datadir.Cancel(anchor, current)
		a.post(func() {
			a.dataDirectory.Busy = false
			if err != nil {
				a.notify(err.Error())
				return
			}
			a.dataDirectory.Pending = nil
		})
	}()
}

func (a *App) dataDirectoryDialog(c *ui.Context) {
	f := &a.dataDirectory
	busyOpen := f.Busy && f.Open
	modal(c, "data-directory-dialog", &f.Open, 610, func() {
		dialogTitle(c, T("Change data directory"))
		ui.Text(c, f.Target).FontSize(textBody).SingleLine().Tooltip(f.Target).Selectable()
		ui.Column(c).Gap(12).Children(func() {
			ui.Radio(c.Key("keep-worktrees"), &f.Mode, datadir.KeepWorktrees, T("Migrate settings and history; keep worktrees in place")).Disabled(f.Busy)
			ui.Radio(c.Key("move-worktrees"), &f.Mode, datadir.MoveWorktrees, T("Also migrate Carrel worktrees")).Disabled(f.Busy)
			ui.Radio(c.Key("independent-data"), &f.Mode, datadir.Independent, T("Use an independent data space")).Disabled(f.Busy)
		})
		ui.Text(c, T("Takes effect after restart. Original data stays as a backup.")).FontSize(textSmall).TextColor(muted)
		if f.Mode == datadir.MoveWorktrees {
			ui.Text(c, T("Stop programs using these worktrees first. External worktrees stay in place.")).FontSize(textSmall).TextColor(muted)
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(textBody).TextColor(red).Selectable()
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			button(c, "cancel-data", T("Cancel")).Disabled(f.Busy).OnClick(func() { f.Open = false })
			primaryButton(c, "apply-data", T("Use after restart")).Disabled(f.Busy).OnClick(a.scheduleDataChange)
		})
	})
	if busyOpen {
		f.Open = true
	}
}
