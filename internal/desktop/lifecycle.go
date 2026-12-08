package desktop

import (
	"log"

	"carrel/internal/workspace"
	"github.com/egoist/mygo"
)

// beforeQuit handles an OS session end before MyGo closes the windows.
// The OS cannot wait for a dialog. Keep drafts apart from the originals,
// including files changed by another program, and finish the writes before
// returning. UI state stays here; the worker reads only immutable snapshots.
func (a *App) beforeQuit(e *mygo.QuitEvent) {
	if !e.SessionEnding || a.sessionEnding {
		return
	}
	a.sessionEnding = true
	a.confirmOpen = false
	var drafts []workspace.Draft
	for _, d := range a.docs {
		if d.dirty() {
			drafts = append(drafts, workspace.Draft{Path: d.Path, Text: d.state.Buffer.Snapshot()})
		}
	}
	if len(drafts) == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if dir, err := a.store.SaveRecovery(drafts); err != nil {
			log.Printf("carrel: could not finish saving recovery copies in %s: %v", dir, err)
		}
	}()
	<-done
}

func (a *App) beforeClose(e *mygo.CloseEvent) {
	if a.sessionEnding || a.closeAnyway || a.unsaved() == 0 {
		return
	}
	e.PreventDefault()
	a.ask(Tf("%d files have unsaved changes. Close anyway?", a.unsaved()), func() {
		a.closeAnyway = true
		if a.win != nil {
			a.win.Close()
		}
	})
	if a.uiModel != nil {
		a.uiModel.schedule()
	}
}

func (a *App) noticeRecovery() {
	go func() {
		dir, err := a.store.RecoveryDir()
		a.post(func() {
			if err != nil {
				a.notify(Tf("Couldn't read recovery copies: %v", err))
			} else if dir != "" {
				a.notify(Tf("Unsaved edits were backed up to %s", dir))
			}
		})
	}()
}
