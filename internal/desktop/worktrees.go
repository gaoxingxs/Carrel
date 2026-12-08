package desktop

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/datadir"
	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type worktreeForm struct {
	Open, Loading, Busy                          bool
	ProjectID, Root, Common, Branch, Base, Error string
	Mode                                         int
	// Local and Remote are the repository's branches, newest first.
	Local, Remote []string
	Trees         []gitrepo.Worktree
	List          listView
	Request       uint64
}

type checkoutKey struct{ project, cwd string }

// currentProject is the selected checkout's view of the project. It is
// cached on selection, so drawing frames neither stats paths nor remaps them.
func (a *App) currentProject() *workspace.Project {
	if a.worktreeProject != nil && a.worktreeProject.ID == a.state.ActiveProject {
		return a.worktreeProject
	}
	return a.sessionProject(a.state.ActiveProject)
}

func (a *App) setWorktreeProject() {
	a.worktreeProject = nil
	if p := a.state.Project(a.state.ActiveProject); p != nil && p.Worktree != "" {
		fallback := workspace.Worktree{ProjectID: p.ID, Path: p.Worktree, Source: p.Root}
		if w := a.state.Worktree(p.ID, p.Worktree); w != nil {
			copy := workspace.InWorktree(*p, *w)
			a.worktreeProject = &copy
		} else {
			// A stale state must never silently send new work to main.
			copy := workspace.InWorktree(*p, fallback)
			a.worktreeProject = &copy
		}
	}
}

func (a *App) openWorktrees() {
	a.openProjectWorktrees(a.state.ActiveProject)
}

func (a *App) openProjectWorktrees(project string) {
	p := a.state.Project(project)
	if p == nil || a.worktrees.Busy {
		return
	}
	base := "HEAD"
	if w := a.state.Worktree(p.ID, p.Worktree); w != nil && w.Branch != "" {
		base = w.Branch
	}
	a.worktrees = worktreeForm{Open: true, ProjectID: p.ID, Root: p.Root, Base: base, Request: a.worktrees.Request + 1}
	a.readWorktrees()
}

func (a *App) readWorktrees() {
	f := &a.worktrees
	if f.Loading || f.Busy {
		return
	}
	f.Loading, f.Error = true, ""
	f.Request++
	req, root, project := f.Request, f.Root, f.ProjectID
	go func() {
		trees, err := gitrepo.Worktrees(a.ctx, root)
		_, common, dirErr := gitrepo.GitDirs(a.ctx, root)
		if err == nil {
			err = dirErr
		}
		// The branches only fill the pickers: without them, names are typed.
		local, remote, _ := gitrepo.Branches(a.ctx, root)
		a.post(func() {
			if req != a.worktrees.Request || project != a.worktrees.ProjectID {
				return
			}
			a.worktrees.Loading = false
			if err != nil {
				a.worktrees.Error = err.Error()
				return
			}
			a.worktrees.Trees, a.worktrees.Common = trees, common
			a.worktrees.Local, a.worktrees.Remote = local, remote
			a.rememberWorktrees(project, root, common, trees)
		})
	}()
}

func (a *App) rememberWorktrees(project, source, common string, trees []gitrepo.Worktree) {
	p := a.state.Project(project)
	if p == nil || !workspace.SamePath(p.Root, source) {
		return
	}
	changed := false
	if a.mainBranches == nil {
		a.mainBranches = map[string]string{}
	}
	for i := range a.state.Worktrees {
		w := &a.state.Worktrees[i]
		if w.ProjectID != project {
			continue
		}
		missing := !slices.ContainsFunc(trees, func(t gitrepo.Worktree) bool { return workspace.SamePath(t.Path, w.Path) && !t.Prunable })
		if w.Missing != missing {
			w.Missing = missing
			changed = true
		}
	}
	for _, tree := range trees {
		if workspace.SamePath(tree.Path, p.Root) && a.mainBranches[project] != tree.Branch {
			a.mainBranches[project] = tree.Branch
			a.checkoutGroups = nil
		}
		if tree.Bare || workspace.SamePath(tree.Path, p.Root) {
			continue
		}
		if w := a.state.Worktree(project, tree.Path); w != nil {
			if w.Branch != tree.Branch {
				w.Branch = tree.Branch
				changed = true
			}
		} else {
			a.state.Worktrees = append(a.state.Worktrees, workspace.Worktree{ProjectID: project, Path: tree.Path, Source: source, Common: common, Branch: tree.Branch, Missing: tree.Prunable})
			changed = true
		}
	}
	if changed {
		a.worktreeContexts = nil
		a.checkoutGroups = nil
		a.setWorktreeProject()
		a.mergeCatalog()
		if s := a.terminalInfo(a.state.ActiveSession); s != nil && s.ProjectID == project {
			a.followWorktree(project, s.Cwd)
		}
	}
	// Another tool (git worktree remove, a merge script) took the folder.
	if a.leaveMissingWorktree(p) {
		changed = true
	}
	if changed {
		a.save()
	}
}

