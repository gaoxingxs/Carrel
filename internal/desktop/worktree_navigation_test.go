package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func navigationFixture(t testing.TB) (*App, workspace.Project, workspace.Worktree) {
	t.Helper()
	a := testApp(t)
	p := workspace.Project{ID: "project", Name: "carrel", Root: t.TempDir()}
	w := workspace.Worktree{ProjectID: p.ID, Source: p.Root, Path: t.TempDir(), Branch: "feat/worktrees"}
	a.state.Projects = []workspace.Project{p, {ID: "other", Name: "codeg", Root: t.TempDir()}}
	a.state.Worktrees = []workspace.Worktree{w}
	a.mainBranches = map[string]string{p.ID: "main"}
	// These are simulated checkouts. Keep the injected branch cache fresh so
	// the background scanner cannot replace it with a non-Git directory result.
	a.branchChecks = map[string]branchCheck{}
	for _, project := range a.state.Projects {
		a.branchChecks[project.ID] = branchCheck{project.Root, time.Now()}
	}
	a.worktreeDiscovery = map[string]string{p.ID: p.Root}
	a.selectProject(p.ID)
	return a, p, w
}

func TestWorktreeListGroupsSessionsAndSeparatesSelectionFromFolding(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	a.state.Sessions = []workspace.Session{
		{ID: "main-session", ProjectID: p.ID, Cwd: p.Root, Agent: "Codex", Name: "更新文档", Updated: time.Now()},
		{ID: "linked-session", ProjectID: p.ID, Cwd: w.Path, Agent: "Claude Code", Name: "调整工作树导航", Updated: time.Now()},
	}
	tt := newTester(t, a.view, 1440, 900)
	row := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		return r
	}
	project := row("项目 carrel")
	main := row("切换到工作树 main")
	linked := row("切换到工作树 feat/worktrees")
	mainSession := row("会话 更新文档")
	linkedSession := row("会话 调整工作树导航")
	if main.Y <= project.Y || linked.Y <= mainSession.Y || linkedSession.Y <= linked.Y || main.X <= project.X || linkedSession.X <= project.X {
		t.Fatal("checkout hierarchy/indent")
	}
	if tt.HasText("主工作目录") {
		t.Fatal("standalone main checkout label")
	}
	click(t, tt, "切换到工作树 feat/worktrees")
	if a.currentProject().Root != w.Path {
		t.Fatal("row did not switch checkout")
	}
	req := a.gitRequest
	click(t, tt, "收起工作树 feat/worktrees")
	tt.Advance(time.Second)
	if a.currentProject().Root != w.Path || a.gitRequest != req {
		t.Fatal("fold switched checkout")
	}
	if _, ok := tt.Find("会话 调整工作树导航"); ok {
		t.Fatal("folded session remains")
	}
	click(t, tt, "切换到工作树 feat/worktrees")
	if !a.checkoutCollapsed[checkoutKey{p.ID, w.Path}] {
		t.Fatal("selection unfolded checkout")
	}
	click(t, tt, "项目 carrel")
	if !a.open[p.ID] || a.currentProject().Root != w.Path {
		t.Fatal("project selection unexpectedly folded or switched")
	}
	click(t, tt, "展开工作树 feat/worktrees")
	click(t, tt, "切换到工作树 feat/worktrees")
	if a.gitRequest != req {
		t.Fatal("same checkout reloaded Git")
	}
	a.search = "调整"
	publishFrame(tt)
	tt.Advance(time.Second)
	if _, ok := tt.Find("切换到工作树 main"); ok {
		t.Fatal("search kept unrelated checkout")
	}
	if _, ok := tt.Find("会话 调整工作树导航"); !ok {
		t.Fatal("search lost matching checkout session")
	}
	a.search = ""
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: "second", ProjectID: p.ID, Cwd: w.Path, Agent: "Codex", Name: "补充切换测试", Updated: time.Now().Add(-time.Minute)})
	publishFrame(tt)
	tt.MoveTo(ui.Point{X: 900, Y: 700})
	tt.Advance(time.Second)
	path := filepath.Join("..", "..", "artifacts", "worktree-navigation.png")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeNavigationRestoresViewsAndDirtyBuffers(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	a.terminals = []workspace.Session{{ID: "main-terminal", ProjectID: p.ID, Cwd: p.Root}, {ID: "linked-one", ProjectID: p.ID, Cwd: w.Path}, {ID: "linked-two", ProjectID: p.ID, Cwd: w.Path}}
	a.state.ActiveSession = "main-terminal"
	doc := a.newDocument(workspace.File{Path: filepath.Join(p.Root, "a.txt"), Text: "original"})
	doc.modified, doc.checked = true, doc.state.Buffer.Version()
	a.docs[doc.Path] = doc
	file := &preview{Doc: doc, Title: "a.txt"}
	a.showDocument(file)
	a.chooseWorktree(p.ID, w.Path)
	a.state.ActiveSession = "linked-two"
	a.splitID = "linked-one"
	a.chooseWorktree(p.ID, "")
	if a.preview != file || !doc.dirty() || a.state.ActiveSession != "main-terminal" {
		t.Fatal("main view lost")
	}
	a.chooseWorktree(p.ID, w.Path)
	if a.state.ActiveSession != "linked-two" || a.splitID != "linked-one" || a.preview != nil {
		t.Fatal("last linked selection lost")
	}
	a.dropFileTab(file)
	a.chooseWorktree(p.ID, "")
	if a.preview != nil {
		t.Fatal("closed hidden file restored")
	}
	a.state.ActiveSession = ""
	a.chooseWorktree(p.ID, w.Path)
	a.chooseWorktree(p.ID, "")
	if a.state.ActiveSession != "" {
		t.Fatal("intentional empty selection replaced")
	}
}

