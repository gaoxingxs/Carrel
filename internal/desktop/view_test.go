package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testApp(t testing.TB) *App {
	t.Helper()
	store, state, err := workspace.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(store, state)
	t.Cleanup(a.shutdown)
	return a
}

func TestTerminalNativePaint(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("run after mygo build with MYGO_GHOSTTY_VT set")
	}
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminal.DarkTheme(), NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	tt := newTester(t, func() { terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill)) }, 900, 500)
	term.Feed([]byte("Native terminal paint verification\r\n\x1b[32mVISIBLE OUTPUT\x1b[0m\r\n中文输入测试\r\n"))
	publishFrame(tt)
	path := filepath.Join("..", "..", "artifacts", "terminal-paint.png")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	// Text() proves parsing; colored pixels prove native paint includes the output.
	img := tt.Image()
	colored := 0
	for y := 0; y < 90; y++ {
		for x := 0; x < 600; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			// DarkTheme's green is #0dbc79: it contains blue too. Font
			// antialiasing varies, so require a clearly green-dominant glyph.
			if g > r+30*257 && g > b+30*257 {
				colored++
			}
		}
	}
	if colored < 10 {
		t.Fatalf("terminal parsed text but did not paint it: %d green pixels; text=%q", colored, term.Text())
	}
}
func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func typeField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	f, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("input not found: %s", label)
	}
	r := f.Bounds
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Type(value)
}

func TestNativeWorkspaceForms(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1440, 900)
	if !tt.HasText("让每个 Agent，各就其位。") {
		t.Fatal("empty state missing")
	}
	click(t, tt, "添加第一个项目")
	if !tt.HasText("附加目录") {
		t.Fatal("multi-directory form missing")
	}
	typeField(t, tt, "项目名称", "我的工作区")
	root := t.TempDir()
	typeField(t, tt, "主目录", root)
	typeField(t, tt, "附加目录", t.TempDir()+"\n"+filepath.Dir(root))
	click(t, tt, "保存项目")
	deadline := time.Now().Add(5 * time.Second)
	for a.projectForm.Open && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
	}
	if len(a.state.Projects) != 1 || len(a.state.Projects[0].Extra) != 2 {
		t.Fatalf("project not created: %s", a.projectForm.Error)
	}
	click(t, tt, "启动 Agent…")
	if !tt.HasText("启动会话") {
		t.Fatal("session form did not open")
	}
	click(t, tt, "取消")
	click(t, tt, "变更")
	if a.panel != panelChanges {
		t.Fatal("tab switch failed")
	}
	tt.Key(appMod, ui.KeyB)
	if !a.focusMode {
		t.Fatal("focus shortcut failed")
	}
	tt.Key(appMod, ui.KeyB)
	tt.Resize(1000, 640)
	if _, ok := tt.Find("设置 · " + cmdShortcut(",")); !ok {
		t.Fatal("compact layout lost controls")
	}
}

func TestSessionRenameAndFilter(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject, a.open[p.ID] = p.ID, true
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "实现原生终端", Updated: time.Now()}, {ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "检查 Git 图谱", Updated: time.Now().Add(-time.Hour)}}
	tt := newTester(t, a.view, 1440, 900)
	if err := tt.RightClick("会话 实现原生终端"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tt, "重命名"); err != nil {
		t.Fatal(err)
	}
	a.renameText = "终端输入与布局"
	publishFrame(tt)
	click(t, tt, "保存名称")
	if a.state.Sessions[0].Name != "终端输入与布局" {
		t.Fatal("rename not saved")
	}
	click(t, tt, T("Search projects and conversations"))
	tt.Type("图谱")
	tt.Advance(time.Second)
	if tt.HasText("终端输入与布局") || !tt.HasText("检查 Git 图谱") {
		t.Fatal("filter failed")
	}
	tt.Advance(time.Second) // past the hover and focus fades
	if tt.FrameRequested() {
		t.Fatal("idle UI continually requests frames")
	}
}

