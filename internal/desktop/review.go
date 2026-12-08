package desktop

import (
	"context"
	"path"
	"path/filepath"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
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
func (a *App) scopeBar(s *workspace.Session) {
	modelDynamic(func() string { return reviewKey(s) }, func(string) {
		modelSection(func() any { return []any{a.review.key, len(a.review.changes), len(a.git.Changes), a.changeScope} }, func() { a.scopeBarContent(s) })
	})
}

func (a *App) scopeBarContent(s *workspace.Session) {
	key := reviewKey(s)
	if a.review.key != key {
		a.loadSessionChanges()
	}
	ui.Row().Key("scope").Style(style.Height(28), style.NoShrink(true), style.Margin(2, 6, 6, 6), style.Padding(2), style.Gap(2), style.Radius(radiusControl+2), themeStyle(func() style.Attr {
		return style.Background(fg.Alpha(.045))
	})).Children(func() {
		for _, scope := range []struct{ id, name, icon string }{{"", "Working tree", "folder"}, {"session", "This session", "spark"}} {
			n := len(a.git.Changes)
			if scope.id == "session" {
				n = len(a.review.changes)
				if a.review.key != key {
					n = 0
				}
			}
			on := a.changeScope == scope.id
			e := ui.ButtonBase().Key("scope-"+scope.icon).Label(Tf("Change scope %s", T(scope.name))).Style(style.Height(24), style.Grow(1), style.Basis(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
			if scope.id == "session" {
				e.Tooltip(T("Compared with the session's starting snapshot, including committed changes"))
			} else {
				e.Tooltip(T("Uncommitted files, including staged and untracked files"))
			}
			if on {
				e.Style(themeStyle(func() style.Attr {
					return style.TextColor(fg)
				}))
			} else {
				e.Style(themeStyle(func() style.
					Attr {
					return style.Hover(

						style.TextColor(fg.Mix(muted, .3)))
				}))
			}

			id := scope.id
			e.Style(fade).Children(func() {
				// The scope chosen lies on a card that slides between them.
				if on {
					ui.Box().Key("mark").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.Radius(radiusControl), themeStyle(func() style.Attr {
						return style.Background(bgCenter)
					}), style.BorderWidth(1), themeStyle(func() style.Attr {
						return style.BorderColor(edge)
					}), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: style.RGBA(0, 0, 0, .1)}), style.ZIndex(-1), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Colors: true, Shadow: true, Match: scopeMark{}})).IgnoreInput(true)
				}
				icon(scope.icon).Style(style.Width(13), style.Height(13))
				ui.Text(T(scope.name)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.SingleLine(true))
				if n > 0 {
					col := faint
					if on {
						col = accent
					}
					ui.Textf("%d", n).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), style.TextColor(col)).ContentTransition(ui.ContentTransition{Numeric: true})
				}
			}).OnClick(modelAction(func() {
				a.changeScope = id
				if id == "session" {
					a.loadSessionChanges()
				}
			}))
		}
	})
}

func (a *App) sessionChangesView() {
	modelSection(func() any { return []any{a.review, a.state.ChangesTree} }, func() {
		r := a.review
		switch {
		case r.err != "":
			a.emptyPanel("branch", T("Couldn't read this session's changes"))
			ui.Text(r.err).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), style.Padding(12))
		case r.loading && len(r.changes) == 0:
			a.emptyPanel("refresh", T("Reading this session's changes…"))
		case len(r.changes) == 0:
			a.emptyPanel("check", T("No changes in this session yet"))
		case a.state.ChangesTree:
			a.changeTreeView("session-tree", "session", &a.sessionTree, &a.sessionList, r.changes, func(ch gitrepo.Change, indent float32) {
				ui.Row().Key(ch.Path).Style(style.Height(26), style.Padding(0, 4)).Children(func() {
					a.changeLine(ch, ch.Index, indent).OnClick(modelAction(func() { a.openSessionDiff(ch) }))
				})
			})
		default:
			indexedList(nil, func() int {
				return len(r.changes)
			}, func(i int) {
				ch := r.changes[i]
				ui.Row().Key(ch.Path).Style(style.Height(heightRow), style.Padding(0, 10)).Children(func() {
					a.changeRow(ch, ch.Index).OnClick(modelAction(func() { a.openSessionDiff(ch) }))
				})
			}).Key("session-changes").
				Style(style.Grow(1))
		}
	})
}

// changeRow is a file's status letter, name and, after it on the same
// line, its folder, which gives way first when the row is narrow.
func (a *App) changeRow(ch gitrepo.Change, status string) ui.Element {
	e := ui.ButtonBase().Key("diff").Label(Tf("Diff %s", ch.Path)).Style(style.Height(heightDense), style.Grow(1), style.MinWidth(0), style.Padding(0, 6), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	e.Style(themeStyle(func() style.Attr {
		return style.Hover(

			style.Background(fillHover))
	}))

	return e.Style(fade).Children(func() {
		a.statusLetter(status)
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Baseline)).Children(func() {
			ui.Text(filepath.Base(ch.Path)).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(240))
			if dir := filepath.Dir(ch.Path); dir != "." {
				ui.Text(dir).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), style.SingleLine(true), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.MinWidth(0))
			}
		})
	}).Tooltip(ch.Path)
}

// changeLine is a file's row in a tree: its status and name, indented
// under its folder.
func (a *App) changeLine(ch gitrepo.Change, status string, indent float32) ui.Element {
	e := ui.ButtonBase().Key("diff").Label(Tf("Diff %s", ch.Path)).Style(style.Height(24), style.Grow(1), style.MinWidth(0), style.Padding(0, 6, 0, indent+17), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover.Alpha(0))
	}))
	e.Style(themeStyle(func() style.Attr {
		return style.Hover(

			style.Background(fillHover))
	}))

	return e.Style(fade).Children(func() {
		a.statusLetter(status)
		ui.Text(path.Base(ch.Path)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
	}).Tooltip(ch.Path)
}

// statusLetter is a change's status as a letter in a narrow column:
// added green and deleted red; modified, the usual change, stays in the
// muted text so the others stand out from it.
func (a *App) statusLetter(status string) {
	col := muted
	if strings.ContainsAny(status, "A?") {
		col = green
	} else if status == "D" || status == "!" || status == "U" {
		col = red
	}
	ui.Box().Style(style.Width(12), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(status).Style(style.Font(modelValue(a.monoFont)), style.FontWeight(600), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.TextColor(col))
	})
}
