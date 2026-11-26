package desktop

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// An agent's changes are what differs from a snapshot of its repository
// taken when the agent started; the person's earlier edits are not among them.

type baseline struct{ Root, Tree string }

// takeBaseline snapshots the repository an agent starts in, for its session.
func (a *App) takeBaseline(id string, l *liveSession, cwd string) {
	pid := l.Detected.PID
	l.baseline = baseline{}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		root, err := gitrepo.Toplevel(ctx, cwd)
		if err != nil {
			return
		}
		tree, err := gitrepo.Snapshot(ctx, root)
		if err != nil {
			return
		}
		a.post(func() {
			if a.live[id] != l || l.Detected.PID != pid {
				return
			}
			l.baseline = baseline{root, tree}
			a.applyBaseline(l)
		})
	}()
}

// applyBaseline gives the session the terminal is bound to its run's snapshot.
func (a *App) applyBaseline(l *liveSession) {
	s := a.state.Session(l.SessionID)
	if s == nil || l.baseline.Tree == "" || s.Baseline == l.baseline.Tree {
		return
	}
	s.Baseline, s.BaselineRoot = l.baseline.Tree, l.baseline.Root
	a.save()
	if a.changeScope == "session" {
		a.loadSessionChanges()
	}
}

// reviewSession is the session whose changes the panel can show: the one in
// front, or bound to the terminal in front.
func (a *App) reviewSession() *workspace.Session {
	id := a.state.ActiveSession
	if l := a.live[id]; l != nil && l.SessionID != "" {
		id = l.SessionID
	}
	if s := a.state.Session(id); s != nil && s.Baseline != "" {
		if a.gitTop != "" && !workspace.SamePath(a.gitTop, s.BaselineRoot) && !workspace.SamePath(a.root, s.BaselineRoot) {
			return nil
		}
		return s
	}
	return nil
}

type sessionChanges struct {
	key     string // session and baseline they belong to
	changes []gitrepo.Change
	now     string
	err     string
	loading bool
}

func reviewKey(s *workspace.Session) string {
	return s.ID + ":" + s.Baseline + ":" + s.BaselineRoot
}

func (a *App) loadSessionChanges() {
	if a.reviewCancel != nil {
		a.reviewCancel()
		a.reviewCancel = nil
	}
	s := a.reviewSession()
	if s == nil {
		a.reviewRequest++
		a.review = sessionChanges{}
		return
	}
	key := reviewKey(s)
	if a.review.key != key {
		a.review = sessionChanges{key: key}
	}
	a.review.loading = true
	a.reviewRequest++
	req, root, base := a.reviewRequest, s.BaselineRoot, s.Baseline
	ctx, cancel := context.WithCancel(a.ctx)
	a.reviewCancel = cancel
	go func() {
		defer cancel()
		changes, now, err := gitrepo.ChangedSince(ctx, root, base)
		a.post(func() {
			if current := a.reviewSession(); req != a.reviewRequest || current == nil || reviewKey(current) != key {
				return
			}
			a.review = sessionChanges{key: key, changes: changes, now: now}
			if err != nil {
				a.review.err = err.Error()
			}
		})
	}()
}

// openSessionDiff shows a file's changes since the session's agent
// started, the file as it is now and editable.
func (a *App) openSessionDiff(ch gitrepo.Change) {
	s := a.reviewSession()
	if s == nil {
		return
	}
	path := filepath.Join(s.BaselineRoot, filepath.FromSlash(ch.Path))
	a.openDocument(path, filepath.Base(ch.Path)+" · "+T("This session"), baseText(s.BaselineRoot, s.Baseline, ch))
}

// reviewChanges opens the change panel on a session's own changes.
func (a *App) reviewChanges(id string) {
	a.selectSession(id)
	a.panel = panelChanges
	a.showRight = true
	a.focusMode = false
	a.changeScope = "session"
	a.loadSessionChanges()
}

