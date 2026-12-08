package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The inspector's panels.
const (
	panelFiles   = "files"
	panelChanges = "changes"
	panelGraph   = "graph"
)

// panelIcons are the inspector's panels, by the icon each shows.
var panelIcons = []struct{ id, name, icon string }{{panelFiles, "Files", "files"}, {panelChanges, "Changes", "changes"}, {panelGraph, "Graph", "branch"}}

func panelIndex(id string) int {
	for i, p := range panelIcons {
		if p.id == id {
			return i
		}
	}
	return 0
}

func (a *App) inspector() {
	modelSection(func() any { return []any{a.state.ActiveProject, a.root, slices.Clone(a.gitRoots)} }, func() {
		c := ui.Current()
		card(ui.Column().Key("inspector").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)), &bgSide).Children(func() {
			p := a.currentProject()
			ui.Row().Style(s.Height(heightBar), s.NoShrink(true), s.Padding(0, 2, 0, 4), s.Gap(2)).Children(func() {
				for _, panel := range panelIcons {
					id, name := panel.id, T(panel.name)
					e := ui.ButtonBase().Key(id).Label(name).Tooltip(name).Style(s.Height(heightSmall), s.Padding(0, 8, 0, 8), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.Radius(radiusControl), themeStyle(func() s.Attr {
						return s.TextColor(muted)
					}))
					e.Style(styleWhen(func() bool { return a.panel == id }, func() s.Attr { return s.TextColor(fg) }),
						styleWhen(func() bool { return a.panel != id }, func() s.Attr { return s.Hover(s.TextColor(fg), s.Background(fillHover)) }))

					e.Style(fade).Children(func() {
						modelShow(func() bool {
							return a.panel == id
						}, func() {
							mark := ui.Box().Key("mark").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Radius(radiusControl), themeStyle(func() s.Attr {
								return s.Background(bgCenter)
							}), s.BorderWidth(1), themeStyle(func() s.Attr {
								return s.BorderColor(edge)
							}), s.ZIndex(-1), ui.Animate(&ui.Transition{Animation: slide, Position: true, Size: true, Colors: true, Shadow: true, Match: panelMark{}})).IgnoreInput(true)
							if !dark {
								mark.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(15, 23, 42, .06)}))
							}
						})
						icon(panel.icon).Style(s.Width(15), s.Height(15))
						modelShow(func() bool {
							return id == panelChanges && len(a.git.Changes) > 0
						}, func() {
							ui.Text(modelValue(func() string { return fmt.Sprint(len(a.git.Changes)) })).Style(themeStyle(func() s.Attr {
								return s.FontSize(textMicro)
							}), themeStyle(func() s.Attr {
								return s.TextColor(accentInk)
							})).ContentTransition(ui.ContentTransition{Numeric: true})
						})
					}).OnClick(modelAction(func() { a.panel = id }))
				}
				ui.Spacer()
				modelShow(func() bool {
					return a.panel == panelFiles && p != nil
				}, func() {
					iconButton("new-file", "file-plus", T("New file")).Style(s.Width(heightSmall), s.Height(heightSmall)).OnClick(modelAction(func() { a.newHere(false) }))
					iconButton("new-folder", "folder-plus", T("New folder")).Style(s.Width(heightSmall), s.Height(heightSmall)).OnClick(modelAction(func() { a.newHere(true) }))
				})
				modelShow(func() bool {
					return a.panel == panelChanges && p != nil || a.panel == panelGraph && a.commit != nil
				}, func() {
					modelDynamic(func() bool { return a.state.ChangesTree }, func(bool) {
						ic, label := "tree", T("Group by folder")
						if a.state.ChangesTree {
							ic, label = "list", T("Show as a list")
						}
						iconButton("change-layout", ic, label).Style(s.Width(heightSmall), s.Height(heightSmall)).OnClick(modelAction(func() {
							a.state.ChangesTree = !a.state.ChangesTree
							a.save()
						}))
					})
				})
				modelShow(func() bool { return a.panel == panelGraph && a.commit == nil && p != nil }, a.graphActions)
				iconButton("refresh", "refresh", T("Refresh")+" · "+shortcut("R")).Style(s.Width(heightSmall), s.Height(heightSmall)).OnClick(modelAction(func() { a.fsearch.stale = true; a.refresh() }))
			})
			if p == nil {
				a.emptyPanel("folder", T("Project files show here"))
				return
			}
			modelShow(func() bool { return a.panel != panelFiles && len(a.gitRoots) > 1 }, func() { a.repoSelect(*p) })
			host := ui.Box().Key("panel").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.ClipX))
			previous := a.panel
			panelKey := modelValue(func() string { return a.panel })
			host.Children(func() {
				ui.DynamicOn(panelKey.Get, func(id string) {
					dir := float32(0)
					if previous != id {
						dir = 1
						if panelIndex(id) < panelIndex(previous) {
							dir = -1
						}
					}
					previous = id
					enter, exit := s.Of(s.Opacity(0), s.X(18*dir)), s.Of(s.Opacity(0), s.X(-12*dir))
					if ui.Untrack(c.Preferences).ReduceMotion {
						enter, exit = s.Opacity(0), s.Opacity(0)
					}
					ui.Column().Key("panel-"+id).Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Enter(enter), s.Exit(exit), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: easeFluid}, ExitDuration: 150 * time.Millisecond, ExitEase: easeFluid, Opacity: true, Pose: true})).Children(func() {
						switch id {
						case panelChanges:
							a.changesView()
						case panelGraph:
							a.graphView()
						default:
							a.filesView()
						}
					})
				})
			})

			a.branchLine()
		})
	})
}

