package desktop

import (
	"image/png"
	"os"
	"testing"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestScreenshotAgentsAtWork(t *testing.T) {
	out := os.Getenv("AGENTDESK_SCREENSHOT") // a PNG path, for reviewing the layout
	if out == "" {
		t.Skip()
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "agentdesk", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	first := fixtureTerminal(t, a, p)
	second := fixtureTerminal(t, a, p)
	third := fixtureTerminal(t, a, p)
	s1 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "重构会话恢复", Updated: time.Now()}
	s2 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Codex", Name: "补充 Git 快照测试", Updated: time.Now().Add(-time.Minute)}
	s3 := workspace.Session{ID: workspace.ID(), ProjectID: p.ID, Agent: "Claude Code", Name: "检查 macOS 字体", Updated: time.Now().Add(-time.Hour)}
	a.state.Sessions = []workspace.Session{s1, s2, s3}
	a.live[first].SessionID, a.live[second].SessionID, a.live[third].SessionID = s1.ID, s2.ID, s3.ID
	a.live[first].Detected.Name, a.live[second].Detected.Name, a.live[third].Detected.Name = "Claude Code", "Codex", "Claude Code"
	a.live[first].Term.Feed([]byte("\x1b[1m● 正在重构 internal/desktop/sessions.go\x1b[0m\r\n  读取 3 个文件…\r\n"))
	a.live[second].Term.Feed([]byte("codex> 运行 go test ./internal/gitrepo\r\n\x1b[32mok\x1b[0m  agentdesk/internal/gitrepo  3.5s\r\n"))
	a.state.ActiveSession = first
	a.splitID = second
	a.focused = true
	a.setStatus(first, a.live[first], agentStatus{State: "working"})
	a.setStatus(second, a.live[second], agentStatus{State: "done", Seen: true})
	a.setStatus(third, a.live[third], agentStatus{State: "blocked", Kind: "permission", Msg: "允许写入 src/fonts_darwin.go？"})
	a.state.Theme = os.Getenv("AGENTDESK_SCREENSHOT_THEME")
	t.Cleanup(func() { usePalette(true) })
	tt := ui.NewTester(a.view, 1440, 860)
	if os.Getenv("AGENTDESK_SCREENSHOT_SETTINGS") != "" {
		a.openSettings()
	}
	if q, ok := os.LookupEnv("AGENTDESK_SCREENSHOT_PALETTE"); ok {
		a.openPalette()
		a.palette.Query = q
	}
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second) // past every animation
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_ = png.Encode(f, tt.Image())
}
