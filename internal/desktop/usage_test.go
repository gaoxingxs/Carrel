package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/usage"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func waitUsage(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		tt.Frame()
		if a.usage.Loaded && !a.usage.Busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("usage worker timeout: %+v", a.usage.data.Diagnostics)
}

func TestUsageSidebarFiltersPricingAndReturn(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	root := t.TempDir()
	a.discoveryRoots = &agents.Roots{Claude: root}
	project := t.TempDir()
	a.state.Projects = []workspace.Project{{ID: "p", Name: "Test project", Root: project}}
	path := filepath.Join(root, "projects", "p", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"type":"assistant","sessionId":"s","cwd":%q,"timestamp":%q,"message":{"id":"m","model":"fixture/model","usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":80}}}`+"\n", project, time.Now().UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	tt := newTester(t, a.view, 1440, 1000)
	click(t, tt, "Usage")
	waitUsage(t, a, tt)
	if a.usage.report.Total.Tokens.Total() != 200 || !tt.HasText("Tokens processed") {
		t.Fatal("usage not displayed")
	}
	// Queue a filter before the initial scan publishes its snapshot. Frames
	// pump a.post, so this does not depend on worker scheduling or disk speed.
	a.hideUsage()
	a.showUsage()
	a.usage.Model = "fixture/model"
	a.refreshUsage(false)
	waitUsage(t, a, tt)
	if a.usage.report.Total.Tokens.Total() != 200 {
		t.Fatal("filter queued during scan lost newly loaded facts")
	}
	a.usage.Model = ""
	click(t, tt, "Usage source")
	option, ok := tt.AccessByRole(ui.RoleListItem, "CodeBuddy Code")
	if !ok {
		t.Fatal("default agent missing")
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + 10, Y: option.Bounds.Y + 10})
	waitUsage(t, a, tt)
	if a.usage.report.Total.Requests != 0 || !tt.HasText("No usage in this period") {
		t.Fatal("source filter not applied")
	}
	click(t, tt, "Usage source")
	option, ok = tt.AccessByRole(ui.RoleListItem, "All agents")
	if !ok {
		t.Fatal("all sources missing")
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + 10, Y: option.Bounds.Y + 10})
	waitUsage(t, a, tt)
	a.openUsagePricing()
	publishFrame(tt)
	tt.Advance(time.Second)
	for _, name := range []string{"Fresh input", "Output", "Cache read", "Cache write"} {
		typeField(t, tt, name+" price", "1")
	}
	click(t, tt, "Save prices")
	until := time.Now().Add(5 * time.Second)
	for a.usage.pricing.Busy && time.Now().Before(until) {
		publishFrame(tt)
		time.Sleep(10 * time.Millisecond)
	}
	waitUsage(t, a, tt)
	if a.usage.report.Total.PricedTokens != 200 || a.usage.report.Total.Cost <= 0 {
		t.Fatal("saved prices not applied")
	}
	click(t, tt, "Tasks")
	if a.usage.Open || a.usage.index != nil || len(a.usage.data.Events) > 0 {
		t.Fatal("hidden usage retains raw facts")
	}
	click(t, tt, "Usage")
	waitUsage(t, a, tt)
	click(t, tt, "Close usage")
	if a.usage.Open {
		t.Fatal("close failed")
	}
}

func usageDemo(a *App, n int) {
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	var events []usage.Event
	models := []string{"claude-sonnet-demo", "gpt-demo", "gemini-demo", "hy4-demo", "deepseek-demo", "opencode-demo"}
	for j := range n {
		k := j % 6
		at := today.AddDate(0, 0, -j%30).Add(9 * time.Hour)
		tokens := usage.Tokens{Input: int64(1200 + j%11*70), Output: int64(450 + j%7*45), CacheRead: int64(14000 + j%13*900), CacheWrite: int64(j % 3 * 500)}
		events = append(events, usage.Event{Key: fmt.Sprint(j), Agent: defaultAgents[k], Session: fmt.Sprintf("session-%d", j%120), Cwd: "D:/dev/carrel", Model: models[k], Time: at, Tokens: tokens, Cost: float64(tokens.Total()) / 1e6, HasCost: k < 4})
	}
	u := &a.usage
	u.Open, u.Loaded = true, true
	u.Days = 30
	u.lastScan = time.Now()
	u.data = usage.Snapshot{Events: events, Stats: usage.ScanStats{Files: 120}}
	u.models = models
	u.report = usage.Aggregate(events, usage.Filter{Since: today.AddDate(0, 0, -29), Until: today.AddDate(0, 0, 1)})
	for j, g := range u.report.Conversations {
		u.rows = append(u.rows, usageRow{Group: g, Title: []string{"Improve terminal reconnect", "Design local usage analytics", "Review native UI rendering", "Optimize session discovery"}[j%4], Project: "Carrel"})
	}
	u.projects = []usage.Group{{Key: "Carrel", Tokens: u.report.Total.Tokens.Sub(usage.Tokens{CacheRead: 4e6})}, {Key: "codeg", Tokens: usage.Tokens{CacheRead: 3e6}}, {Key: "hydro-sentry", Tokens: usage.Tokens{CacheRead: 1e6}}}
}

func TestUsageNativeScreens(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	usageDemo(a, 720)
	tt := newTester(t, a.view, 1440, 1000)
	for _, theme := range []string{"dark", "light"} {
		a.state.Theme = theme
		publishFrame(tt)
		tt.Advance(time.Second)
		if !tt.HasText("Tokens processed") || !tt.HasText("Daily usage") {
			t.Fatal("metrics missing")
		}
		saveTaskShot(t, tt, "usage-"+theme+".png")
	}
	a.state.Theme = "dark"
	a.state.SidebarWidth = 300
	tt.Resize(1000, 720)
	tt.Advance(time.Second)
	if r, ok := tt.Find("Close usage"); !ok || r.X+r.W > 1000 {
		t.Fatalf("compact overflow: %+v", r)
	}
	saveTaskShot(t, tt, "usage-compact.png")
}

func BenchmarkUsageFrame(b *testing.B) {
	a := testApp(b)
	usageDemo(a, 10000)
	tt := newTester(b, a.view, 1440, 1000)
	tt.Frame()
	tt.Advance(time.Second)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}

func TestUsageSupportsEveryDefaultAgent(t *testing.T) {
	ui.TakeTurn(t)
	i := usage.New(agents.Roots{}, "")
	s := i.Scan(t.Context())
	names := map[string]bool{}
	for _, src := range s.Sources {
		names[src.Agent] = true
	}
	for _, agent := range defaultAgents {
		if !names[agent] {
			t.Fatalf("usage has no adapter for default agent %s", agent)
		}
	}
}