// leaveMissingWorktree selects the main checkout in place of a worktree
// whose folder is gone, as removing it in Carrel does: new terminals then
// start in a folder that exists, in view, while the worktree's own sessions
// still fail on resume. It reports whether the selection changed.
func (a *App) leaveMissingWorktree(p *workspace.Project) bool {
	if p.Worktree == "" {
		return false
	}
	if w := a.state.Worktree(p.ID, p.Worktree); w == nil || !w.Missing {
		return false
	}
	if p.ID == a.state.ActiveProject {
		a.chooseWorktree(p.ID, "")
	} else {
		p.Worktree = ""
	}
	return p.Worktree == ""
}

// workProject uses the last background discovery result; no disk I/O on UI.
func (a *App) workProject() *workspace.Project {
	if p := a.state.Project(a.state.ActiveProject); p != nil && p.Worktree != "" {
		if a.leaveMissingWorktree(p) {
			a.notify(T("The worktree folder was already gone"))
			a.save()
		}
	}
	return a.currentProject()
}

// withWorkProject validates the selected folder off-thread before a launch.
// Ignore a late result when the person has switched to a different checkout.
func (a *App) withWorkProject(ready func(*workspace.Project)) {
	p := a.state.Project(a.state.ActiveProject)
	if p == nil || p.Worktree == "" {
		ready(a.workProject())
		return
	}
	id, path := p.ID, p.Worktree
	go func() {
		_, err := os.Stat(path)
		a.post(func() {
			p := a.state.Project(id)
			if p == nil || a.state.ActiveProject != id || p.Worktree != path {
				return
			}
			if errors.Is(err, fs.ErrNotExist) {
				if w := a.state.Worktree(id, path); w != nil {
					w.Missing = true
					a.worktreeContexts, a.checkoutGroups = nil, nil
				}
			}
			ready(a.workProject())
		})
	}()
}

func (a *App) chooseWorktree(project, path string) {
	p := a.state.Project(project)
	if p == nil || a.worktrees.Busy {
		return
	}
	if workspace.SamePath(p.Root, path) {
		path = ""
	}
	if path != "" && a.state.Worktree(project, path) == nil {
		return
	}
	p.Worktree = path
	if a.viewCheckout == (checkoutKey{project, path}) {
		return
	}
	a.selectProject(project)
}

// followWorktree changes the file/Git context when a session is selected,
// keeping its original checkout even after another workspace was selected.
func (a *App) followWorktree(project, cwd string) {
	if workspace.IsGeneralProject(project) {
		a.selectGeneralProject()
		return
	}
	p := a.state.Project(project)
	if p == nil {
		return
	}
	path := a.state.WorktreeFor(project, cwd)
	delete(a.checkoutCollapsed, checkoutKey{project, path})
	if path == p.Worktree && project == a.state.ActiveProject {
		return
	}
	p.Worktree = path
	a.selectProject(project)
}

func legacyWorktreeParent(root string) string {
	return filepath.Join(filepath.Dir(root), ".carrel-worktrees", storeKey(root))
}

func worktreeParent(data, root string) string {
	return filepath.Join(data, "worktrees", storeKey(root))
}

// prepareWorktreeParent runs off the UI thread. Remember the resolved parent
// so later settings changes do not grant ownership of another directory.
func prepareWorktreeParent(data, root string) (string, error) {
	data, err := filepath.Abs(data)
	if err != nil {
		return "", err
	}
	data, err = filepath.EvalSymlinks(data)
	if err != nil {
		return "", err
	}
	source, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	parent := worktreeParent(data, root)
	if workspace.Within(source, parent) {
		return "", errors.New(T("Keep the data directory outside the repository before creating worktrees"))
	}
	if err = os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	actual, err := filepath.EvalSymlinks(parent)
	if err == nil && !workspace.SamePath(actual, parent) {
		err = errors.New(T("The worktree path changed; refresh worktrees"))
	}
	return actual, err
}

