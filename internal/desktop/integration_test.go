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

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func waitUI(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	waitUIFor(t, tt, 8*time.Second, done)
}

func waitUIFor(t *testing.T, tt *ui.Tester, timeout time.Duration, done func() bool) {
	t.Helper()
	until := time.Now().Add(timeout)
	for !done() && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !done() {
		t.Fatal("background work did not finish")
	}
	// Worker completion can insert animated rows. Advance MyGo's fixed
	// clock so interaction begins with the completed layout.
	tt.Advance(250 * time.Millisecond)
}

func TestFileDiffGraphAndWatch(t *testing.T) {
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
	git("init", "-b", "main")
	git("config", "user.name", "Carrel Test")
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
	write("README.md", "# Carrel\n")
	git("add", ".")
	git("commit", "-m", "补充开发说明")
	git("merge", "--no-ff", "feature/terminal", "-m", "合并原生终端")
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "Carrel"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return !a.loading && len(a.fileRows) >= 4 })
	click(t, tt, "文件 "+root+"/main.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	if d := a.preview.Doc; d == nil || !strings.Contains(d.state.Buffer.String(), "func main() {}") {
		t.Fatal("file content missing from native preview")
	}
	tt.Advance(time.Second) // the tab grown in
	click(t, tt, "关闭 main.go")
	if a.preview != nil || len(a.fileTabs) != 0 {
		t.Fatal("closing the file's tab did not bring the terminal back")
	}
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
	tt.Advance(foldDuration) // the file moves into the staged group
	click(t, tt, "取消暂存 main.go")
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 1 && a.git.Changes[0].Index == " " })
	click(t, tt, "图谱")
	waitUI(t, tt, func() bool { return !a.loading && len(a.graph) > 0 })
	if len(a.graph) != 4 || len(a.graph[0].Edges) != 2 {
		t.Fatal("merge graph lost parents")
	}
	savePNG("native-git-graph.png")
}

func TestTerminalLifecycleAndHistory(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires bundled terminal library")
	}
	root := shellDir(t)
	a := testApp(t)
	go a.monitorProcesses()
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
	a.syncProcessTargets()
	tt := newTester(t, a.view, 1200, 700)
	term := a.live[s.ID].Term
	tt.Type("echo PERSISTED_TERMINAL_MARKER")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "PERSISTED_TERMINAL_MARKER") >= 2 })
	tt.Type("echo 中文输入验证")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(term.Text(), "中文输入验证") >= 2 })
	waitUI(t, tt, func() bool { return a.live[s.ID].localProcess.PID > 0 })
	a.closeSession(s.ID)
	waitUI(t, tt, func() bool { return !a.lifecycle[s.ID] && a.live[s.ID] != nil && a.live[s.ID].History })
	if a.live[s.ID] == nil || !a.live[s.ID].History || !strings.Contains(a.live[s.ID].Term.Text(), "PERSISTED_TERMINAL_MARKER") {
		t.Fatal("stopped terminal history not restored")
	}
	if err := a.restartForTest(s.ID); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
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
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_CLI") != "1" {
		t.Skip("opt-in local CLI --version checks")
	}
	for _, agent := range []struct{ name, program string }{{"Claude Code", "claude"}, {"Codex", "codex"}, {"Antigravity CLI", "agy"}, {"CodeBuddy Code", "cbc"}} {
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
			tt := newTester(t, a.view, 1200, 700)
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
	tt := newTester(b, a.view, 1440, 900)
	// Measure the window at rest, after what comes in has come in.
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		b.Fatal("the window does not come to rest")
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}

