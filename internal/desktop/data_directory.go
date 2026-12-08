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
	"github.com/egoist/mygo/style"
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

func (a *App) dataDirectorySetting() {
	f := &a.dataDirectory
	a.settingRow(T("Data directory"), func() {
		path := a.store.Dir
		if f.Pending != nil {
			path = f.Pending.Target
		}
		ui.Text(path).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(path).Selectable()
		modelShow(
			func() bool {
				return f.Pending != nil
			}, func() {
				ui.Text(T("After restart")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
				button("cancel-data-change", T("Cancel")).Label(T("Cancel data directory change")).Disabled(modelValue(func() bool {
					return f.Busy
				})).OnClick(modelAction(a.cancelDataChange))
			}, func() {
				button("choose-data", T("Choose…")).Label(T("Choose data directory")).Disabled(modelValue(func() bool {
					return f.Busy || a.worktrees.Busy
				})).OnClick(modelAction(a.pickDataDirectory))
			})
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

func (a *App) dataDirectoryDialog() {
	f := &a.dataDirectory
	busyOpen := f.Busy && f.Open
	modal("data-directory-dialog", &f.Open, 610, func() {
		dialogTitle(T("Change data directory"))
		ui.Text(modelValue(func() string {
			return f.Target
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true)).Tooltip(modelValue(func() string {
			return f.Target
		})).Selectable()
		ui.Column().Style(style.Gap(12)).Children(func() {
			ui.Radio(bindField(&f.Mode), datadir.KeepWorktrees, T("Migrate settings and history; keep worktrees in place")).Key("keep-worktrees").Disabled(modelValue(func() bool {
				return f.Busy
			}))
			ui.Radio(bindField(&f.Mode), datadir.MoveWorktrees, T("Also migrate Carrel worktrees")).Key("move-worktrees").Disabled(modelValue(func() bool {
				return f.Busy
			}))
			ui.Radio(bindField(&f.Mode), datadir.Independent, T("Use an independent data space")).Key("independent-data").Disabled(modelValue(func() bool {
				return f.Busy
			}))
		})
		ui.Text(T("Takes effect after restart. Original data stays as a backup.")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		modelShow(func() bool {
			return f.Mode == datadir.MoveWorktrees
		}, func() {
			ui.Text(T("Stop programs using these worktrees first. External worktrees stay in place.")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		})
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				})).Selectable()
			})
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			button("cancel-data", T("Cancel")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("apply-data", T("Use after restart")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(a.scheduleDataChange))
		})
	})
	if busyOpen {
		f.Open = true
	}
}
