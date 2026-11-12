package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"agentdesk/internal/gitrepo"
	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func waitUI(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for !done() && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !done() {
		t.Fatal("background work did not finish")
	}
}

func TestFileDiffGraphAndWatch(t *testing.T) {
	a := testApp(t)
	root := t.TempDir()
	ctx := context.Background()
	git := func(args ...string) {
		t.Helper()
		if _, err := gitrepo.Run(ctx, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.name", "AgentDesk Test")
	git("config", "user.email", "test@example.invalid")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n\nfunc main() {}\n")
	git("add", ".")
	git("commit", "-m", "初始化原生工作台")
	git("checkout", "-b", "feature/terminal")
	write("terminal.go", "package main\n")
	git("add", ".")
	git("commit", "-m", "接入真实伪终端")
	git("checkout", "main")
	write("README.md", "# AgentDesk\n")
	git("add", ".")
	git("commit", "-m", "补充开发说明")
	git("merge", "--no-ff", "feature/terminal", "-m", "合并原生终端")
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "AgentDesk"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := ui.NewTester(a.view, 1440, 900)
	waitUI(t, tt, func() bool { return !a.loading && len(a.fileRows) >= 4 })
	click(t, tt, "文件 "+root+"/main.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if d := a.preview.Doc; d == nil || !strings.Contains(d.state.Buffer.String(), "func main() {}") {
		t.Fatal("file content missing from native preview")
	}
	click(t, tt, "返回终端")
	write("main.go", "package main\n\nfunc main() { println(\"native\") }\n")
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 })
	click(t, tt, "变更")
	click(t, tt, "差异 main.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if a.preview.Changes == nil || a.preview.Changes.Old.String() != "package main\n\nfunc main() {}\n" {
		t.Fatal("change did not open a diff against HEAD")
	}
	savePNG := func(name string) {
		t.Helper()
		dir := filepath.Join("..", "..", "artifacts")
		_ = os.MkdirAll(dir, 0700)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	tt.Advance(time.Second) // past the crossfade
	savePNG("native-diff.png")
	click(t, tt, "暂存 main.go")
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 && a.git.Changes[0].Index == "M" })
	click(t, tt, "取消暂存 main.go")
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 && a.git.Changes[0].Index == " " })
	click(t, tt, "图谱")
	if len(a.graph) != 4 || len(a.graph[0].Edges) != 2 {
		t.Fatal("merge graph lost parents")
	}
	savePNG("native-git-graph.png")
}

func TestTerminalLifecycleAndHistory(t *testing.T) {
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires bundled terminal library")
	}
	root := shellDir(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "Terminal", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Shell", Name: "生命周期", Updated: time.Now()}
	if runtime.GOOS == "windows" {
		s.Command = []string{"powershell.exe", "-NoLogo", "-NoProfile", "-NoExit"}
	} else {
		s.Command = []string{"/bin/sh"}
	}
	a.state.Sessions = append(a.state.Sessions, s)
	a.state.ActiveSession = s.ID
	if err := a.launch(s, p); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1200, 700)
	term := a.live[s.ID].Term
	tt.Type("echo PERSISTED_TERMINAL_MARKER")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "PERSISTED_TERMINAL_MARKER") >= 2 })
	tt.Type("echo 中文输入验证")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "中文输入验证") >= 2 })
	a.closeSession(s.ID)
	tt.Frame()
	if a.live[s.ID] == nil || !a.live[s.ID].History || !strings.Contains(a.live[s.ID].Term.Text(), "PERSISTED_TERMINAL_MARKER") {
		t.Fatal("stopped terminal history not restored")
	}
	if err := a.restartForTest(s.ID); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !a.live[a.state.ActiveSession].Running {
		t.Fatal("previous process exit callback corrupted restarted session")
	}
}

func (a *App) restartForTest(id string) error {
	a.restartSession(id)
	if l := a.live[a.state.ActiveSession]; l == nil || !l.Running {
		return fmt.Errorf("restart failed: %s", a.message)
	}
	return nil
}

