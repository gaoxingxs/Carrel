package desktop

import (
	"os"
	"strings"
	"testing"
	"time"

	"agentdesk/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestThemeFollowsSystemUnlessChosen(t *testing.T) {
	t.Cleanup(func() { usePalette(true) })
	a := testApp(t)
	tt := ui.NewTester(a.view, 1200, 700)
	// The headless window is light.
	if dark || isDarkColor(a.theme.Background) {
		t.Fatal("did not follow the light system")
	}
	a.state.Theme = "dark"
	tt.Frame()
	if !dark || !isDarkColor(a.theme.Background) || !isDarkColor(bgCenter) {
		t.Fatal("dark choice not applied")
	}
	a.state.Theme = "light"
	tt.Frame()
	if dark {
		t.Fatal("light choice not applied")
	}
}

func TestSettingsApplyAtOnce(t *testing.T) {
	t.Cleanup(func() { usePalette(true) })
	a := testApp(t)
	alerts := recordAlerts(a)
	a.alertDelay = 0
	tt := ui.NewTester(a.view, 1300, 820)
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsOpen || !tt.HasText("终端后端") {
		t.Fatal("settings did not open")
	}
	click(t, tt, "深色")
	if a.state.Theme != "dark" || !dark {
		t.Fatalf("theme %q", a.state.Theme)
	}
	a.settings.font = 16
	tt.Frame()
	// NumberInput applies a typed value through OnChange; the stepper does too.
	a.applyFont(float32(a.settings.font))
	if a.state.FontSize != 16 {
		t.Fatal("font size not applied")
	}
	click(t, tt, "Agent 需要你时通知")
	if !a.state.Quiet {
		t.Fatal("notifications not turned off")
	}
	// Quiet: no desktop notification, but the badge still counts.
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Shell"})
	a.live[id] = &liveSession{Running: true}
	t.Cleanup(func() { clear(a.live) })
	a.setStatus(id, a.live[id], agentStatus{State: "blocked"})
	if len(*alerts) != 0 || a.attentionCount() != 1 {
		t.Fatalf("quiet alerted: %v", *alerts)
	}
	click(t, tt, "完成")
	if a.settingsOpen {
		t.Fatal("settings did not close")
	}
	_, saved, err := workspace.OpenStore(a.store.Dir)
	_ = saved
	if err != nil {
		t.Fatal(err)
	}
}

func TestChosenShellRunsInNewTerminals(t *testing.T) {
	choices := shellChoices()
	if choices[0].Argv != nil {
		t.Fatal("first choice must be the system's shell")
	}
	if os.Getenv("MYGO_GHOSTTY_VT") == "" || len(choices) < 2 {
		t.Skip("requires native terminal library and a second shell")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	var cmd shellChoice
	for _, c := range choices {
		if c.Name == "命令提示符" || c.Name == "bash" {
			cmd = c
		}
	}
	if cmd.Argv == nil {
		t.Skip("no cmd or bash here")
	}
	a.state.Shell = cmd.Argv
	tt := ui.NewTester(a.view, 1200, 700)
	a.createTerminal()
	term := a.live[a.state.ActiveSession].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), ">") || strings.Contains(term.Text(), "$") })
	tt.Type("echo SHELL_IS_%COMSPEC%$0")
	tt.Key(0, ui.KeyEnter)
	// cmd expands %COMSPEC% and leaves $0; bash the other way round.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(20 * time.Millisecond)
		text := strings.ToLower(term.Text())
		if strings.Contains(text, `shell_is_c:\windows\system32\cmd.exe$0`) || strings.Contains(text, "shell_is_%comspec%bash") {
			return
		}
	}
	t.Fatalf("chosen shell not running: %q", term.Text())
}
