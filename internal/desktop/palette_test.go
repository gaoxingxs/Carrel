package desktop

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestMatchPrefersWholeAndEarly(t *testing.T) {
	ui.TakeTurn(t)
	if match("补充 Git 快照测试", "快照") < match("检查快速照片", "快照") {
		t.Fatal("contiguous match should win over scattered letters")
	}
	if match("新建终端", "xj") != -1 {
		t.Fatal("letters not in the text matched")
	}
	if match("Open Settings", "os") <= 0 || match("Settings", "set") <= match("Reset", "set") {
		t.Fatal("word starts and early matches should score higher")
	}
}

func TestPaletteFindsAndRuns(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "carrel", Root: t.TempDir()}
	other := workspace.Project{ID: workspace.ID(), Name: "其他项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p, other}
	a.state.ActiveProject = p.ID
	target := workspace.Session{ID: workspace.ID(), ProjectID: other.ID, Agent: "Codex", Name: "补充 Git 快照测试", Updated: time.Now()}
	a.state.Sessions = []workspace.Session{{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "重构会话恢复", Updated: time.Now()}, target}
	tt := newTester(t, a.view, 1300, 820)

	tt.Key(appMod, ui.KeyP)
	if !a.palette.Open {
		t.Fatal("palette did not open")
	}
	tt.Type("快照")
	publishFrame(tt)
	if len(a.palette.shown) == 0 || a.palette.shown[0].Title != target.Name {
		t.Fatalf("best match: %+v", a.palette.shown)
	}
	tt.Key(0, ui.KeyEnter)
	if a.palette.Open || a.state.ActiveSession != target.ID || a.state.ActiveProject != other.ID {
		t.Fatalf("session not opened: active %q project %q", a.state.ActiveSession, a.state.ActiveProject)
	}

	tt.Key(appMod, ui.KeyK)
	tt.Type("zzzz")
	publishFrame(tt)
	if !tt.HasText("没有匹配的结果") {
		t.Fatal("empty result not said")
	}
	for range 4 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("设置")
	publishFrame(tt)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	if !a.settingsOpen {
		t.Fatal("palette action did not run")
	}
}

func TestTerminalKeepsItsCtrlKeys(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" || runtime.GOOS != "windows" {
		t.Skip("requires native terminal library on Windows")
	}
	a := testApp(t)
	go a.monitorProcesses()
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.state.Shell = []string{"powershell.exe", "-NoLogo"}
	tt := newTester(t, a.view, 1200, 700)
	tt.Key(appMod, ui.KeyT)
	first := a.state.ActiveSession
	term := a.live[first].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "PS ") })
	refreshed := a.lastRefresh
	tt.Key(ui.Ctrl, ui.KeyR)
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), "bck-i-search") })
	if !a.lastRefresh.Equal(refreshed) {
		t.Fatal("Ctrl+R refreshed the app instead of reaching the shell")
	}
	tt.Key(0, ui.KeyEscape)

	// Tabs from the keyboard.
	tt.Key(appMod, ui.KeyT)
	second := a.state.ActiveSession
	tt.Key(ui.Ctrl, ui.KeyTab)
	if a.state.ActiveSession != first {
		t.Fatal("Ctrl+Tab did not wrap to the first tab")
	}
	tt.Key(tabMod, ui.Key2)
	if a.state.ActiveSession != second {
		t.Fatal("tab by number failed")
	}
	tt.Key(appMod, ui.KeyW)
	waitUI(t, tt, func() bool { return !a.lifecycle[second] })
	if len(a.terminals) != 1 || a.state.ActiveSession != first {
		t.Fatalf("close terminal shortcut failed: tabs=%d active=%s want=%s notice=%s lifecycle=%v", len(a.terminals), a.state.ActiveSession, first, a.message, a.lifecycle)
	}
}