func checkManagedWorktree(w workspace.Worktree) error {
	parent := w.ManagedParent
	if parent == "" {
		parent = legacyWorktreeParent(w.Source)
	}
	if !w.Managed || !filepath.IsAbs(parent) || !workspace.SamePath(filepath.Dir(w.Path), parent) || !terminalID.MatchString(filepath.Base(w.Path)) {
		return errors.New(T("The worktree path changed; refresh worktrees"))
	}
	actual, err := filepath.EvalSymlinks(parent)
	if err == nil && !workspace.SamePath(actual, parent) {
		err = errors.New(T("The worktree path changed; refresh worktrees"))
	}
	return err
}

func (a *App) createWorktree() {
	f := a.worktrees
	if a.worktreeLaunchBlocked() || f.Loading || f.Common == "" {
		return
	}
	a.worktrees.Busy, a.worktrees.Error = true, ""
	a.worktrees.Request++
	data := a.store.Dir
	go func() {
		// Creating from a subfolder would silently change what "Main" means.
		top, err := gitrepo.Run(a.ctx, f.Root, "rev-parse", "--show-toplevel")
		if err == nil && !workspace.SamePath(strings.TrimSpace(top), f.Root) {
			err = errors.New(T("Choose the repository root as the project's main folder"))
		}
		var base, parent, path string
		if err == nil {
			parent, err = prepareWorktreeParent(data, f.Root)
			path = filepath.Join(parent, workspace.ID())
		}
		if err == nil {
			base, err = gitrepo.AddWorktree(a.ctx, f.Root, path, f.Branch, f.Base, f.Mode == 1)
		}
		a.post(func() {
			a.worktrees.Busy = false
			if err != nil {
				a.worktrees.Error = err.Error()
				return
			}
			if p := a.state.Project(f.ProjectID); p == nil || !workspace.SamePath(p.Root, f.Root) {
				a.notify(T("Worktree created; its files are kept"))
				return
			}
			record := workspace.Worktree{ProjectID: f.ProjectID, Path: path, Source: f.Root, Common: f.Common, Branch: strings.TrimSpace(f.Branch), Base: base, Managed: true, ManagedParent: parent}
			if f.Mode != 1 {
				record.CreatedBranch = record.Branch
			}
			if w := a.state.Worktree(f.ProjectID, path); w != nil {
				*w = record
			} else {
				a.state.Worktrees = append(a.state.Worktrees, record)
			}
			a.worktreeContexts = nil
			a.checkoutGroups = nil
			if a.worktrees.Open && a.state.ActiveProject == f.ProjectID {
				a.worktrees.Open = false
				a.chooseWorktree(f.ProjectID, path)
			} else {
				a.notify(T("Worktree created; select it from Worktrees"))
			}
			a.mergeCatalog()
			a.save()
		})
	}()
}

func (a *App) worktreeInUse(path string) bool {
	if a.coreRunning && a.core == nil {
		return true
	}
	if a.fileForm.Busy {
		return true
	}
	if a.coreStarting > 0 || len(a.coreRetiring) > 0 {
		return true
	}
	for _, t := range a.terminals {
		if l := a.live[t.ID]; l != nil && (l.Running || l.Lost) && (workspace.Within(path, t.Cwd) || workspace.Within(path, l.ShellCwd) || workspace.Within(path, l.Detected.Cwd)) {
			return true
		}
	}
	for _, d := range a.docs {
		if workspace.Within(path, d.Path) && (d.dirty() || d.saving) {
			return true
		}
	}
	// A closed local terminal may still be shutting its child down.
	for _, t := range a.ending {
		select {
		case <-t.Done():
		default:
			return true
		}
	}
	return false
}

// worktreeFailed shows an error in the Worktrees dialog, or as a toast when
// the sidebar asked.
func (a *App) worktreeFailed(message string) {
	if a.worktrees.Open {
		a.worktrees.Error = message
	} else {
		a.notify(message)
	}
}

// removableWorktree: a linked worktree of the project's repository that is
// there, Carrel's own or another tool's, as WorkBuddy's.
func removableWorktree(w *workspace.Worktree) bool {
	return w != nil && !w.Missing && (w.Managed || w.Common != "")
}

