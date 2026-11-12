package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"agentdesk/internal/gitrepo"
	"agentdesk/internal/workspace"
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

func (a *App) loadSessionChanges() {
	s := a.reviewSession()
	if s == nil {
		return
	}
	key := s.ID + ":" + s.Baseline
	if a.review.key != key {
		a.review = sessionChanges{key: key}
	}
	a.review.loading = true
	a.reviewRequest++
	req, root, base := a.reviewRequest, s.BaselineRoot, s.Baseline
	go func() {
		changes, now, err := gitrepo.ChangedSince(a.ctx, root, base)
		a.post(func() {
			if req != a.reviewRequest {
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
	a.openDocument(path, filepath.Base(ch.Path)+" · 此会话", baseText(s.BaselineRoot, s.Baseline, ch))
}

// reviewChanges opens the change panel on a session's own changes.
func (a *App) reviewChanges(id string) {
	a.selectSession(id)
	a.panel = "变更"
	a.showRight = true
	a.focusMode = false
	a.changeScope = "session"
	a.loadSessionChanges()
}

// scopeBar switches the change panel between the working tree and the
// changes of the session in front.
func (a *App) scopeBar(c *ui.Context, s *workspace.Session) {
	key := s.ID + ":" + s.Baseline
	if a.changeScope == "session" && a.review.key != key && !a.review.loading {
		a.loadSessionChanges()
	}
	ui.Row(c.Key("scope")).Height(28).Margin(10, 10, 4, 10).Padding(2).Gap(2).Radius(8).Background(bgRaised.Alpha(.6)).Children(func() {
		for _, scope := range []struct{ id, name string }{{"", "工作区"}, {"session", "此会话"}} {
			n := len(a.git.Changes)
			if scope.id == "session" {
				n = len(a.review.changes)
			}
			label := scope.name
			if n > 0 && (scope.id == "" || a.review.key == key) {
				label = fmt.Sprintf("%s %d", scope.name, n)
			}
			e := ui.ButtonBase(c.Key("scope-" + scope.name)).Label("变更范围 " + scope.name).Grow(1).Basis(0).Center().Radius(6).TextColor(muted).Background(bgCenter.Alpha(0))
			if a.changeScope == scope.id {
				e.Background(bgCenter).TextColor(fg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .12))
			}
			id := scope.id
			e.Transition(fade).Children(func() { ui.Text(c, label).FontSize(11) }).OnClick(func() {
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
		a.emptyPanel(c, "branch", "无法读取此会话的改动")
		ui.Text(c, r.err).FontSize(10).TextColor(muted).Padding(12)
	case r.loading && len(r.changes) == 0:
		a.emptyPanel(c, "refresh", "读取改动…")
	case len(r.changes) == 0:
		a.emptyPanel(c, "check", "此会话还没有改动")
	default:
		ui.List(c.Key("session-changes"), nil, len(r.changes), func(i int) {
			ch := r.changes[i]
			ui.Row(c.Key(ch.Path)).Height(42).Padding(0, 10).Children(func() {
				a.changeRow(c, ch, ch.Index).OnClick(func() { a.openSessionDiff(ch) })
			})
		}).Grow(1)
	}
}

// changeRow is a file's status letter, name and folder.
func (a *App) changeRow(c *ui.Context, ch gitrepo.Change, status string) ui.Element {
	e := ui.ButtonBase(c.Key("diff")).Label("差异 "+ch.Path).Grow(1).MinWidth(0).Padding(4, 6).Gap(9).Radius(6).Background(hover.Alpha(0))
	if e.Hovered() {
		e.Background(hover)
	}
	return e.Transition(fade).Children(func() {
		col := yellow
		if strings.ContainsAny(status, "A?") {
			col = green
		} else if status == "D" {
			col = red
		}
		ui.Box(c).Size(18, 18).Radius(4).Center().Background(col.Alpha(.14)).Shrink(0).Children(func() {
			ui.Text(c, status).Font(a.monoFont()).Bold().FontSize(11).TextColor(col)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, filepath.Base(ch.Path)).FontSize(12).SingleLine()
			if dir := filepath.Dir(ch.Path); dir != "." {
				ui.Text(c, dir).FontSize(10).SingleLine().TextColor(faint)
			}
		})
	})
}
