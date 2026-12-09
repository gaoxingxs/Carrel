package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// fakeProgram puts a program named name on PATH for the test.
func fakeProgram(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	file := name
	if strings.Contains(os.Getenv("PATHEXT"), ".EXE") {
		file += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAgentCommandsFollowTheRegistryAndSettings(t *testing.T) {
	ui.TakeTurn(t)
	for _, name := range []string{"agy", "cbc", "codex"} {
		fakeProgram(t, name)
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	extra := t.TempDir()
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir(), Extra: []string{extra}}
	if !slices.Contains(agentNames, "Antigravity CLI") || !slices.Contains(agentNames, "CodeBuddy Code") || slices.Contains(agentNames, "Gemini CLI") {
		t.Fatalf("default agents: %v", agentNames)
	}
	cmd, err := commandFor("Antigravity CLI", "", "", p)
	if err != nil || filepath.Base(cmd[0]) != "agy"+filepath.Ext(cmd[0]) || !slices.Equal(cmd[1:], []string{"--add-dir", extra}) {
		t.Fatalf("antigravity: %v %v", cmd, err)
	}
	// A command set in Settings keeps its arguments, before the folders
	// and what the session adds.
	codex, _ := findAgentDef("Codex")
	brief := extraBrief(codex, []string{"codex"}, "", p.Extra)
	cmd, err = commandFor("Codex", "codex --yolo", "resume\nabc", p)
	if err != nil || !slices.Equal(cmd[1:], slices.Concat([]string{"--yolo", "--add-dir", extra}, brief, []string{"resume", "abc"})) {
		t.Fatalf("codex: %v %v", cmd, err)
	}

	a := testApp(t)
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.setAgentCommand("CodeBuddy Code", "  cbc  ")
	if _, set := a.state.AgentCommands["CodeBuddy Code"]; set {
		t.Fatal("the program alone was kept as a setting")
	}
	a.setAgentCommand("Codex", "codex --yolo")
	if a.agentProgram("Codex") != "codex" || a.state.AgentCommands["Codex"] != "codex --yolo" {
		t.Fatalf("codex setting: %v", a.state.AgentCommands)
	}
	// Resuming goes through the registry and the setting.
	a.findAgents()
	tt := newTester(t, a.view, 1200, 800)
	waitUI(t, tt, func() bool { return a.codexBriefAllowed })
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", ExternalID: "conv-1", Name: "x"}
	cmd, err = a.resumeCommand(s, p)
	if err != nil || !slices.Equal(cmd[1:], slices.Concat([]string{"--yolo", "--add-dir", extra}, brief, []string{"resume", "conv-1"})) {
		t.Fatalf("resume: %v %v", cmd, err)
	}
}

// Conversations CodeBuddy Code and Antigravity CLI had outside Carrel come
// in under their projects, and resume in their agents.
func TestOutsideSessionsOfNewAgentsAreImported(t *testing.T) {
	ui.TakeTurn(t)
	for _, name := range []string{"agy", "cbc"} {
		fakeProgram(t, name)
	}
	data := t.TempDir()
	work := t.TempDir()
	esc := strings.ReplaceAll(work, `\`, `\\`)
	roots := agents.Roots{CodeBuddy: filepath.Join(data, "codebuddy"), Antigravity: filepath.Join(data, "antigravity-cli")}
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(roots.CodeBuddy, "projects", "work", "cb-1.jsonl"),
		`{"timestamp":1794792379609,"type":"message","role":"user","content":[{"type":"input_text","text":"部署说明"}],"sessionId":"cb-1","cwd":"`+esc+`"}`+"\n"+
			`{"type":"ai-title","aiTitle":"整理部署说明","sessionId":"cb-1","cwd":"`+esc+`"}`+"\n")
	write(filepath.Join(roots.Antigravity, "cache", "conversation_metadata.json"),
		`{"conversations":{"ag-1":{"summary":{"ID":"ag-1","Preview":"改写讲稿","NumSteps":2,"WorkspaceURIs":["file:///`+strings.TrimPrefix(filepath.ToSlash(work), "/")+`"]}}}}`)
	write(filepath.Join(roots.Antigravity, "conversations", "ag-1.db"), "SQLite format 3")
	items, err := agents.New(roots, "").Scan(context.Background())
	if err != nil || len(items) != 2 {
		t.Fatalf("catalog %+v %v", items, err)
	}

	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "work", Root: work}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject, a.open[p.ID] = p.ID, true
	a.catalogRecords, a.catalogLoaded = items, true
	a.mergeCatalog()
	tt := newTester(t, a.view, 1440, 900)
	if !tt.HasText("整理部署说明") || !tt.HasText("改写讲稿") {
		t.Fatal("imported sessions not in the sidebar")
	}
	want := map[string][]string{"CodeBuddy Code": {"--resume", "cb-1"}, "Antigravity CLI": {"--conversation", "ag-1"}}
	for _, s := range a.state.Sessions {
		cmd, err := a.resumeCommand(s, p)
		if err != nil || !slices.Equal(cmd[len(cmd)-2:], want[s.Agent]) || s.Cwd != work {
			t.Fatalf("%s resumes with %v %v in %q", s.Agent, cmd, err, s.Cwd)
		}
	}
}

func TestSettingsSetAnAgentsCommand(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 1000)
	tt.Key(ui.Cmd, ui.KeyComma)
	click(t, tt, "Agent")
	click(t, tt, "Codex 启动命令")
	tt.Type("codex --yolo")
	publishFrame(tt)
	if a.state.AgentCommands["Codex"] != "codex --yolo" {
		t.Fatalf("command not kept: %v", a.state.AgentCommands)
	}
}

// fileApp is an app whose project holds a few files, its tree read.
func fileApp(t *testing.T) (*App, *ui.Tester, string) {
	t.Helper()
	a := testApp(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"README.md", "main.go", filepath.Join("src", "app.ts")} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	p := workspace.Project{ID: workspace.ID(), Name: "demo", Root: root}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1440, 900)
	waitFor(t, tt, func() bool { return len(a.fileRows) > 3 })
	return a, tt, root
}

// waitFor runs frames, which take what the background posted, until ok.
func waitFor(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Advance(250 * time.Millisecond)
}

func fileLabel(root, rel string) string { return "文件 " + root + "/" + rel }

func TestFilePanelMakesRenamesAndDeletes(t *testing.T) {
	ui.TakeTurn(t)
	a, tt, root := fileApp(t)

	// A new file goes where the person is: beside the file chosen.
	click(t, tt, fileLabel(root, "src"))
	publishFrame(tt)
	click(t, tt, "新建文件")
	if !a.fileForm.Open || a.fileForm.Dir != "src" {
		t.Fatalf("form %+v", a.fileForm)
	}
	tt.Type("util/strings.go")
	click(t, tt, "创建")
	created := filepath.Join(root, "src", "util", "strings.go")
	waitFor(t, tt, func() bool { _, err := os.Stat(created); return err == nil && !a.fileForm.Open })
	waitFor(t, tt, func() bool { return a.preview != nil && a.preview.Doc != nil })
	if !strings.HasSuffix(a.preview.Doc.Path, "strings.go") || a.fileSel != treeKey(root, filepath.Join("src", "util", "strings.go")) {
		t.Fatalf("new file not opened and chosen: %q", a.fileSel)
	}

	// Rename from the menu; the tab of the file renamed follows it.
	waitFor(t, tt, func() bool { _, ok := tt.Find(fileLabel(root, filepath.Join("src", "util", "strings.go"))); return ok })
	if err := tt.RightClick(fileLabel(root, filepath.Join("src", "util", "strings.go"))); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "重命名…"); err != nil {
		t.Fatal(err)
	}
	if a.fileForm.Name != "strings.go" {
		t.Fatalf("rename form %+v", a.fileForm)
	}
	a.fileForm.Name = "text.go"
	publishFrame(tt)
	click(t, tt, "保存名称")
	renamed := filepath.Join(root, "src", "util", "text.go")
	waitFor(t, tt, func() bool { _, err := os.Stat(renamed); return err == nil })
	waitFor(t, tt, func() bool {
		return slices.ContainsFunc(a.fileTabs, func(p *preview) bool { return strings.HasSuffix(p.Doc.Path, "text.go") })
	})
	if slices.ContainsFunc(a.fileTabs, func(p *preview) bool { return strings.HasSuffix(p.Doc.Path, "strings.go") }) {
		t.Fatal("tab of the old name stayed")
	}

	// A name taken is refused, in the form.
	a.renameEntry(treeNode{Entry: workspace.Entry{Name: "main.go", Path: "main.go"}, Root: root})
	a.fileForm.Name = "README.md"
	a.submitFileForm()
	waitFor(t, tt, func() bool { return a.fileForm.Error != "" })
	if !a.fileForm.Open {
		t.Fatal("refused rename closed the form")
	}
	a.fileForm.Open = false
	publishFrame(tt)
	tt.Advance(time.Second) // past the dialog closing

	// Delete moves to the trash, once agreed, and closes the file's tab.
	var trashed []string
	trashItem = func(path string) error { trashed = append(trashed, path); return os.RemoveAll(path) }
	t.Cleanup(func() { trashItem = func(string) error { return nil } })
	waitFor(t, tt, func() bool { _, ok := tt.Find(fileLabel(root, filepath.Join("src", "util", "text.go"))); return ok })
	if err := tt.RightClick(fileLabel(root, filepath.Join("src", "util", "text.go"))); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "删除"); err != nil {
		t.Fatal(err)
	}
	if !a.confirmOpen {
		t.Fatal("delete did not ask")
	}
	click(t, tt, "确认")
	waitFor(t, tt, func() bool { return len(trashed) == 1 })
	waitFor(t, tt, func() bool { return len(a.fileTabs) == 0 })
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatal("file not deleted")
	}
	// The project's own folders are not renamed or deleted here.
	if err := tt.RightClick(fileLabel(root, "")); err != nil {
		t.Fatal(err)
	}
	if menu := menuItems(tt); slices.Contains(menu, "删除") || slices.Contains(menu, "重命名…") || !slices.Contains(menu, "编辑项目目录…") {
		t.Fatalf("root menu %v", menu)
	}
	closeMenu(tt)
}

func TestFileIconsByKind(t *testing.T) {
	ui.TakeTurn(t)
	for name, want := range map[string]string{
		"main.go": "kind-GO", "App.tsx": "kind-TS", "app.cpp": "kind-C++", "README.md": "kind-info", "notes.md": "kind-markdown",
		"go.sum": "kind-lock", "go.mod": "kind-package", "Dockerfile": "kind-docker", "compose.yaml": "kind-docker",
		"logo.PNG": "kind-image", "notes.txt": "kind-text", "run.ps1": "kind-shell", "style.scss": "kind-code", ".gitignore": "kind-git",
		"data.sql": "kind-database", "a.zip": "kind-archive", "LICENSE": "kind-license", "unknown.qqq": "kind-plain", ".env.local": "kind-key",
		"config.yaml": "kind-config", "x.json": "kind-json", "Main.java": "kind-java", ".bashrc": "kind-shell", `D:\src\lib.rs`: "kind-RS",
	} {
		if got, _ := fileKind(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if icons[want] == nil {
			t.Errorf("no icon %s", want)
		}
	}
}

func TestAgentsBoardGroupsEveryRunningAgent(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.alertDelay = 0
	a.alertFn = func(string, string, string) {}
	p1 := workspace.Project{ID: workspace.ID(), Name: "alpha", Root: t.TempDir()}
	p2 := workspace.Project{ID: workspace.ID(), Name: "beta", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p1, p2}
	a.state.ActiveProject = p1.ID
	var terms []*terminal.Terminal
	add := func(p workspace.Project, agent, name string) string {
		id := workspace.ID()
		a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: agent, Name: name})
		term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true})
		if err != nil {
			t.Fatal(err)
		}
		terms = append(terms, term)
		a.live[id] = &liveSession{Running: true, Created: time.Now(), Term: term}
		return id
	}
	waiting := add(p2, "Claude Code", "修复登录")
	working := add(p1, "Codex", "重构存储")
	quiet := add(p1, "CodeBuddy Code", "整理文档")
	add(p1, "Shell", "终端") // a plain shell is no agent
	t.Cleanup(func() {
		clear(a.live)
		for _, term := range terms {
			_ = term.Close()
		}
	})
	a.setStatus(waiting, a.live[waiting], agentStatus{State: "blocked", Kind: "permission"})
	a.setStatus(working, a.live[working], agentStatus{State: "working"})

	cards := a.agentCards()
	if len(cards) != 3 || cards[0].ID != waiting || cards[1].ID != working || cards[2].ID != quiet {
		t.Fatalf("cards %+v", cards)
	}
	tt := newTester(t, a.view, 1440, 900)
	tt.Key(appMod, ui.KeyA)
	if !a.overviewShown() || !tt.HasText("beta") || !tt.HasText("等待你的确认") || !tt.HasText("修复登录") {
		t.Fatal("board does not show the agents")
	}
	// A card hidden behind the board is not seen by being there.
	a.focused = true
	a.markSeen()
	if !a.live[waiting].Status.needsYou() {
		t.Fatal("board marked a card seen")
	}
	// Filtering to one group, then opening a card in another project.
	if err := tt.Click("工作中"); err != nil || a.agentFilter != groupWorking+1 {
		t.Fatalf("filter %d: %v", a.agentFilter, err)
	}
	// The sidebar keeps all running agents visible while the board is filtered.
	_, waitingVisible := tt.Find(Tf("Agent %s", "修复登录"))
	_, workingVisible := tt.Find(Tf("Agent %s", "重构存储"))
	if waitingVisible || !workingVisible {
		t.Fatal("filter did not narrow the board")
	}
	click(t, tt, "全部")
	click(t, tt, "Agent 修复登录")
	if a.overview || a.state.ActiveProject != p2.ID || a.state.ActiveSession != waiting {
		t.Fatal("card did not bring its terminal forward")
	}
}