func TestEditAndSaveFile(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	path := filepath.Join(root, "notes.md")
	if err := os.WriteFile(path, []byte("第一行\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "edit"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 2 })
	click(t, tt, "文件 "+root+"/notes.md")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	d := a.preview.Doc
	d.state.Buffer.Edit(editor.Edit{Start: d.state.Buffer.Len(), End: d.state.Buffer.Len(), Text: "第二行\n"})
	publishFrame(tt)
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
	publishFrame(tt)
	if a.docs[d.Path] != d || a.unsaved() != 1 {
		t.Fatal("unsaved document dropped")
	}
	click(t, tt, "文件 "+root+"/notes.md")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc == d })

	// A document without edits follows the file.
	d.state.Buffer.Undo()
	publishFrame(tt)
	if err := os.WriteFile(path, []byte("reloaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.checkDocuments()
	waitUI(t, tt, func() bool { return d.state.Buffer.String() == "reloaded\n" })
}

func TestFileTabsPopupAutoSaveAndWrap(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "files"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 4 })

	// Tabs: each file its own, opening one again brings its tab back.
	a.state.AutoSave, a.state.WordWrap = true, true
	click(t, tt, "文件 "+root+"/a.txt")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	first := a.preview
	click(t, tt, "文件 "+root+"/b.txt")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview != first })
	click(t, tt, "文件 "+root+"/a.txt")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc == first.Doc })
	if len(a.fileTabs) != 2 {
		t.Fatalf("%d tabs, want 2", len(a.fileTabs))
	}
	if !a.preview.Doc.state.SoftWrap {
		t.Fatal("word wrap not applied")
	}
	a.cycleTab(1)
	if a.preview == nil || filepath.Base(a.preview.Doc.Path) != "b.txt" {
		t.Fatal("Ctrl+Tab did not reach the next file tab")
	}

	// Auto save writes once typing pauses, and shows no save button.
	d := a.preview.Doc
	d.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "auto "})
	publishFrame(tt)
	if tt.HasText("保存") {
		t.Fatal("save button shown with auto save")
	}
	waitUI(t, tt, func() bool { b, _ := os.ReadFile(filepath.Join(root, "b.txt")); return string(b) == "auto b.txt\n" })
	waitUI(t, tt, func() bool { return !d.dirty() })

	// The popup: over the window, the tabs left as they were; closing it
	// over unsaved edits asks first.
	a.state.AutoSave, a.state.FilePopup = false, true
	tabs := len(a.fileTabs)
	click(t, tt, "文件 "+root+"/c.txt")
	waitUI(t, tt, func() bool { return a.popup != nil })
	if len(a.fileTabs) != tabs {
		t.Fatal("popup opened a tab")
	}
	pd := a.popup.Doc
	pd.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "x"})
	publishFrame(tt)
	tt.Advance(time.Second) // the popup risen in
	click(t, tt, "关闭 c.txt")
	if !a.confirmOpen || a.popup == nil {
		t.Fatal("closing the popup dropped unsaved edits without asking")
	}
	click(t, tt, "确认")
	if a.popup != nil || a.docs[pd.Path] != nil {
		t.Fatal("discarded popup still open")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "c.txt")); string(b) != "c.txt\n" {
		t.Fatalf("discarded edits written: %q", b)
	}

	// A diff in the popup closes as a file does.
	d = a.newDocument(workspace.File{Path: filepath.Join(root, "c.txt"), Text: "c.txt\n"})
	a.docs[d.Path] = d
	before := editor.NewBuffer("old\n")
	a.showDocument(&preview{Title: "c.txt · 变更", Doc: d, Changes: &editor.DiffState{Old: before, New: d.state.Buffer, Layout: editor.DiffSplit}})
	publishFrame(tt)
	tt.Advance(time.Second)
	publishFrame(tt)
	click(t, tt, "关闭 c.txt · 变更")
	for i := 0; i < 20; i++ {
		tt.MoveTo(ui.Point{X: float32(300 + i*10), Y: 300})
		tt.Advance(20 * time.Millisecond)
	}
	if a.popup != nil {
		t.Fatal("diff popup still open")
	}
}

func TestMarkdownPreviewAndSource(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# 标题\n\n正文 **加粗**\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "md"}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 2 })
	click(t, tt, "文件 "+root+"/README.md")
	waitUI(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	d := a.preview.Doc
	publishFrame(tt)
	if !tt.HasText("标题") || tt.HasText("# 标题") {
		t.Fatal("Markdown not shown as it reads")
	}
	// It follows edits.
	d.state.Buffer.Edit(editor.Edit{Start: d.state.Buffer.Len(), End: d.state.Buffer.Len(), Text: "\n新段落\n"})
	publishFrame(tt)
	if !tt.HasText("新段落") {
		t.Fatal("preview did not follow the edit")
	}
	click(t, tt, "显示源码")
	if !d.source || !a.state.MarkdownSource || tt.HasText("显示源码") || !tt.HasText("显示预览") {
		t.Fatal("source not shown")
	}
	click(t, tt, "显示预览")
	if d.source || a.state.MarkdownSource {
		t.Fatal("preview not shown again")
	}
}
