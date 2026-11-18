package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"carrel/internal/datadir"
	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type worktreeForm struct {
	Open, Loading, Busy                          bool
	ProjectID, Root, Common, Branch, Base, Error string
	Mode                                         int
	Trees                                        []gitrepo.Worktree
	Request                                      uint64
}

type checkoutKey struct{ project, cwd string }

// currentProject is the selected checkout's view of the project. It is
// cached on selection, so drawing frames neither stats paths nor remaps them.
func (a *App) currentProject() *workspace.Project {
	if a.worktreeProject != nil && a.worktreeProject.ID == a.state.ActiveProject {
		return a.worktreeProject
	}
	return a.state.Project(a.state.ActiveProject)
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
		a.save()
	}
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

func (a *App) askRemoveWorktree(project, path string) {
	w := a.state.Worktree(project, path)
	if w == nil || !w.Managed || a.worktreeLaunchBlocked() {
		return
	}
	if a.worktreeInUse(path) {
		a.worktreeFailed(T("Stop this worktree's terminals and save its edits first"))
		return
	}
	copy := *w
	remove := func() { a.removeWorktree(copy, nil) }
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
		// Only paths allocated by Carrel may be removed here. A replaced
		// parent junction or symlink must not turn this into another path.
		var branch, note string
		var branchErr error
		err := checkManagedWorktree(w)
		if err == nil {
			branch, err = gitrepo.RemoveWorktree(a.ctx, w.Source, w.Path, w.Common, deleteIgnored)
		}
		if err == nil && branch != "" {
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

func (a *App) worktreeDialog(c *ui.Context) {
	f := &a.worktrees
	// Keep mutations modal even if Escape or a backdrop click requests close;
	// one started from the sidebar opens nothing.
	keep := f.Busy && f.Open
	modal(c, "worktree-dialog", &f.Open, 620, func() {
		dialogTitle(c, T("Worktrees"))
		if f.Loading {
			ui.Text(c, T("Reading worktrees…")).FontSize(textBody).TextColor(muted)
		}
		ui.Scroll(c.Key("worktree-list")).MaxHeight(230).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				for _, w := range f.Trees {
					// Git still registers a worktree whose folder is gone
					// until it is pruned; it is not one to show.
					if w.Bare || w.Prunable {
						continue
					}
					name := w.Branch
					if name == "" {
						name = T("Detached HEAD")
					}
					if workspace.SamePath(w.Path, f.Root) {
						name = T("Main checkout") + " · " + name
					}
					ui.Row(c.Key(w.Path)).Gap(8).Children(func() {
						b := button(c, "select", name).Grow(1).Tooltip(w.Path).Disabled(f.Busy)
						if p := a.currentProject(); p != nil && workspace.SamePath(p.Root, w.Path) {
							b.Border(1, accent)
						}
						b.OnClick(func() { a.chooseWorktree(f.ProjectID, w.Path); f.Open = false })
						if w.Locked {
							ui.Text(c, T("Locked")).FontSize(textSmall).TextColor(muted)
						}
						if record := a.state.Worktree(f.ProjectID, w.Path); record != nil && record.Managed {
							iconButton(c, "remove", "close", Tf("Remove worktree %s", name)).Disabled(a.worktreeLaunchBlocked() || w.Locked).OnClick(func() { a.askRemoveWorktree(f.ProjectID, w.Path) })
						}
					})
				}
			})
		})
		segmented(c.Key("worktree-mode"), &f.Mode, T("New branch"), T("Existing branch")).Disabled(f.Busy)
		field(c, T("Branch"), func() {
			ui.TextInput(c.Key("worktree-branch"), &f.Branch).Label(T("Worktree branch")).Height(heightControl).Disabled(f.Busy)
		})
		if f.Mode == 0 {
			field(c, T("Start from"), func() {
				ui.TextInput(c.Key("worktree-base"), &f.Base).Label(T("Start from")).Height(heightControl).Disabled(f.Busy)
			})
		}
		if p := a.state.Project(f.ProjectID); p != nil && len(p.Extra) > 0 {
			ui.Text(c, T("Extra folders outside this repository stay shared.")).FontSize(textSmall).TextColor(muted)
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(textBody).TextColor(red).Selectable()
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			button(c, "refresh-worktrees", T("Refresh")).Disabled(f.Loading || f.Busy).OnClick(a.readWorktrees)
			button(c, "close-worktrees", T("Close")).Disabled(f.Busy).OnClick(func() { f.Open = false })
			name := T("Create worktree")
			if f.Busy {
				name = T("Working…")
			}
			primaryButton(c, "create-worktree", name).Disabled(a.worktreeLaunchBlocked() || f.Loading || f.Common == "" || strings.TrimSpace(f.Branch) == "").OnClick(a.createWorktree)
		})
	})
	if keep {
		f.Open = true
	}
}

// Worktrees are discovered once per project root, not per redraw or
// file-watch event. This also recovers checkouts created before a crash.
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
	return a.worktrees.Busy || a.taskStart.Busy || a.dataDirectory.Busy || a.dataDirectory.Pending != nil && a.dataDirectory.Pending.Mode == datadir.MoveWorktrees
}

func (a *App) inCurrentWorktree(s workspace.Session) bool {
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
