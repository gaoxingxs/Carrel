package desktop

import (
	"os"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestFolderOutsideGitIsNoError(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "笔记", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1300, 820)
	waitUI(t, tt, func() bool { return !a.loading })
	click(t, tt, "变更")
	if !tt.HasText("不是 Git 仓库") || tt.HasText("fatal") || a.statusText() != "本地工作区" {
		t.Fatalf("non-repository shown as an error: %q", a.gitError)
	}
}

func TestMissingRootOffersToEditTheProject(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	root := t.TempDir()
	p := workspace.Project{ID: workspace.ID(), Name: "已移动", Root: root}
	a.state.Projects = []workspace.Project{p}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	a.selectProject(p.ID)
	tt := newTester(t, a.view, 1300, 820)
	waitUI(t, tt, func() bool { return a.fileErrors[treeKey(root, "")] != "" })
	if !tt.HasText("无法打开主目录") {
		t.Fatal("missing root not explained")
	}
	click(t, tt, "编辑项目")
	if !a.projectForm.Open || a.projectForm.ID != p.ID {
		t.Fatal("edit project not offered")
	}
}

func TestCoreStartFailureCanBeRetried(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_HC=1 and MYGO_GHOSTTY_VT")
	}
	a, c := coreApp(t, t.TempDir())
	filter := a.coreLabels()
	t.Cleanup(func() {
		items, _ := c.List(t.Context(), filter, true)
		for _, item := range items {
			a.discard(c, item.Address, true)
		}
	})
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	s := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: agentCustom, Name: "坏程序", Command: []string{"carrel-no-such-program"}, Created: time.Now()}
	if err := a.launch(s, p); err != nil {
		t.Fatal(err)
	}
	a.terminals = append(a.terminals, s)
	a.state.ActiveSession = s.ID
	tt := newTester(t, a.view, 1300, 820)
	waitUI(t, tt, func() bool { l := a.live[s.ID]; return l != nil && l.StartErr != "" && !l.Running })
	if !tt.HasText("无法启动") || !strings.Contains(a.live[s.ID].StartErr, "carrel-no-such-program") {
		t.Fatalf("start failure not explained: %q", a.live[s.ID].StartErr)
	}
	click(t, tt, "重试")
	if a.state.ActiveSession == s.ID || len(a.terminals) != 1 {
		t.Fatal("retry did not replace the terminal")
	}
	retried := a.state.ActiveSession
	waitUI(t, tt, func() bool { l := a.live[retried]; return l != nil && l.StartErr != "" })
}
