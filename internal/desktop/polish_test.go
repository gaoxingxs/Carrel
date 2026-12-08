package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestChangeTreeFoldersFirstAndJoined(t *testing.T) {
	ui.TakeTurn(t)
	changes := []gitrepo.Change{{Path: "z.go"}, {Path: "internal/desktop/view.go"}, {Path: "internal/desktop/a.go"}, {Path: "docs/a/b.md"}, {Path: "docs/c.md"}}
	var got []string
	for _, n := range changeTree(changes, func(string) bool { return false }) {
		got = append(got, strings.Repeat("  ", n.Depth)+n.Name)
	}
	want := []string{"docs", "  a", "    b.md", "  c.md", "internal/desktop", "  a.go", "  view.go", "z.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("tree:\n%s", strings.Join(got, "\n"))
	}
	rows := changeTree(changes, func(dir string) bool { return dir == "internal/desktop" })
	if len(rows) != 6 || rows[4].Files != 2 {
		t.Fatalf("folded: %+v", rows)
	}
}

func TestSessionMarksLeaveTerminals(t *testing.T) {
	ui.TakeTurn(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_CHILD_SESSION", "1")
	t.Setenv("CLAUDE_EFFORT", "high")
	leaveAgentSession()
	for _, k := range []string{"CLAUDECODE", "CLAUDE_CODE_CHILD_SESSION", "CLAUDE_EFFORT"} {
		if _, ok := os.LookupEnv(k); ok {
			t.Fatalf("%s inherited", k)
		}
	}
	// Set by the person, without an agent's marks, it stays.
	t.Setenv("CLAUDE_EFFORT", "low")
	leaveAgentSession()
	if os.Getenv("CLAUDE_EFFORT") != "low" {
		t.Fatal("the person's setting removed")
	}
	env := clearSessionMarks(map[string]string{"TERM": "xterm-256color"})
	if v, ok := env["CLAUDE_CODE_CHILD_SESSION"]; !ok || v != "" || env["TERM"] != "xterm-256color" {
		t.Fatalf("core terminal env: %v", env)
	}
}

func TestTitleNamesADetectedConversation(t *testing.T) {
	ui.TakeTurn(t)
	for title, want := range map[string]string{
		"✳ Fix the sidebar spacing":   "Fix the sidebar spacing",
		"⠂ 修复侧栏间距":                    "修复侧栏间距",
		"✳ Claude Code":               "",
		`C:\WINDOWS\system32\cmd.exe`: "",
		"Windows PowerShell":          "",
		"":                            "",
	} {
		if got := titleName(title, "Claude Code", ""); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
	a := testApp(t)
	a.state.Sessions = []workspace.Session{{ID: "s", Agent: "Claude Code", Name: "Claude Code · 15:04", Origin: "detected"}, {ID: "named", Agent: "Claude Code", Name: "我的", Origin: "detected", CustomName: true}}
	l := &liveSession{SessionID: "s", title: "✳ Review the project"}
	a.nameFromTitle(l)
	if a.state.Session("s").Name != "Review the project" {
		t.Fatalf("name: %q", a.state.Session("s").Name)
	}
	l.SessionID = "named"
	a.nameFromTitle(l)
	if a.state.Session("named").Name != "我的" {
		t.Fatal("a name the person gave was replaced")
	}
}

func TestCodexTitleRemovesOnlyKnownDirectory(t *testing.T) {
	ui.TakeTurn(t)
	cwd := filepath.Join(t.TempDir(), "worktree")
	for _, tc := range []struct{ title, agent, cwd, want string }{
		{"查找会话内容 | worktree", "Codex", cwd, "查找会话内容"},
		{"⠂ 查找会话内容 | worktree", "Codex", cwd, "查找会话内容"},
		{"Codex | worktree", "Codex", cwd, ""},
		{"查找会话内容 | worktree", "Codex", cwd + string(filepath.Separator), "查找会话内容"},
		{"Compare A | B | worktree", "Codex", cwd, "Compare A | B"},
		{"Compare A | B", "Codex", cwd, "Compare A | B"},
		{"Topic | worktree", "Codex", "", "Topic | worktree"},
		{"Topic | worktree", "Claude Code", cwd, "Topic | worktree"},
	} {
		if got := titleName(tc.title, tc.agent, tc.cwd); got != tc.want {
			t.Errorf("titleName(%q, %q, %q) = %q, want %q", tc.title, tc.agent, tc.cwd, got, tc.want)
		}
	}
	a := testApp(t)
	a.state.Sessions = []workspace.Session{{ID: "s", Agent: "Codex", Name: "Codex", Cwd: cwd, Origin: "detected"}}
	a.nameFromTitle(&liveSession{SessionID: "s", title: "查找会话内容 | worktree"})
	if got := a.state.Session("s").Name; got != "查找会话内容" {
		t.Fatalf("detected conversation retained directory suffix: %q", got)
	}
}

func TestProjectsReorderByDragging(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	for _, name := range []string{"甲", "乙", "丙"} {
		a.state.Projects = append(a.state.Projects, workspace.Project{ID: workspace.ID(), Name: name, Root: t.TempDir()})
	}
	a.state.ActiveProject = a.state.Projects[0].ID
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	drag := func(from, to string) {
		t.Helper()
		src, ok := tt.Find("项目 " + from)
		dst, ok2 := tt.Find("项目 " + to)
		if !ok || !ok2 {
			t.Fatal("project header not found")
		}
		x, y := src.X+src.W/2, src.Y+src.H/2
		tt.Press(ui.Point{X: x, Y: y}, 0)
		for i := 1; i <= 6; i++ {
			tt.MoveTo(ui.Point{X: x, Y: y + (dst.Y+dst.H/2-y)*float32(i)/6})
		}
		tt.Release(ui.Point{X: x, Y: dst.Y + dst.H/2})
		tt.Advance(time.Second)
	}
	names := func() []string {
		var out []string
		for _, p := range a.state.Projects {
			out = append(out, p.Name)
		}
		return out
	}
	drag("甲", "丙")
	if got := names(); !slices.Equal(got, []string{"乙", "丙", "甲"}) {
		t.Fatalf("moved down: %v", got)
	}
	drag("甲", "乙")
	if got := names(); !slices.Equal(got, []string{"甲", "乙", "丙"}) {
		t.Fatalf("moved up: %v", got)
	}
	if a.state.ActiveProject != a.state.Projects[0].ID {
		t.Fatal("a drag selected another project")
	}
}

func TestFoldedProjectShowsItsAgents(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	front := workspace.Project{ID: workspace.ID(), Name: "前台", Root: t.TempDir()}
	folded := workspace.Project{ID: workspace.ID(), Name: "后台", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{front, folded}
	working := fixtureTerminal(t, a, folded)
	waiting := fixtureTerminal(t, a, folded)
	a.state.ActiveProject, a.state.ActiveSession = front.ID, ""
	tt := newTester(t, a.view, 1300, 820)
	a.setStatus(working, a.live[working], agentStatus{State: "working"})
	publishFrame(tt)
	if _, ok := tt.Find("1 个工作中"); !ok {
		t.Fatal("agent at work not shown on the folded project")
	}
	a.setStatus(waiting, a.live[waiting], agentStatus{State: "blocked", Kind: "permission"})
	publishFrame(tt)
	if _, ok := tt.Find("1 个等待你"); !ok {
		t.Fatal("agent waiting not shown on the folded project")
	}
	// The marks, which paint themselves again while shown, go once the
	// agents rest.
	a.setStatus(working, a.live[working], agentStatus{State: "idle"})
	a.setStatus(waiting, a.live[waiting], agentStatus{State: "idle"})
	publishFrame(tt)
	_, stillWorking := tt.Find("1 个工作中")
	_, stillWaiting := tt.Find("1 个等待你")
	if stillWorking || stillWaiting {
		t.Fatal("marks shown with no agent at work")
	}
	// A turn finished, or failed, unseen shows too, until it is seen.
	a.setStatus(working, a.live[working], agentStatus{State: "done"})
	a.setStatus(waiting, a.live[waiting], agentStatus{State: "error"})
	publishFrame(tt)
	if _, ok := tt.Find("1 个已完成"); !ok {
		t.Fatal("agent finished not shown on the folded project")
	}
	if _, ok := tt.Find("1 个失败"); !ok {
		t.Fatal("agent failed not shown on the folded project")
	}
	a.live[working].Status.Seen = true
	publishFrame(tt)
	if _, ok := tt.Find("1 个已完成"); ok {
		t.Fatal("a finished turn already seen still shows")
	}
}

func TestProjectsHeadingFoldsAndUnfoldsAll(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	front := workspace.Project{ID: workspace.ID(), Name: "前台", Root: t.TempDir()}
	other := workspace.Project{ID: workspace.ID(), Name: "后台", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{front, other}
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: other.ID, Agent: "Codex", Name: "后台的会话", Updated: time.Now()}}
	tt := newTester(t, a.view, 1300, 820)
	click(t, tt, "全部展开")
	if !a.open[front.ID] || !a.open[other.ID] {
		t.Fatal("expand all left a project folded")
	}
	publishFrame(tt)
	if _, ok := tt.Find("会话 后台的会话"); !ok {
		t.Fatal("an unfolded project does not list its sessions")
	}
	click(t, tt, "全部折叠")
	if a.anyOpen() {
		t.Fatal("collapse all left a project open")
	}
	click(t, tt, "添加项目")
	if !a.projectForm.Open {
		t.Fatal("the heading's plus does not add a project")
	}
}

func TestSearchListsSessionsOfFoldedProjects(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "后台", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "修复登录", Updated: time.Now()}}
	a.search = "登录"
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	if _, ok := tt.Find("会话 修复登录"); !ok {
		t.Fatal("a search does not list a match in a folded project")
	}
}