// branchLine is where the project's Git stands: the branch, how far it is
// from its upstream, and how many files changed.
func (a *App) branchLine() {
	modelSection(func() any { return []any{a.git.Branch, a.loading, a.gitError, len(a.git.Changes), a.root} }, func() {
		name, sync := a.statusText(), ""
		if a.git.Branch != "" && !a.loading && a.gitError == "" {
			name, sync = branchParts(a.git.Branch)
		}
		paneBar("branch-line").Style(s.Gap(6)).Children(func() {
			// Where the sidebar's buttons have their icons.
			icon("branch").Style(s.Width(14), s.Height(14), s.Margin(0, 0, 0, 6), themeStyle(func() s.Attr {
				return s.TextColor(faint)
			}))

			ui.Text(name).Style(s.Font(modelValue(a.monoFont)), themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(modelValue(func() string {
				return a.git.Branch
			}))
			if sync != "" {
				ui.Text(sync).Style(s.Font(modelValue(a.monoFont)), themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(faint)
				}), s.SingleLine(true), s.NoShrink(true))
			}
			if n := len(a.git.Changes); n > 0 {
				ui.Textf("±%d", n).Style(s.Font(modelValue(a.monoFont)), themeStyle(func() s.Attr {
					return s.FontSize(textSmall)
				}), themeStyle(func() s.Attr {
					return s.TextColor(faint)
				}), s.NoShrink(true))
			}
		})
	})
}

// branchParts splits Git's branch line, "main...origin/main [ahead 1,
// behind 2]", into the branch and arrows for ahead and behind.
func branchParts(line string) (name, sync string) {
	name, rest, _ := strings.Cut(line, " [")
	name, _, _ = strings.Cut(name, "...")
	rest = strings.TrimSuffix(rest, "]")
	for _, part := range strings.Split(rest, ", ") {
		if n, ok := strings.CutPrefix(part, "ahead "); ok {
			sync += "↑" + n + " "
		} else if n, ok := strings.CutPrefix(part, "behind "); ok {
			sync += "↓" + n + " "
		}
	}
	return name, strings.TrimSpace(sync)
}

func (a *App) emptyPanel(ic, text string) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(20)).Children(func() {
		emptyIcon(ic, muted)
		ui.Text(text).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}), s.TextAlign(s.Center))
	})
}