func (a *App) askRemoveWorktree(project, path string) {
	w := a.state.Worktree(project, path)
	if !removableWorktree(w) || a.worktreeLaunchBlocked() {
		return
	}
	if a.worktreeInUse(path) {
		a.worktreeFailed(T("Stop this worktree's terminals and save its edits first"))
		return
	}
	copy := *w
	remove := func() { a.removeWorktree(copy, nil) }
	// Another tool's branch is that tool's: only the folder goes.
	if (!w.Managed || w.CreatedBranch == "" || w.Branch != w.CreatedBranch) && w.Branch != "" {
		a.ask(Tf("Remove this worktree folder? Branch %s stays, as does its conversation history.", w.Branch), remove)
		return
	}
	if w.Branch == "" {
		a.ask(T("Remove this worktree folder? Its conversation history stays."), remove)
		return
	}
	// The branch goes with it, merged or not; first find, off the UI
	// thread, what deleting it would lose, and say so.
	text := Tf("Remove this worktree folder and delete branch %s? Its conversation history stays.", w.Branch)
	go func() {
		n, into, err := gitrepo.UnmergedCommits(a.ctx, copy.Source, copy.Branch)
		a.post(func() {
			switch {
			case err != nil:
				a.askWarning(text, Tf("Couldn't check whether %s is merged: %s", copy.Branch, err.Error()), T("Delete anyway"), remove)
			case n == 1:
				a.askWarning(text, Tf("%s has 1 commit not merged into %s. Git names the commit after deleting, to recover it.", copy.Branch, into), T("Delete anyway"), remove)
			case n > 1:
				a.askWarning(text, Tf("%s has %d commits not merged into %s. Git names the commit after deleting, to recover it.", copy.Branch, n, into), T("Delete anyway"), remove)
			default:
				a.ask(text, remove)
			}
		})
	}()
}

// removeWorktree removes the worktree's folder, then its branch. Ignored
// files are deleted with it only when deleteIgnored names exactly those
// there: otherwise the person is shown them and asked again.
func (a *App) removeWorktree(w workspace.Worktree, deleteIgnored []string) {
	if a.worktreeLaunchBlocked() || a.worktreeInUse(w.Path) {
		a.worktreeFailed(T("Stop this worktree's terminals and save its edits first"))
		return
	}
	a.worktrees.Busy, a.worktrees.Loading, a.worktrees.Error = true, false, ""
	a.worktrees.Request++
	go func() {
		// A path Carrel allocated must still be where it was: a replaced
		// parent junction or symlink must not turn this into another path.
		// Any other must be a linked worktree Git lists for the repository,
		// which RemoveWorktree checks for both, and its branch stays.
		var branch, note string
		var branchErr error
		var err error
		if w.Managed {
			err = checkManagedWorktree(w)
		}
		if err == nil {
			branch, err = gitrepo.RemoveWorktree(a.ctx, w.Source, w.Path, w.Common, deleteIgnored)
		}
		// Already gone: drop Git's record of it, and the row.
		if errors.Is(err, gitrepo.ErrWorktreeGone) {
			branch, err = w.Branch, gitrepo.PruneWorktrees(a.ctx, w.Source)
			note = T("The worktree folder was already gone")
		}
		if err == nil && branch != "" && w.Managed && branch == w.CreatedBranch && branch == w.Branch {
			note, branchErr = gitrepo.DeleteBranch(a.ctx, w.Source, branch)
		}
		a.post(func() {
			a.worktrees.Busy = false
			// Only ignored files left, as build output: name them, and
			// remove the worktree with them if the person agrees.
			var dirty *gitrepo.DirtyWorktreeError
			if errors.As(err, &dirty) && len(dirty.Changed) == 0 {
				ignored := dirty.Ignored
				a.ask(Tf("These ignored files will be deleted with the worktree: %s. Remove it anyway?", gitrepo.PathList(ignored)), func() { a.removeWorktree(w, ignored) })
				return
			}
			if err != nil {
				a.worktreeFailed(err.Error())
				return
			}
			// The folder is gone either way; Git's note keeps the commit
			// the branch was at in view.
			if branchErr != nil {
				a.notify(branchErr.Error())
			} else if note != "" {
				a.notify(note)
			}
			// Keep the record for historical sessions. A missing worktree
			// must fail explicitly on resume, never launch in the main tree.
			if record := a.state.Worktree(w.ProjectID, w.Path); record != nil {
				record.Managed = false
				record.Missing = true
			}
			a.checkoutGroups = nil
			if p := a.state.Project(w.ProjectID); p != nil && workspace.SamePath(p.Worktree, w.Path) {
				a.chooseWorktree(w.ProjectID, "")
			}
			delete(a.checkoutViews, checkoutKey{w.ProjectID, w.Path})
			a.fileTabs = slices.DeleteFunc(a.fileTabs, func(p *preview) bool { return p.Doc != nil && workspace.Within(w.Path, p.Doc.Path) })
			for path := range a.docs {
				if workspace.Within(w.Path, path) {
					delete(a.docs, path)
				}
			}
			if a.popup != nil && a.popup.Doc != nil && workspace.Within(w.Path, a.popup.Doc.Path) {
				a.popup, a.popupOpen = nil, false
			}
			a.save()
			if a.worktrees.Open && a.worktrees.ProjectID == w.ProjectID {
				a.readWorktrees()
			}
		})
	}()
}