func TestInstalledAgentLaunch(t *testing.T) {
	if os.Getenv("AGENTDESK_TEST_CLI") != "1" {
		t.Skip("opt-in local CLI --version checks")
	}
	for _, agent := range []struct{ name, program string }{{"Claude Code", "claude"}, {"Codex", "codex"}} {
		t.Run(agent.name, func(t *testing.T) {
			if _, err := exec.LookPath(agent.program); err != nil {
				t.Skip("CLI not installed")
			}
			a := testApp(t)
			p := workspace.Project{ID: workspace.ID(), Name: "CLI Test", Root: shellDir(t)}
			a.state.Projects = []workspace.Project{p}
			a.state.ActiveProject = p.ID
			cmd, err := commandFor(agent.name, "", "--version", p)
			if err != nil {
				t.Fatal(err)
			}
			s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: agent.name, Name: agent.name, Command: cmd, Updated: time.Now()}
			a.state.Sessions = []workspace.Session{s}
			a.state.ActiveSession = s.ID
			if err = a.launch(s, p); err != nil {
				t.Fatal(err)
			}
			tt := ui.NewTester(a.view, 1200, 700)
			waitUI(t, tt, func() bool { return !a.live[s.ID].Running })
			if a.live[s.ID].ExitCode != 0 || strings.TrimSpace(a.live[s.ID].Term.Text()) == "" {
				t.Fatal("CLI version command failed", a.live[s.ID].Term.Text())
			}
		})
	}
}

func BenchmarkNativeWorkspace1000Sessions(b *testing.B) {
	store, state, err := workspace.OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	a := newApp(store, state)
	defer a.shutdown()
	p := workspace.Project{ID: workspace.ID(), Name: "Workspace", Root: b.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	for i := 0; i < 1000; i++ {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Name: fmt.Sprintf("会话 %d", i), Agent: "Claude Code", Updated: time.Unix(int64(i), 0)})
	}
	tt := ui.NewTester(a.view, 1440, 900)
	// Measure the window at rest, after what comes in has come in.
	tt.Advance(time.Second)
	if tt.FramePending() {
		b.Fatal("the window does not come to rest")
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}

func TestEditAndSaveFile(t *testing.T) {
	a := testApp(t)
	root := t.TempDir()
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("第一行\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "edit"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := ui.NewTester(a.view, 1440, 900)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 2 })
	click(t, tt, "文件 "+root+"/notes.md")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	d := a.preview.Doc
	d.state.Buffer.Edit(editor.Edit{Start: d.state.Buffer.Len(), End: d.state.Buffer.Len(), Text: "第二行\n"})
	tt.Frame()
	if !d.dirty() || !tt.HasText("保存") {
		t.Fatal("edit not shown as unsaved")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	waitUI(t, tt, func() bool { return !d.saving && !d.dirty() })
	if b, _ := os.ReadFile(path); string(b) != "第一行\r\n第二行\r\n" {
		t.Fatalf("saved %q, want the file's CRLF kept", b)
	}

	// Something else writes the file under unsaved edits: they stay, and
	// saving asks before overwriting.
	d.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "# "})
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(path, []byte("agent\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.checkDocuments()
	waitUI(t, tt, func() bool { return d.stale })
	tt.Key(ui.Cmd, ui.KeyS)
	waitUI(t, tt, func() bool { return a.confirmOpen })
	click(t, tt, "确认")
	waitUI(t, tt, func() bool { return !d.saving && !d.dirty() })
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "# 第一行") {
		t.Fatalf("overwrite not saved: %q", b)
	}

	// Unsaved edits survive the center changing, and come back.
	d.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "x"})
	a.preview = nil
	tt.Frame()
	if a.docs[d.Path] != d || a.unsaved() != 1 {
		t.Fatal("unsaved document dropped")
	}
	click(t, tt, "文件 "+root+"/notes.md")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc == d })

	// A document without edits follows the file.
	d.state.Buffer.Undo()
	tt.Frame()
	if err := os.WriteFile(path, []byte("reloaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.checkDocuments()
	waitUI(t, tt, func() bool { return d.state.Buffer.String() == "reloaded\n" })
}