// emptyIcon is the icon of an empty or problem state, on a soft tile.
func emptyIcon(ic string, col s.Color) {
	ui.Box().Style(s.Width(44), s.Height(44), s.Radius(radiusDialog), themeStyle(func() s.Attr {
		return s.Background(bgRaised.Alpha(.7))
	}), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon(ic).Style(s.Width(20), s.Height(20), s.TextColor(col)) })
}

func (a *App) changesView() {
	modelSection(func() any {
		return []any{a.root, a.gitError, a.loading && len(a.git.Changes) == 0, a.reviewSession(), a.changeScope}
	}, func() {
		scoped := a.reviewSession()
		if scoped != nil {
			a.scopeBar(scoped)
			if a.changeScope == "session" {
				a.sessionChangesView()
				return
			}
		} else {
			a.changeScope = ""
		}
		if a.loading && len(a.git.Changes) == 0 {
			a.emptyPanel("refresh", T("Reading changes…"))
			return
		}
		if a.gitError != "" {
			title, detail := gitProblem(a.gitError)
			a.problemPanel("branch", title, detail, nil)
			return
		}
		a.changesToolbar()
		a.worktreeChangesView()
		a.commitComposer()
	})
}

func (a *App) worktreeChangesView() {
	modelSection(func() any { return len(a.git.Changes) == 0 }, func() {
		if len(a.git.Changes) == 0 {
			a.emptyPanel("check", T("Nothing changed"))
			return
		}
		a.groupedChanges()
	})
}

// graphColor is a lane's color in the palette in use.
func graphColor(i int) s.Color {
	colors := []s.Color{accent, green, yellow, s.Hex("#b77fd0"), s.Hex("#4e9fd6"), red}
	return colors[i%len(colors)]
}

func (a *App) graphView() {
	if a.graphStale && !a.loading {
		a.loadGit()
	}
	// A commit opens sliding in from the right; the graph comes back from
	// the left.
	slideIn := func(key string, x float32, fn func()) {
		ui.Column().Key(key).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Style(s.Of(s.Enter(s.Opacity(0), s.X(x)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}))).Children(fn)
	}
	modelSection(func() any { return []any{a.commit, len(a.graph) > 0, a.gitError, a.loading && len(a.graph) == 0} }, func() {
		if a.commit != nil {
			slideIn("commit-view", 24, func() { a.commitPanel(a.commit) })
			return
		}
		if len(a.graph) > 0 && a.gitError == "" {
			slideIn("graph-view", -24, func() { a.graphList() })
			return
		}
		switch {
		case a.loading:
			a.emptyPanel("refresh", T("Reading commits…"))
		case a.gitError != "":
			title, detail := gitProblem(a.gitError)
			a.problemPanel("branch", title, detail, nil)
		default:
			a.emptyPanel("branch", T("No commits yet"))
		}
	})
}

// refChip is a name pointing at a commit, tinted by kind: the branch
// checked out in the primary, other branches green, tags yellow, remotes'
// outlined.
func refChip(key int, r gitrepo.Ref) {
	col, glyph := green, "branch"
	switch r.Kind {
	case gitrepo.RefHead:
		col = accentInk
	case gitrepo.RefTag:
		col, glyph = yellow, "tag"
	case gitrepo.RefRemote:
		col, glyph = muted, "cloud"
	case gitrepo.RefOther:
		col, glyph = muted, ""
	}
	chip := ui.Row().Key(key).Style(s.Height(18), s.Padding(0, 6, 0, 5), s.Gap(4), s.Radius(radiusSmall), s.NoShrink(true), s.TextColor(col)).Tooltip(r.Name)
	if r.Kind == gitrepo.RefRemote || r.Kind == gitrepo.RefOther {
		chip.Style(s.BorderWidth(1), themeStyle(func() s.Attr {
			return s.BorderColor(edge)
		}))
	} else {
		chip.Style(s.Background(col.Alpha(.12)))
	}
	chip.Children(func() {
		if glyph != "" {
			icon(glyph).Style(s.Width(10), s.Height(10))
		}
		t := ui.Text(r.Name).Style(themeStyle(func() s.Attr {
			return s.FontSize(textMicro)
		}), s.SingleLine(true))
		if r.Kind == gitrepo.RefHead {
			t.Style(s.FontWeight(600))
		}
	})
}

