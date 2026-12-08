package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/hc"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func worktreeFixture(t *testing.T) (*App, workspace.Project, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	root := filepath.Join(t.TempDir(), "项目 repo")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "test"}, {"config", "user.email", "test@example.invalid"}} {
		if _, err := gitrepo.Run(a.ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "base"}} {
		if _, err := gitrepo.Run(a.ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	p := workspace.Project{ID: workspace.ID(), Name: "Worktree demo", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	return a, p, tt
}

func TestWorktreeUIAndLifecycle(t *testing.T) {
	ui.TakeTurn(t)
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	a, p, tt := worktreeFixture(t)
	waitUI(t, tt, func() bool { return !a.loading && a.mainBranches[p.ID] != "" })
	if err := tt.RightClick("Project Worktree demo"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Worktrees"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	typeField(t, tt, "Worktree branch", "feat/ui")
	click(t, tt, "Create worktree")
	waitUI(t, tt, func() bool { return !a.worktrees.Busy })
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	path := a.state.Project(p.ID).Worktree
	parent, err := filepath.EvalSymlinks(worktreeParent(a.store.Dir, p.Root))
	if err != nil || !workspace.SamePath(filepath.Dir(path), parent) || a.state.Worktree(p.ID, path).ManagedParent != parent {
		t.Fatalf("checkout not allocated under data: %q %v", path, err)
	}
	if path == "" || a.currentProject().Root != path || a.state.Project(p.ID).Root != p.Root {
		t.Fatal("checkout selection changed original project")
	}
	waitUI(t, tt, func() bool { return !a.loading })
	if !strings.HasPrefix(a.git.Branch, "feat/ui") {
		t.Fatalf("wrong git context: %+v", a.git)
	}
	a.openFile(path, "a.txt")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if a.preview.Worktree != path || a.preview.Doc.Path != filepath.Join(path, "a.txt") {
		t.Fatal("wrong document context")
	}
	// A result queued before switching cannot attach itself to the new checkout.
	a.openFile(path, "a.txt")
	a.chooseWorktree(p.ID, "")
	publishFrame(tt)
	if a.preview != nil {
		t.Fatal("stale file result")
	}
	a.chooseWorktree(p.ID, path)
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	tt.Advance(time.Second)
	shot := filepath.Join("..", "..", "artifacts", "worktrees-dialog.png")
	_ = os.MkdirAll(filepath.Dir(shot), 0700)
	f, err := os.Create(shot)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, tt.Image())
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	record := *a.state.Worktree(p.ID, path)
	// Removal must not discard an unsaved editor buffer.
	d := a.docs[filepath.Join(path, "a.txt")]
	if d == nil {
		d = a.newDocument(workspace.File{Path: filepath.Join(path, "a.txt"), Text: "main\n"})
		a.docs[d.Path] = d
	}
	d.modified, d.checked = true, d.state.Buffer.Version()
	if !a.worktreeInUse(path) {
		t.Fatal("dirty editor not protected")
	}
	d.modified = false
	// Reach removal directly from the checkout row, including its native
	// context menu, without knowing about the project Worktrees dialog.
	a.worktrees.Open = false
	publishFrame(tt)
	if _, ok := tt.Find("Remove worktree feat/ui"); ok {
		t.Fatal("removal shown before the pointer is on the row")
	}
	row, ok := tt.Find("Switch to worktree feat/ui")
	if !ok {
		t.Fatal("missing checkout row")
	}
	tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	publishFrame(tt)
	for _, label := range []string{"Remove worktree feat/ui", "New terminal in feat/ui"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("hover lacks %q", label)
		}
	}
	// A commit only the branch has: deleting it is warned of, not refused.
	if _, err := gitrepo.Run(a.ctx, path, "commit", "--allow-empty", "-qm", "unmerged"); err != nil {
		t.Fatal(err)
	}
	if err := tt.RightClick("Switch to worktree feat/ui"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Remove worktree"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return a.confirmOpen })
	if !strings.Contains(a.confirmText, "feat/ui") {
		t.Fatalf("confirmation does not name the branch: %q", a.confirmText)
	}
	if !strings.Contains(a.confirmWarning, "1 commit not merged into main") {
		t.Fatalf("unmerged branch not warned of: %q", a.confirmWarning)
	}
	// Build output, ignored, is named and deleted only on a second yes.
	if err := os.WriteFile(filepath.Join(p.Root, ".git", "info", "exclude"), []byte("dist/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "dist"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "dist", "app.exe"), []byte("build\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	click(t, tt, "Delete anyway")
	waitUI(t, tt, func() bool { return !a.worktrees.Busy && a.confirmOpen })
	if !strings.Contains(a.confirmText, "dist/") || a.confirmWarning != "" {
		t.Fatalf("ignored files not named: %q %q", a.confirmText, a.confirmWarning)
	}
	if _, err := os.Stat(filepath.Join(path, "dist", "app.exe")); err != nil {
		t.Fatalf("ignored files deleted before the second yes: %v", err)
	}
	tt.Advance(time.Second)
	click(t, tt, "Confirm")
	waitUI(t, tt, func() bool { return !a.worktrees.Busy && !a.worktrees.Loading })
	if a.worktrees.Open {
		t.Fatal("sidebar removal opened the Worktrees dialog")
	}
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("not removed: %v", err)
	}
	if a.currentProject().Root != p.Root {
		t.Fatal("did not return to main")
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("Switch to worktree feat/ui"); ok {
		t.Fatal("removed worktree still listed")
	}
	if err = a.launch(workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Cwd: record.Path}, p); err == nil {
		t.Fatal("missing session silently resumed in main")
	}
	if _, err = gitrepo.Run(a.ctx, p.Root, "rev-parse", "--verify", "refs/heads/feat/ui"); err == nil {
		t.Fatal("branch kept")
	}
}

func TestWorktreeDetachedRemovalUI(t *testing.T) {
	ui.TakeTurn(t)
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(filepath.Dir(p.Root), "fix-detached")
	if _, err := gitrepo.Run(a.ctx, p.Root, "worktree", "add", "--detach", path, "HEAD"); err != nil {
		t.Fatal(err)
	}
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	w := a.state.Worktree(p.ID, path)
	if w == nil || w.Managed || w.Branch != "" {
		t.Fatalf("detached discovery: %+v", w)
	}
	a.worktrees.Open = false
	a.chooseWorktree(p.ID, path)
	publishFrame(tt)
	if err := tt.RightClick("Switch to worktree fix-detached"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "Remove worktree"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return a.confirmOpen })
	if a.confirmText != T("Remove this worktree folder? Its conversation history stays.") || a.confirmWarning != "" {
		t.Fatalf("detached confirmation: %q %q", a.confirmText, a.confirmWarning)
	}
	tt.Advance(time.Second)
	click(t, tt, "Confirm")
	waitUI(t, tt, func() bool { return !a.worktrees.Busy })
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("detached checkout not removed: %v", err)
	}
	if !a.state.Worktree(p.ID, path).Missing || a.currentProject().Root != p.Root {
		t.Fatal("removed checkout still selected or not marked missing")
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("Switch to worktree fix-detached"); ok {
		t.Fatal("removed detached checkout still listed")
	}
	if _, err := gitrepo.Run(a.ctx, p.Root, "rev-parse", "--verify", "refs/heads/main"); err != nil {
		t.Fatalf("removal touched main branch: %v", err)
	}
}

func TestWorktreeExternalDiscoveryAndSessions(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(filepath.Dir(p.Root), "external")
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "external", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	w := a.state.Worktree(p.ID, path)
	if w == nil || w.Managed {
		t.Fatal("external worktree ownership")
	}
	a.worktrees.Open = false
	// A real pair of PTYs confirms selection does not stop another checkout.
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("native terminal library required")
	}
	if runtime.GOOS == "windows" {
		a.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	} else {
		a.state.Shell = []string{"/bin/sh"}
	}
	a.state.LocalTerminals = true
	a.createTerminal()
	mainID := a.state.ActiveSession
	a.chooseWorktree(p.ID, path)
	a.createTerminal()
	waitUI(t, tt, func() bool { return a.state.ActiveSession != mainID && a.live[a.state.ActiveSession] != nil })
	linkedID := a.state.ActiveSession
	if mainID == linkedID || a.terminalInfo(linkedID).Cwd != path || !a.live[mainID].Running {
		t.Fatal("terminal isolation")
	}
	a.selectTab(mainID)
	if a.currentProject().Root != p.Root || len(a.projectTabs()) != 1 {
		t.Fatal("main tabs")
	}
	a.selectTab(linkedID)
	if a.currentProject().Root != path || len(a.projectTabs()) != 1 || !a.worktreeInUse(path) {
		t.Fatal("linked tabs/protection")
	}
	cmd := "printf 'ROOT=%s:END\\n' \"$CARREL_PROJECT_ROOT\"\r"
	if runtime.GOOS == "windows" {
		cmd = "Write-Output ('ROOT=' + $env:CARREL_PROJECT_ROOT + ':END')\r"
	}
	a.live[linkedID].Term.Send([]byte(cmd))
	waitUI(t, tt, func() bool { return strings.Contains(a.live[linkedID].Term.Text(), "ROOT="+path+":END") })
	a.closeTerminal(linkedID)
	if a.state.ActiveSession != "" {
		t.Fatal("closing chose another checkout")
	}
	a.closeTerminal(mainID)
	waitUI(t, tt, func() bool { return !a.worktreeInUse(path) })
}

func BenchmarkWorktreeMembership(b *testing.B) {
	for _, n := range []int{1, 20, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := &App{}
			p := workspace.Project{ID: "p", Root: filepath.Join(b.TempDir(), "main")}
			a.state.Projects = []workspace.Project{p}
			a.state.ActiveProject = p.ID
			for i := range n {
				a.state.Worktrees = append(a.state.Worktrees, workspace.Worktree{ProjectID: p.ID, Path: filepath.Join(filepath.Dir(p.Root), fmt.Sprint(i))})
			}
			s := workspace.Session{ProjectID: p.ID, Cwd: a.state.Worktrees[n-1].Path}
			a.inCurrentWorktree(s)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				a.inCurrentWorktree(s)
			}
		})
	}
}