func TestNativeScreenshots(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "原生终端与会话管理", Updated: time.Now()}, {ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "检查 Git 分支与合并", Updated: time.Now().Add(-time.Hour)}, {ID: workspace.ID(), ProjectID: p.ID, Agent: "Gemini CLI", Name: "梳理项目结构", Updated: time.Now().Add(-2 * time.Hour)}}
	a.fileRows = []treeNode{{Entry: workspace.Entry{Name: "Carrel", Dir: true}, Root: p.Root}, {Entry: workspace.Entry{Name: "internal", Path: "internal", Dir: true}, Root: p.Root, Depth: 1}, {Entry: workspace.Entry{Name: "main.go", Path: "main.go"}, Root: p.Root, Depth: 1}, {Entry: workspace.Entry{Name: "go.mod", Path: "go.mod"}, Root: p.Root, Depth: 1}, {Entry: workspace.Entry{Name: "mygo.json", Path: "mygo.json"}, Root: p.Root, Depth: 1}, {Entry: workspace.Entry{Name: "README.md", Path: "README.md"}, Root: p.Root, Depth: 1}}
	a.expanded[treeKey(p.Root, "")] = true
	tt := newTester(t, a.view, 1440, 900)
	dir := filepath.Join("..", "..", "artifacts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	save := func(name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("native-welcome.png")
	click(t, tt, "添加项目")
	save("native-project-dialog.png")
}

func TestSecondLaunchProjectArgument(t *testing.T) {
	ui.TakeTurn(t)
	cwd := t.TempDir()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"Carrel.exe", "--project", "repo"}, filepath.Join(cwd, "repo")},
		{[]string{"Carrel.exe", "--data", "x", "-project=" + cwd}, cwd},
		{[]string{"Carrel.exe"}, ""},
		{[]string{"Carrel.exe", "--project"}, ""},
	} {
		if got := projectArg(tc.args, cwd); got != tc.want {
			t.Fatalf("%v: %q", tc.args, got)
		}
	}
	a := testApp(t)
	p, err := workspace.NormalizeProject(workspace.Project{Root: cwd})
	if err != nil {
		t.Fatal(err)
	}
	id := a.addProject(p)
	again, _ := workspace.NormalizeProject(workspace.Project{Root: cwd})
	if a.addProject(again) != id || len(a.state.Projects) != 1 {
		t.Fatal("same folder added twice")
	}
}

func TestOlderSessionsFoldBehindShowMore(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "Carrel", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject, a.open[p.ID] = p.ID, true
	for i := range 8 {
		a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: fmt.Sprintf("会话 %d", i), Updated: time.Now().Add(-time.Duration(i) * time.Hour)})
	}
	// The oldest is in front, so it stays listed.
	a.state.ActiveSession = a.state.Sessions[7].ID
	tt := newTester(t, a.view, 1440, 900)
	if !tt.HasText("会话 4") || tt.HasText("会话 5") || !tt.HasText("会话 7") || !tt.HasText("显示更多 · 2") {
		t.Fatal("older sessions not folded behind show more")
	}
	click(t, tt, "显示更多 · 2")
	tt.Advance(time.Second)
	if !tt.HasText("会话 5") || !tt.HasText("收起") {
		t.Fatal("show more did not list them all")
	}
	click(t, tt, "收起")
	tt.Advance(time.Second)
	if tt.HasText("会话 5") {
		t.Fatal("did not fold again")
	}
	a.search = "会话 6"
	publishFrame(tt)
	if !tt.HasText("会话 6") || tt.HasText("显示更多") {
		t.Fatal("a search should list every match")
	}
	a.search = ""
	publishFrame(tt)
	if err := tt.RightClick("项目 Carrel"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(menuItems(tt), openLabel(fileManager())) {
		t.Fatalf("no file manager in the project menu: %v", menuItems(tt))
	}
}