func (a *App) drawGraph(p *ui.Painter, r ui.Rect, row gitrepo.GraphRow, index int, swell float32) {
	x := func(l int) float32 { return r.X + 9 + float32(l)*18 }
	// The node sits level with the subject and hash, whether or not a
	// line of names follows them.
	mid := r.Y + min(r.H/2, 25)
	span := r.Y + r.H - mid
	if index > 0 {
		for _, e := range a.graph[index-1].Edges {
			col := graphColor(e.Color)
			path := (&ui.Path{}).MoveTo(x(e.To), r.Y).LineTo(x(e.To), mid)
			p.StrokePath(path, 2, col)
		}
	}
	for _, e := range row.Edges {
		col := graphColor(e.Color)
		path := (&ui.Path{}).MoveTo(x(e.From), mid)
		if e.From == e.To {
			path.LineTo(x(e.To), r.Y+r.H)
		} else {
			path.CubeTo(x(e.From), mid+span*.6, x(e.To), mid+span*.4, x(e.To), r.Y+r.H)
		}
		p.StrokePath(path, 2, col)
	}
	// A commit is a dot, a merge a ring; each sits in a gap of the ground
	// that parts it from its lines.
	col := graphColor(row.Color)
	cx := x(row.Lane)
	radius := float32(4) + swell*1.5
	merge := len(row.Commit.Parents) > 1
	if merge {
		radius += 1.5
	}
	if swell > 0 {
		p.FillPath((&ui.Path{}).Circle(cx, mid, radius+4*swell), col.Alpha(.18*swell))
	}
	p.FillPath((&ui.Path{}).Circle(cx, mid, radius+2), bgSide)
	p.FillPath((&ui.Path{}).Circle(cx, mid, radius), col)
	if merge {
		p.FillPath((&ui.Path{}).Circle(cx, mid, radius-2.2), bgSide)
	}
}

// repoSelect chooses the repository the Git panels show, among the
// project's folders and those right under a folder in no repository.
func (a *App) repoSelect(p workspace.Project) {
	labels := make([]string, len(a.gitRoots))
	for i, r := range a.gitRoots {
		labels[i] = filepath.Base(r)
		if !slices.ContainsFunc(p.Roots(), func(root string) bool { return workspace.SamePath(root, r) }) {
			labels[i] = filepath.Base(filepath.Dir(r)) + "/" + labels[i]
		}
		if workspace.SamePath(r, a.root) {
			a.gitChoice = labels[i]
		}
	}
	dropdown("git-root", &a.gitChoice, labels).Label(T("Git folder")).Style(s.Height(heightRow), themeStyle(func() s.Attr {
		return s.FontSize(textSmall)
	}), s.Margin(4, 4, 6, 4)).OnChange(modelAction(func() {
		if i := slices.Index(labels, a.gitChoice); i >= 0 {
			a.root = a.gitRoots[i]
			a.rememberRepo(p, a.root)
			a.gitTop = ""
			a.reviewRequest++
			a.review = sessionChanges{}
			a.git, a.graph, a.commit, a.gitError = gitrepo.Status{}, nil, nil, ""
			a.graphUI.scope, a.graphUI.query = "", ""
			a.loadGit()
		}
	}))
}

// rememberRepo keeps the repository chosen for p's checkout, for when the
// project shows again, after a restart too; its main folder is the default.
func (a *App) rememberRepo(p workspace.Project, root string) {
	key := workspace.CheckoutKey(p.ID, p.Worktree)
	if workspace.SamePath(root, p.Root) {
		delete(a.state.GitRepos, key)
	} else {
		if a.state.GitRepos == nil {
			a.state.GitRepos = map[string]string{}
		}
		a.state.GitRepos[key] = root
	}
	a.save()
}