func TestWorktreeRemovedElsewhereLeavesSelection(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	add := func(name string) string {
		path := filepath.Join(filepath.Dir(p.Root), name)
		if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, name, "HEAD", false); err != nil {
			t.Fatal(err)
		}
		a.openWorktrees()
		waitUI(t, tt, func() bool { return !a.worktrees.Loading })
		a.worktrees.Open = false
		a.chooseWorktree(p.ID, path)
		if a.currentProject().Root != path {
			t.Fatal("worktree not selected")
		}
		return path
	}
	remove := func(path string) {
		if _, err := gitrepo.Run(a.ctx, p.Root, "worktree", "remove", "--force", path); err != nil {
			t.Fatal(err)
		}
	}

	// Removed before Git was read again: the + finds it.
	first := add("merged")
	remove(first)
	var got *workspace.Project
	a.withWorkProject(func(p *workspace.Project) { got = p })
	waitUI(t, tt, func() bool { return got != nil })
	if got.Root != p.Root || a.state.Project(p.ID).Worktree != "" {
		t.Fatalf("new terminal still aimed at the removed worktree: %+v", got)
	}
	if w := a.state.Worktree(p.ID, first); w == nil || !w.Missing {
		t.Fatal("removed worktree's record not kept as missing")
	}
	if a.message != T("The worktree folder was already gone") || a.viewCheckout != (checkoutKey{p.ID, ""}) {
		t.Fatal("main checkout not put in view")
	}

	// Removed and then read from Git, also when already marked missing.
	second := add("second")
	remove(second)
	a.state.Worktree(p.ID, second).Missing = true
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	if a.state.Project(p.ID).Worktree != "" || a.currentProject().Root != p.Root {
		t.Fatal("discovery left the removed worktree selected")
	}

	// A project not in front is cleared without being brought forward.
	third := add("third")
	other := workspace.Project{ID: workspace.ID(), Name: "Other", Root: t.TempDir()}
	a.state.Projects = append(a.state.Projects, other)
	a.selectProject(other.ID)
	remove(third)
	a.state.Worktree(p.ID, third).Missing = true
	if !a.leaveMissingWorktree(a.state.Project(p.ID)) || a.state.ActiveProject != other.ID || a.state.Project(p.ID).Worktree != "" {
		t.Fatal("background project selection")
	}
}