// worktreeDialog lists the project's checkouts, the one open marked, then
// makes another: on a new branch from where it starts, or on a branch no
// checkout has yet.
func (a *App) worktreeDialog() {
	f := &a.worktrees
	// Keep mutations modal even if Escape or a backdrop click requests close;
	// one started from the sidebar opens nothing.
	keep := f.Busy && f.Open
	modal("worktree-dialog", &f.Open, 560, func() {
		ui.Row().Key("worktree-head").Style(style.Gap(8)).Children(func() {
			dialogTitle(T("Worktrees"))
			ui.Box().Style(style.Grow(1))
			if f.Loading {
				spinner(14).Style(style.Margin(0, 7, 4, 0))
			} else {
				iconButton("refresh-worktrees", "refresh", T("Refresh")).Disabled(modelValue(func() bool {
					return f.Busy
				})).Style(style.Margin(0, 0, 4, 0)).OnClick(modelAction(a.readWorktrees))
			}
		})
		a.worktreeList()
		ui.Text(T("New worktree")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), style.FontWeight(600), style.Margin(10, 0, 0, 0))
		segmented(&f.Mode, T("New branch"), T("Existing branch")).Label(T("Branch")).Style(style.AlignSelf(style.Start)).Disabled(modelValue(func() bool {
			return f.Busy
		})).OnChange(modelAction(func() {
			free := f.freeBranches()
			switch {
			case f.Mode == 1 && !slices.Contains(free, f.Branch):
				f.Branch = ""
				if len(free) > 0 {
					f.Branch = free[0]
				}
			case f.Mode == 0 && slices.Contains(f.Local, f.Branch):
				f.Branch = ""
			}
		}))
		taken := ""
		ui.Row().Key("worktree-fields").Style(style.Gap(12), style.Align(style.Start)).Children(func() {
			if f.Mode == 1 {
				free := f.freeBranches()
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					field(T("Branch"), func() {
						if len(free) == 0 {
							ui.Row().Style(style.Height(heightControl)).Children(func() {
								ui.Text(T("Every branch is checked out already")).Style(themeStyle(func() style.Attr {
									return style.FontSize(textBody)
								}), themeStyle(func() style.Attr {
									return style.TextColor(faint)
								}))
							})
							return
						}
						dropdown("worktree-existing", &f.Branch, free).Label(T("Worktree branch")).Disabled(modelValue(func() bool {
							return f.Busy
						}))
					})
				})
				return
			}
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				field(T("Branch"), func() {
					ui.TextInput(bindField(&f.Branch)).Placeholder("feat/…").Key("worktree-branch").Label(T("Worktree branch")).Style(style.Height(heightControl)).Disabled(modelValue(func() bool {
						return f.Busy
					}))
				})
			})
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
				field(T("Start from"), func() {
					combo("worktree-base", T("Start from"), &f.Base, f.startPoints(), nil).Disabled(modelValue(func() bool {
						return f.Busy
					}))
				})
			})
			if name := strings.TrimSpace(f.Branch); slices.Contains(f.Local, name) {
				taken = name
			}
		})
		if taken != "" {
			ui.Text(Tf("A branch named %s exists; choose Existing branch to check it out", taken)).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(yellow)
			}))
		}
		if p := a.state.Project(f.ProjectID); p != nil && len(p.Extra) > 0 {
			ui.Text(T("Extra folders outside this repository stay shared.")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}
		modelShow(func() bool {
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
		ui.Row().Style(style.Justify(style.End), style.Gap(8), style.Margin(6, 0, 0, 0)).Children(func() {
			button("close-worktrees", T("Close")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(func() { f.Open = false }))
			name := T("Create worktree")
			if f.Busy {
				name = T("Working…")
			}
			primaryButton("create-worktree", name).Disabled(modelValue(func() bool {
				return a.worktreeLaunchBlocked() || f.Loading || f.Common == "" || strings.TrimSpace(f.Branch) == "" || taken != ""
			})).OnClick(modelAction(a.createWorktree))
		})
	})
	if keep {
		f.Open = true
	}
}

