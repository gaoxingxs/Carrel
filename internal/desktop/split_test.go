package desktop

import (
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestTwoAgentsSideBySide(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	alerts := recordAlerts(a)
	a.alertDelay = 0
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	first := fixtureTerminal(t, a, p)
	second := fixtureTerminal(t, a, p)
	a.state.ActiveSession = first
	a.focused = true
	tt := newTester(t, a.view, 1440, 900)

	tt.Key(appMod, ui.KeyBackslash)
	if id, _ := a.besideTerminal(); id != second {
		t.Fatalf("split opened %q", id)
	}
	publishFrame(tt)
	if _, ok := tt.Find("关闭分屏 · " + shortcut("\\")); !ok {
		t.Fatal("beside pane not shown")
	}
	// The pane beside is in view: its agent's states need no alert.
	a.setStatus(second, a.live[second], agentStatus{State: "done"})
	publishFrame(tt)
	if len(*alerts) != 0 || a.live[second].Status.needsYou() {
		t.Fatalf("visible pane alerted: %v", *alerts)
	}

	// Its tab brings it to front; the other moves beside.
	click(t, tt, "终端标签 终端 2")
	if beside, _ := a.besideTerminal(); a.state.ActiveSession != second || beside != first {
		t.Fatalf("swap: front %q beside %q", a.state.ActiveSession, beside)
	}
	click(t, tt, "关闭分屏 · "+shortcut("\\"))
	if id, _ := a.besideTerminal(); id != "" {
		t.Fatal("split not closed")
	}
	tt.Key(appMod, ui.KeyBackslash)
	if id, _ := a.besideTerminal(); id != first {
		t.Fatalf("reopened with %q", id)
	}
	a.closeTerminal(first)
	publishFrame(tt)
	if id, _ := a.besideTerminal(); id != "" {
		t.Fatal("closed terminal still beside")
	}
	tt.Advance(time.Second) // past the tabs' and panes' transitions
	if tt.FrameRequested() {
		t.Fatal("split view keeps requesting frames")
	}
}