// scopeBar switches the change panel between the working tree and the
// changes of the session in front.
func (a *App) scopeBar(c *ui.Context, s *workspace.Session) {
	key := reviewKey(s)
	if a.review.key != key {
		a.loadSessionChanges()
	}
	ui.Row(c.Key("scope")).Height(28).Shrink(0).Margin(2, 6, 6, 6).Padding(2).Gap(2).Radius(radiusControl + 2).Background(fg.Alpha(.045)).Children(func() {
		for _, scope := range []struct{ id, name, icon string }{{"", "Working tree", "folder"}, {"session", "This session", "spark"}} {
			n := len(a.git.Changes)
			if scope.id == "session" {
				n = len(a.review.changes)
				if a.review.key != key {
					n = 0
				}
			}
			on := a.changeScope == scope.id
			e := ui.ButtonBase(c.Key("scope-" + scope.icon)).Label(Tf("Change scope %s", T(scope.name))).Height(24).Grow(1).Basis(0).Center().Gap(6).Radius(radiusControl).TextColor(muted)
			if scope.id == "session" {
				e.Tooltip(T("Compared with the session's starting snapshot, including committed changes"))
			} else {
				e.Tooltip(T("Uncommitted files, including staged and untracked files"))
			}
			if on {
				e.TextColor(fg)
			} else if e.Hovered() {
				e.TextColor(fg.Mix(muted, .3))
			}
			id := scope.id
			e.Transition(fade).Children(func() {
				// The scope chosen lies on a card that slides between them.
				if on {
					ui.Box(c.Key("mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(radiusControl).Background(bgCenter).Border(1, edge).
						Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .1)).IgnoreInput(true).ZIndex(-1).Transition(ui.ElementTransition{Animation: &slide, Match: scopeMark{}})
				}
				icon(c, scope.icon).Size(13, 13)
				ui.Text(c, T(scope.name)).FontSize(textSmall).SingleLine()
				if n > 0 {
					col := faint
					if on {
						col = accent
					}
					ui.Textf(c, "%d", n).FontSize(textMicro).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
				}
			}).OnClick(func() {
				a.changeScope = id
				if id == "session" {
					a.loadSessionChanges()
				}
			})
		}
	})
}

func (a *App) sessionChangesView(c *ui.Context) {
	r := a.review
	switch {
	case r.err != "":
		a.emptyPanel(c, "branch", T("Couldn't read this session's changes"))
		ui.Text(c, r.err).FontSize(textMicro).TextColor(muted).Padding(12)
	case r.loading && len(r.changes) == 0:
		a.emptyPanel(c, "refresh", T("Reading this session's changes…"))
	case len(r.changes) == 0:
		a.emptyPanel(c, "check", T("No changes in this session yet"))
	case a.state.ChangesTree:
		a.changeTreeView(c, "session-tree", "session", &a.sessionTree, &a.sessionList, r.changes, func(ch gitrepo.Change, indent float32) {
			ui.Row(c.Key(ch.Path)).Height(26).Padding(0, 4).Children(func() {
				a.changeLine(c, ch, ch.Index, indent).OnClick(func() { a.openSessionDiff(ch) })
			})
		})
	default:
		ui.List(c.Key("session-changes"), nil, len(r.changes), func(i int) {
			ch := r.changes[i]
			ui.Row(c.Key(ch.Path)).Height(heightRow).Padding(0, 10).Children(func() {
				a.changeRow(c, ch, ch.Index).OnClick(func() { a.openSessionDiff(ch) })
			})
		}).Grow(1)
	}
}

// changeRow is a file's status letter, name and, after it on the same
// line, its folder, which gives way first when the row is narrow.
func (a *App) changeRow(c *ui.Context, ch gitrepo.Change, status string) ui.Element {
	e := ui.ButtonBase(c.Key("diff")).Label(Tf("Diff %s", ch.Path)).Height(heightDense).Grow(1).MinWidth(0).Padding(0, 6).Gap(8).Radius(radiusControl).Background(fillHover.Alpha(0))
	if e.Hovered() {
		e.Background(fillHover)
	}
	return e.Transition(fade).Children(func() {
		a.statusLetter(c, status)
		ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, filepath.Base(ch.Path)).FontSize(textBody).SingleLine().Shrink(0).MaxWidth(240)
			if dir := filepath.Dir(ch.Path); dir != "." {
				ui.Text(c, dir).FontSize(textSmall).SingleLine().TextColor(faint).MinWidth(0)
			}
		})
	}).Tooltip(ch.Path)
}

// changeLine is a file's row in a tree: its status and name, indented
// under its folder.
func (a *App) changeLine(c *ui.Context, ch gitrepo.Change, status string, indent float32) ui.Element {
	e := ui.ButtonBase(c.Key("diff")).Label(Tf("Diff %s", ch.Path)).Height(24).Grow(1).MinWidth(0).Padding(0, 6, 0, indent+17).Gap(8).Radius(radiusControl).Background(fillHover.Alpha(0))
	if e.Hovered() {
		e.Background(fillHover)
	}
	return e.Transition(fade).Children(func() {
		a.statusLetter(c, status)
		ui.Text(c, path.Base(ch.Path)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
	}).Tooltip(ch.Path)
}

// statusLetter is a change's status as a letter in a narrow column:
// added green and deleted red; modified, the usual change, stays in the
// muted text so the others stand out from it.
func (a *App) statusLetter(c *ui.Context, status string) {
	col := muted
	if strings.ContainsAny(status, "A?") {
		col = green
	} else if status == "D" || status == "!" || status == "U" {
		col = red
	}
	ui.Box(c).Width(12).Center().Shrink(0).Children(func() {
		ui.Text(c, status).Font(a.monoFont()).FontWeight(600).FontSize(textSmall).TextColor(col)
	})
}