func TestOnlyTheChosenProjectOpens(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	front := workspace.Project{ID: workspace.ID(), Name: "前台", Root: t.TempDir()}
	other := workspace.Project{ID: workspace.ID(), Name: "后台", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{front, other}
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: front.ID, Agent: "Codex", Name: "前台的会话", Updated: time.Now()}, {ID: workspace.ID(), ProjectID: other.ID, Agent: "Codex", Name: "后台的会话", Updated: time.Now()}}
	a.selectProject(front.ID)
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	if _, ok := tt.Find("会话 前台的会话"); !ok {
		t.Fatal("the chosen project's sessions are folded")
	}
	if _, ok := tt.Find("会话 后台的会话"); ok {
		t.Fatal("a project not chosen lists its sessions")
	}
	click(t, tt, "项目 后台")
	if _, ok := tt.Find("会话 后台的会话"); !ok {
		t.Fatal("choosing a project leaves its sessions folded")
	}
}

func TestChevronOnlyFolds(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	front := workspace.Project{ID: workspace.ID(), Name: "前台", Root: t.TempDir()}
	other := workspace.Project{ID: workspace.ID(), Name: "后台", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{front, other}
	a.state.ActiveProject = front.ID
	tt := newTester(t, a.view, 1300, 820)
	click(t, tt, "展开 后台")
	if !a.open[other.ID] || a.state.ActiveProject != front.ID {
		t.Fatal("the chevron should unfold the project and leave the selection")
	}
	click(t, tt, "折叠 后台")
	if a.open[other.ID] || a.state.ActiveProject != front.ID {
		t.Fatal("the chevron should fold the project and leave the selection")
	}
	click(t, tt, "项目 后台")
	if a.state.ActiveProject != other.ID {
		t.Fatal("the header no longer selects its project")
	}
}

func TestCommitOpensFromTheGraph(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	ctx := context.Background()
	git := func(args ...string) {
		t.Helper()
		if _, err := gitrepo.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0700)
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "Carrel Test")
	git("config", "user.email", "test@example.invalid")
	write("main.go", "package main\n")
	git("add", ".")
	git("commit", "-m", "初始化")
	write("main.go", "package main\n\nfunc main() {}\n")
	write("internal/ui/view.go", "package ui\n")
	git("add", ".")
	git("commit", "-m", "加入视图\n\n正文第一行")
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "仓库"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	click(t, tt, "图谱")
	waitUI(t, tt, func() bool { return !a.loading && len(a.graph) == 2 })
	click(t, tt, "提交 加入视图")
	waitUI(t, tt, func() bool { return a.commit != nil && !a.commit.Loading })
	if a.commit.Err != "" || !tt.HasText("正文第一行") || !tt.HasText("view.go") {
		t.Fatalf("commit details: %+v", a.commit)
	}
	click(t, tt, "差异 main.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	d := a.preview.Doc
	if c := a.preview.Changes; c == nil || c.Old.String() != "package main\n" || c.New.String() != "package main\n\nfunc main() {}\n" || c.Editable || !d.state.ReadOnly || d.rev == "" {
		t.Fatal("the commit's change did not open, to read")
	}
	// As a tree, the files lie under their folders.
	click(t, tt, "按文件夹显示")
	if !a.state.ChangesTree || !tt.HasText("internal/ui") {
		t.Fatal("commit files not shown as a tree")
	}
	click(t, tt, "返回图谱")
	if a.commit != nil {
		t.Fatal("back did not return to the graph")
	}
}

func TestOpenWithArrowOpensItsMenu(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.openers = []opener{{ID: "files", Name: "文件资源管理器", Icon: "folder", Argv: []string{"explorer.exe"}}, {ID: "vscode", Name: "VS Code", Icon: "vscode", Argv: []string{"code"}}}
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	click(t, tt, "打开方式")
	if menu := menuItems(tt); !slices.Contains(menu, "VS Code") {
		t.Fatalf("menu: %v", menu)
	}
	if err := chooseMenuItem(tt, "设置打开方式…"); err != nil || !a.settingsOpen {
		t.Fatal("menu item not chosen", err)
	}
}