func TestWorktreeListPlainProjectAndMissingCheckout(t *testing.T) {
	ui.TakeTurn(t)
	a, p, w := navigationFixture(t)
	a.state.Worktrees = nil
	a.state.ActiveSession = "last-session"
	a.state.Sessions = []workspace.Session{{ID: "last-session", ProjectID: p.ID, Cwd: p.Root, Name: "persisted"}}
	a.viewCheckout = checkoutKey{}
	a.selectProject(p.ID)
	if a.state.ActiveSession != "last-session" {
		t.Fatal("startup selection lost")
	}
	for _, r := range a.sidebarRows() {
		if r.Checkout != nil {
			t.Fatal("plain repo gained checkout rows")
		}
	}
	// A worktree whose folder is gone is not listed, even when searched
	// for; its record stays, so its sessions cannot resume in main.
	w.Missing = true
	a.state.Worktrees = []workspace.Worktree{w}
	a.checkoutGroups = nil
	tt := newTester(t, a.view, 1440, 900)
	if _, ok := tt.AccessNamed("切换到工作树 feat/worktrees"); ok {
		t.Fatal("missing checkout listed")
	}
	a.search = "feat/worktrees"
	for _, r := range a.sidebarRows() {
		if r.Checkout != nil {
			t.Fatalf("missing checkout matched a search: %+v", r.Checkout)
		}
	}
	if a.state.Worktree(p.ID, w.Path) == nil {
		t.Fatal("missing worktree's record dropped")
	}
}

func BenchmarkWorktreeSidebarRows(b *testing.B) {
	for _, n := range []int{0, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := testApp(b)
			p := workspace.Project{ID: "p", Root: b.TempDir()}
			a.state.Projects = []workspace.Project{p}
			a.state.ActiveProject = p.ID
			a.open[p.ID] = true
			for i := range n {
				a.state.Worktrees = append(a.state.Worktrees, workspace.Worktree{ProjectID: p.ID, Path: filepath.Join(p.Root, fmt.Sprint(i)), Branch: fmt.Sprintf("feat/%d", i)})
			}
			for i := range 1000 {
				cwd := p.Root
				if n > 0 {
					cwd = a.state.Worktrees[i%n].Path
				}
				a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: fmt.Sprint(i), ProjectID: p.ID, Cwd: cwd, Updated: time.Now()})
			}
			a.sidebarRows()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				a.sidebarRows()
			}
		})
	}
}