// worktreeList is the project's checkouts on a card, a hairline between
// each two: a click opens one.
func (a *App) worktreeList() {
	f := &a.worktrees
	var trees []gitrepo.Worktree
	for _, w := range f.Trees {
		// Git still registers a worktree whose folder is gone until it is
		// pruned; it is not one to show.
		if !w.Bare && !w.Prunable {
			trees = append(trees, w)
		}
	}
	if len(trees) == 0 {
		return
	}
	open := ""
	if p := a.currentProject(); p != nil {
		open = p.Root
	}
	const rowHeight = float32(52)
	listHeight := min(float32(len(trees))*rowHeight, 248)
	indexedList(
		&f.List, func() int {
			return len(trees)
		}, func(i int) {
			w := trees[i]
			name := w.Branch
			if name == "" {
				name = T("Detached HEAD")
				if len(w.Head) >= 7 {
					name += " · " + w.Head[:7]
				}
			}
			main := workspace.SamePath(w.Path, f.Root)
			current := workspace.SamePath(w.Path, open)
			label := name
			if main {
				label = T("Main checkout") + " · " + name
			}
			row := ui.ButtonBase().Key(w.Path).Label(label).Style(style.Height(rowHeight), style.Width(style.Fill), style.Padding(0, 8, 0, 12), style.Gap(10), themeStyle(func() style.Attr {
				return style.Background(fillHover.Alpha(0))
			})).Disabled(modelValue(func() bool {
				return f.Busy
			}))
			if i > 0 {
				row.Style(style.BorderWidth(1, 0, 0, 0)).Style(themeStyle(func() style.Attr {
					return style.BorderColor(edge)
				}))
			}
			if !f.Busy {
				row.Style(themeStyle(func() style.Attr {
					return style.Hover(style.Background(fillHover))
				}))
			}
			row.Style(fade).Children(func() {
				tile := ui.Box().Style(style.Width(28), style.Height(28), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), themeStyle(func() style.Attr {
					return style.Background(fg.Alpha(.05))
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
				if current {
					tile.Style(themeStyle(func() style.Attr {
						return style.Background(fillActive)
					})).Style(themeStyle(func() style.Attr {
						return style.TextColor(accentInk)
					}))
				}
				tile.Children(func() { icon("branch").Style(style.Width(14), style.Height(14)) })
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
						t := ui.Text(name).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						if current {
							t.Style(style.FontWeight(600))
						}
						if main {
							worktreeBadge(T("Main"), muted)
						}
						if w.Locked {
							worktreeBadge(T("Locked"), yellow)
						}
					})
					ui.Text(homeShort(w.Path)).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true), style.MinWidth(0)).Tooltip(w.Path)
				})
				if current {
					icon("check").Style(style.Width(15), style.Height(15), themeStyle(func() style.Attr {
						return style.TextColor(accentInk)
					}), style.NoShrink(true))
				}
				if record := a.state.Worktree(f.ProjectID, w.Path); removableWorktree(record) {
					iconButton("remove", "trash", Tf("Remove worktree %s", name)).Disabled(modelValue(func() bool {
						return a.worktreeLaunchBlocked() || w.Locked
					})).OnClick(modelAction(func() { a.askRemoveWorktree(f.ProjectID, w.Path) }))
				}
			}).OnClick(modelAction(func() { a.chooseWorktree(f.ProjectID, w.Path); f.Open = false }))
		}).Key("worktree-list").
		Style(style.Height(listHeight), style.Width(style.Fill), style.NoShrink(true), style.Radius(radiusSurface), style.BorderWidth(1), themeStyle(func() style.Attr {
			return style.BorderColor(edge)
		}), themeStyle(func() style.Attr {
			return style.Background(bgSide)
		}))
}