func TestWorktreeCancelledCreateLeavesMainUntouched(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	_, err := gitrepo.AddWorktree(ctx, p.Root, filepath.Join(filepath.Dir(p.Root), "cancelled"), "cancelled", "HEAD", false)
	if err == nil {
		t.Fatal("cancel ignored")
	}
	out, err := gitrepo.Run(a.ctx, p.Root, "status", "--porcelain")
	if err != nil || out != "" {
		t.Fatalf("main changed: %s %v", out, err)
	}
}

func TestWorktreeCoreRestoreAndClose(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires opt-in core and native library")
	}
	before := hc.Session
	hc.Session = coreSession
	t.Cleanup(func() { hc.Session = before })
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(filepath.Dir(p.Root), "core-linked")
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "core-linked", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	a.worktrees.Open = false
	a.chooseWorktree(p.ID, path)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := hc.Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		items, _ := c.List(ctx, a.coreLabels(), true)
		for _, item := range items {
			a.discard(c, item.Address, true)
		}
	})
	a.core = c
	if runtime.GOOS == "windows" {
		a.state.Shell = []string{"powershell.exe", "-NoProfile", "-NoLogo"}
	} else {
		a.state.Shell = []string{"/bin/sh"}
	}
	a.createTerminal()
	waitUI(t, tt, func() bool { return a.live[a.state.ActiveSession] != nil })
	id := a.state.ActiveSession
	if a.live[id] == nil {
		t.Fatal(a.message)
	}
	waitUI(t, tt, func() bool { return a.live[id].Address != "" && a.coreStarting == 0 })
	address := a.live[id].Address
	if err = c.Label(ctx, address, map[string]string{"carrel.spike": "1"}); err != nil {
		t.Fatal(err)
	}
	a.shutdown()
	store, state, err := workspace.OpenStore(a.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b := newApp(store, state)
	t.Cleanup(b.shutdown)
	b.setWorktreeProject()
	terms, err := c.List(ctx, b.coreLabels(), true)
	if err != nil {
		t.Fatal(err)
	}
	b.coreReady(c, terms)
	if b.state.ActiveSession != id || b.currentProject().Root != path || !b.inCurrentWorktree(*b.terminalInfo(id)) {
		t.Fatal("core restoration lost checkout")
	}
	tt2 := newTester(t, b.view, 1440, 900)
	b.closeTerminal(id)
	if !b.worktreeInUse(path) {
		t.Fatal("core cleanup not protected")
	}
	waitUI(t, tt2, func() bool { return !b.worktreeInUse(path) })
	items, err := c.List(ctx, b.coreLabels(), true)
	if err != nil || len(items) != 0 {
		t.Fatalf("core terminal remains: %+v %v", items, err)
	}
}

func TestWorktreeWatchesSharedNestedRefs(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(filepath.Dir(p.Root), "watch-linked")
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "watch-linked", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if _, err := gitrepo.Run(a.ctx, p.Root, "branch", "nested/ref"); err != nil {
		t.Fatal(err)
	}
	a.openWorktrees()
	waitUI(t, tt, func() bool { return !a.worktrees.Loading })
	a.worktrees.Open = false
	a.chooseWorktree(p.ID, path)
	waitUI(t, tt, func() bool { return a.watchReady })
	waitUI(t, tt, func() bool { return !a.loading })
	stamp := a.lastRefresh
	if _, err := gitrepo.Run(a.ctx, p.Root, "branch", "nested/another"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return a.lastRefresh.After(stamp) })
}
