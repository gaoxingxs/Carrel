package desktop

import (
	"fmt"
	"testing"
	"time"

	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRunningAgentsFoldWhileOverviewOpen(t *testing.T) {
	ui.TakeTurn(t)
	for _, count := range []int{1, 6} {
		for _, collapsed := range []bool{false, true} {
			t.Run(fmt.Sprintf("agents%d/collapsed%v", count, collapsed), func(t *testing.T) {
				a := testApp(t)
				a.runningCollapsed = collapsed
				for i := range count {
					id := fmt.Sprintf("agent-%d", i)
					a.terminals = append(a.terminals, workspace.Session{ID: id, Agent: "Codex", Name: id})
					a.live[id] = &liveSession{Running: true, Created: time.Now()}
				}
				t.Cleanup(func() { clear(a.live) })
				tt := newTester(t, func() {
					mountTestApp(a)
					ui.Current().SetTheme(a.theme)
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(252), s.Height(s.Fill)).Children(a.runningAgentsSection)
						ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
							modelShow(a.overviewShown, a.overviewView)
						})
					})
				}, 1000, 600)
				check := func(wantCollapsed bool) {
					t.Helper()
					_, visible := tt.Find(Tf("Running agent %s", "agent-0"))
					if a.runningCollapsed != wantCollapsed || visible == wantCollapsed {
						t.Fatalf("collapsed=%v visible=%v, want collapsed=%v", a.runningCollapsed, visible, wantCollapsed)
					}
				}
				check(collapsed)
				click(t, tt, T("Agents"))
				check(collapsed)
				for range 2 {
					label := T("Collapse running agents")
					if collapsed {
						label = T("Expand running agents")
					}
					click(t, tt, label)
					collapsed = !collapsed
					check(collapsed)
					if !a.overviewShown() || !tt.HasText(T("All")) {
						t.Fatal("folding the sidebar closed the Agents board")
					}
				}
			})
		}
	}
}