// worktreeBadge is a word on a tint of its color beside a checkout's name.
func worktreeBadge(text string, col style.Color) {
	ui.Text(text).Style(themeStyle(func() style.Attr {
		return style.FontSize(textMicro)
	}), style.TextColor(col), style.Padding(1, 6), style.Radius(radiusSmall), style.Background(col.Alpha(.12)), style.NoShrink(true))
}

// freeBranches are the local branches no checkout has, which a new
// worktree can take: Git keeps a branch to one checkout.
func (f *worktreeForm) freeBranches() []string {
	var free []string
	for _, b := range f.Local {
		if !slices.ContainsFunc(f.Trees, func(w gitrepo.Worktree) bool { return w.Branch == b }) {
			free = append(free, b)
		}
	}
	return free
}

// startPoints are where a new branch can start: HEAD, the local branches,
// the remote ones, and the start already chosen.
func (f *worktreeForm) startPoints() []string {
	points := append(append([]string{"HEAD"}, f.Local...), f.Remote...)
	if f.Base != "" && !slices.Contains(points, f.Base) {
		points = append([]string{f.Base}, points...)
	}
	return points
}

// homeShort is a path with the home folder as ~.
func homeShort(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
			return "~" + string(filepath.Separator) + rel
		}
	}
	return path
}

// rediscoverWorktrees reads again which worktrees Git lists, for only the
// project, or else for each that has any: one another tool removed leaves
// the sidebar, and one it added joins it.
func (a *App) rediscoverWorktrees(only string) {
	if only != "" {
		if time.Since(a.worktreesChecked) < 15*time.Second {
			return
		}
		a.worktreesChecked = time.Now()
	}
	for _, p := range a.state.Projects {
		if only != "" && p.ID != only {
			continue
		}
		if only == "" && !slices.ContainsFunc(a.state.Worktrees, func(w workspace.Worktree) bool { return w.ProjectID == p.ID && !w.Missing }) {
			continue
		}
		delete(a.worktreeDiscovery, p.ID)
		a.discoverWorktrees(p)
	}
}

// Worktrees are discovered once per project root, not per redraw or
// file-watch event, and again on a refresh or when the window comes back
// to the front. This also recovers checkouts created before a crash.
func (a *App) discoverWorktrees(p workspace.Project) {
	if a.worktreeDiscovery == nil {
		a.worktreeDiscovery = map[string]string{}
	}
	if a.worktreeDiscovery[p.ID] == p.Root {
		return
	}
	a.worktreeDiscovery[p.ID] = p.Root
	req := a.worktrees.Request
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		trees, err := gitrepo.Worktrees(ctx, p.Root)
		if err != nil {
			return
		}
		_, common, err := gitrepo.GitDirs(ctx, p.Root)
		if err == nil {
			a.post(func() {
				if req == a.worktrees.Request {
					a.rememberWorktrees(p.ID, p.Root, common, trees)
				}
			})
		}
	}()
}

// checkoutProject prepares the environment of a resumed terminal.
func (a *App) checkoutProject(p workspace.Project, cwd string) workspace.Project {
	if path := a.state.WorktreeFor(p.ID, cwd); path != "" {
		if w := a.state.Worktree(p.ID, path); w != nil {
			return workspace.InWorktree(p, *w)
		}
	}
	return p
}

func (a *App) worktreeLaunchBlocked() bool {
	return a.worktrees.Busy || a.taskStart.Busy || a.taskMergeBusy() || a.dataDirectory.Busy || a.dataDirectory.Pending != nil && a.dataDirectory.Pending.Mode == datadir.MoveWorktrees
}

func (a *App) inCurrentWorktree(s workspace.Session) bool {
	if workspace.IsGeneralProject(a.state.ActiveProject) {
		return workspace.IsGeneralProject(s.ProjectID)
	}
	p := a.state.Project(a.state.ActiveProject)
	if p == nil || p.ID != s.ProjectID {
		return false
	}
	return a.checkoutFor(s) == p.Worktree
}

func (a *App) checkoutFor(s workspace.Session) string {
	key := checkoutKey{s.ProjectID, s.Cwd}
	path, ok := a.worktreeContexts[key]
	if !ok {
		path = a.state.WorktreeFor(s.ProjectID, s.Cwd)
		if a.worktreeContexts == nil {
			a.worktreeContexts = map[checkoutKey]string{}
		}
		a.worktreeContexts[key] = path
	}
	return path
}

func (a *App) selectedWorktree() string {
	if p := a.state.Project(a.state.ActiveProject); p != nil {
		return p.Worktree
	}
	return ""
}
