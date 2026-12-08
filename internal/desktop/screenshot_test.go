package desktop

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestScreenshotAgentsAtWork(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_SCREENSHOT") // a PNG path, for reviewing the layout
	if out == "" {
		t.Skip()
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject, a.open[p.ID] = p.ID, true
	first := fixtureTerminal(t, a, p)
	second := fixtureTerminal(t, a, p)
	third := fixtureTerminal(t, a, p)
	s1 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "重构会话恢复", Updated: time.Now()}
	s2 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "补充 Git 快照测试", Updated: time.Now().Add(-time.Minute)}
	s3 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "检查 macOS 字体", Updated: time.Now().Add(-time.Hour)}
	s4 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Gemini CLI", Name: "整理发布说明", Updated: time.Now().Add(-26 * time.Hour)}
	s5 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "OpenCode", Name: "审阅安装脚本", Updated: time.Now().Add(-50 * time.Hour)}
	s6 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Pi", Name: "hello", Updated: time.Now().Add(-75 * time.Hour)}
	// A folded project whose agents work and wait.
	q := workspace.Project{ID: workspace.ID(), Name: "herdr-app", Root: t.TempDir()}
	a.state.Projects = append(a.state.Projects, q)
	busy, asking := fixtureTerminal(t, a, q), fixtureTerminal(t, a, q)
	a.state.Sessions = []workspace.Session{s1, s2, s3, s4, s5, s6}
	a.live[first].SessionID, a.live[second].SessionID, a.live[third].SessionID = s1.ID, s2.ID, s3.ID
	a.live[first].Detected.Name, a.live[second].Detected.Name, a.live[third].Detected.Name = "Claude Code", "Codex", "Claude Code"
	a.live[first].Term.Feed([]byte("\x1b[1m● 正在重构 internal/desktop/sessions.go\x1b[0m\r\n  读取 3 个文件…\r\n"))
	a.live[second].Term.Feed([]byte("codex> 运行 go test ./internal/gitrepo\r\n\x1b[32mok\x1b[0m  carrel/internal/gitrepo  3.5s\r\n"))
	a.state.ActiveSession = first
	a.splitID = second
	a.focused = true
	a.setStatus(first, a.live[first], agentStatus{State: "working"})
	a.setStatus(second, a.live[second], agentStatus{State: "done", Seen: true})
	a.setStatus(third, a.live[third], agentStatus{State: "blocked", Kind: "permission", Msg: "允许写入 src/fonts_darwin.go？"})
	a.setStatus(busy, a.live[busy], agentStatus{State: "working"})
	a.setStatus(asking, a.live[asking], agentStatus{State: "blocked", Kind: "question"})
	a.state.Theme = os.Getenv("CARREL_SCREENSHOT_THEME")
	if size, err := strconv.ParseFloat(os.Getenv("CARREL_SCREENSHOT_TEXT_SIZE"), 32); err == nil {
		a.state.UIFontSize = float32(size)
	}
	t.Cleanup(func() { usePalette(true); useTextSize(defaultTextSize) })
	a.openers = []opener{{ID: "files", Name: "文件资源管理器", Icon: "folder"}, {ID: "vscode", Name: "VS Code", Icon: "vscode"}, {ID: "terminal", Name: "Windows Terminal", Icon: "terminal"}, {ID: "winc", Name: "Winc", Argv: []string{"winc.exe"}}, {ID: "tool", Name: "Zed", Tool: true}}
	for _, name := range []string{"README.md", "go.mod", "main.go"} {
		if err := os.WriteFile(filepath.Join(p.Root, name), []byte("package main\n\nfunc main() {\n\tprintln(\"Carrel\")\n}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Mkdir(filepath.Join(p.Root, "internal"), 0700)
	a.root = p.Root
	a.refresh()
	tt := newTester(t, a.view, 1440, 860)
	waitUI(t, tt, func() bool { return len(a.fileRows) >= 5 })
	// "tab" or "popup": main.go open there; "markdown": the README in a tab.
	if mode := os.Getenv("CARREL_SCREENSHOT_FILE"); mode != "" {
		a.state.FilePopup = mode == "popup"
		name := "main.go"
		if mode == "markdown" {
			name = "README.md"
			readme := "# Carrel\n\n每个 Agent 各就其位：**终端**、文件与 Git 放在同一个原生窗口里。\n\n## 使用\n\n1. 添加项目\n2. 新建终端，运行 `claude`\n\n> 关闭窗口只是分离，程序继续运行。\n\n```go\nfunc main() {\n\tprintln(\"Carrel\")\n}\n```\n\n| 快捷键 | 功能 |\n| --- | --- |\n| Ctrl+Shift+T | 新建终端 |\n| Ctrl+Shift+P | 命令面板 |\n"
			if err := os.WriteFile(filepath.Join(p.Root, name), []byte(readme), 0600); err != nil {
				t.Fatal(err)
			}
		}
		a.openFile(p.Root, name)
		waitUI(t, tt, func() bool { return a.frontDocument() != nil })
	}
	if section := os.Getenv("CARREL_SCREENSHOT_SETTINGS"); section != "" {
		a.openSettings()
		if section == "appearance" {
			a.settingsSection = settingsAppearance
		}
	}
	if q, ok := os.LookupEnv("CARREL_SCREENSHOT_PALETTE"); ok {
		a.openPalette()
		a.palette.Query = q
	}
	publishFrame(tt)
	publishFrame(tt)
	tt.Advance(time.Second) // past every animation
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_ = png.Encode(f, tt.Image())
}

// TestScreenshotGitPanels shows the changes as a tree, then a commit opened
// from the graph, as PNGs beside CARREL_SCREENSHOT_GIT, for review.
func TestScreenshotGitPanels(t *testing.T) {
	ui.TakeTurn(t)
	out := os.Getenv("CARREL_SCREENSHOT_GIT")
	if out == "" {
		t.Skip()
	}
	a := testApp(t)
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if _, err := gitrepo.Run(context.Background(), root, args...); err != nil {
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
	git("config", "user.name", "高广星")
	git("config", "user.email", "test@example.invalid")
	for _, f := range []string{"main.go", "internal/desktop/view.go", "internal/desktop/status.go", "internal/gitrepo/git.go", "README.md"} {
		write(f, "package x\n")
	}
	git("add", ".")
	git("commit", "-m", "初始化原生工作台")
	write("internal/desktop/view.go", "package x\n\nfunc view() {}\n")
	write("internal/desktop/commits.go", "package x\n")
	git("add", ".")
	git("commit", "-m", "提交可以点开查看\n\n图谱中的提交打开后显示完整说明、作者和改动的文件，\n文件以只读的差异打开。")
	base, err := gitrepo.Snapshot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	write("internal/desktop/status.go", "package x\n\nvar dot = 1\n")
	write("internal/gitrepo/graph.go", "package x\n")
	write("README.md", "# Carrel\n")
	p := workspace.Project{ID: workspace.ID(), Root: root, Name: "carrel"}
	a.state.Projects = []workspace.Project{p}
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "提交详情", Updated: time.Now(), Baseline: base, BaselineRoot: root}
	a.state.Sessions = []workspace.Session{s}
	a.state.Theme = os.Getenv("CARREL_SCREENSHOT_THEME")
	t.Cleanup(func() { usePalette(true) })
	a.selectProject(p.ID)
	a.state.ActiveSession = s.ID
	a.state.ChangesTree = true
	a.panel = panelChanges
	tt := newTester(t, a.view, 1440, 860)
	waitUI(t, tt, func() bool { return !a.loading && len(a.git.Changes) == 3 })
	save := func(name string) {
		t.Helper()
		tt.Advance(time.Second)
		f, err := os.Create(filepath.Join(filepath.Dir(out), name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, tt.Image())
	}
	save("git-changes-tree.png")
	click(t, tt, "图谱")
	waitUI(t, tt, func() bool { return !a.loading && len(a.graph) == 2 })
	save("git-graph.png")
	click(t, tt, "提交 提交可以点开查看")
	waitUI(t, tt, func() bool { return a.commit != nil && !a.commit.Loading })
	click(t, tt, "差异 internal/desktop/view.go")
	waitUI(t, tt, func() bool { return a.preview != nil })
	save("git-commit.png")
}
