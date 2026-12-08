package desktop

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/i18n"
	"carrel/internal/quota"
	"carrel/internal/usage"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type dailyFixture struct {
	events []usage.Event
	wait   <-chan struct{}
}

func (dailyFixture) ID() string { return "fixture" }
func (dailyFixture) Capabilities() usage.Capabilities {
	return usage.Capabilities{Accounting: true, Timing: true}
}
func (f dailyFixture) Scan(ctx context.Context) usage.Snapshot {
	if f.wait != nil {
		select {
		case <-f.wait:
		case <-ctx.Done():
			return usage.Snapshot{}
		}
	}
	return usage.Snapshot{Events: f.events}
}

type quotaFixture struct{ result quota.Result }

func (f quotaFixture) Observe(context.Context) quota.Result { return f.result }

func setupDaily(a *App) {
	at := time.Now()
	var events []usage.Event
	for n := range 36 {
		src := usage.SourceCLI
		if n%2 != 0 {
			src = usage.SourceDesktop
		}
		model := "gemini-4-neon"
		if n%3 == 0 {
			model = "claude-opus-5"
		}
		events = append(events, usage.Event{Key: fmt.Sprint(n), Agent: "Antigravity CLI", Session: fmt.Sprintf("session-%d", n), Model: model, Time: at.Add(-time.Duration(n) * time.Second), Sources: src, Tokens: usage.Tokens{Input: 1200, Output: 500, CacheRead: 8000}, TTFT: time.Second, Streaming: 5 * time.Second})
	}
	for day := 1; day < 35; day++ {
		for n := 0; n < day%5+3; n++ {
			model := "gemini-4-neon"
			if n%2 == 0 {
				model = "claude-opus-5"
			}
			events = append(events, usage.Event{Key: fmt.Sprintf("old-%d-%d", day, n), Session: "history", Agent: "Antigravity CLI", Model: model, Time: at.AddDate(0, 0, -day), Sources: usage.SourceCLI, Tokens: usage.Tokens{Input: int64(30000 + 1000*n), Output: 500, CacheRead: 8000}, TTFT: time.Second, Streaming: time.Duration(3+day%6) * time.Second})
		}
	}
	s := quota.Snapshot{Scope: strings.Repeat("a", 64), PID: 123, CachedAt: at.Add(-8 * time.Minute), ObservedAt: at}
	for _, group := range []string{"Gemini", "Claude / GPT"} {
		for _, window := range []string{"5h", "weekly"} {
			s.Buckets = append(s.Buckets, quota.Bucket{ID: group + window, Group: group, Window: window, HasRemaining: true, Remaining: .72, Reset: at.Add(time.Hour)})
		}
	}
	a.daily.provider = dailyFixture{events: events}
	a.daily.observer = quotaFixture{quota.Result{Status: quota.Available, Snapshots: []quota.Snapshot{s}}}
}
func waitDaily(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		tt.Frame()
		if a.daily.Loaded && !a.daily.Busy {
			tt.Advance(250 * time.Millisecond)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("daily worker timed out")
}
func TestDailyPopoverPlacementFiltersAndDismissal(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	a.state.Projects = []workspace.Project{{ID: "p", Root: t.TempDir(), Name: "Project"}}
	a.state.ActiveProject = "p"
	a.openers = []opener{fileManager()}
	tt := newTester(t, a.view, 1440, 1000)
	button, ok := tt.Find("Daily agent usage")
	if !ok {
		t.Fatal("missing title-bar button")
	}
	opener, ok := tt.Find("Open with")
	if !ok || button.X+button.W > opener.X {
		t.Fatalf("wrong title-bar order: %v %v", button, opener)
	}
	click(t, tt, "Daily agent usage")
	waitDaily(t, a, tt)
	panel, ok := tt.Find("Daily agent usage panel")
	if !ok || panel.W > 600 || panel.Y < button.Y+button.H || panel.X+panel.W > button.X+button.W+2 {
		t.Fatalf("not anchored below/right: %v %v", button, panel)
	}
	if a.daily.report.Total.Requests != 36 || !tt.HasText("Cost by model") || tt.HasText("Quota snapshot") {
		t.Fatal("missing data")
	}
	// Panel whitespace must not dismiss the popup.
	tt.ClickAt(ui.Point{X: panel.X + 4, Y: panel.Y + 4})
	if !a.daily.Open {
		t.Fatal("inside click dismissed")
	}
	click(t, tt, "CLI")
	waitDaily(t, a, tt)
	if a.daily.report.Total.Requests != 18 {
		t.Fatal("source filter failed")
	}
	click(t, tt, "Call details")
	click(t, tt, "Previous day")
	waitDaily(t, a, tt)
	if a.daily.report.Total.Requests != 4 {
		t.Fatal("date filter failed")
	}
	tt.Key(0, ui.KeyEscape)
	if a.daily.Open || a.daily.provider != nil {
		t.Fatal("Escape did not release accounting state")
	}
	setupDaily(a)
	click(t, tt, "Daily agent usage")
	waitDaily(t, a, tt)
	tt.ClickAt(ui.Point{X: 30, Y: 180})
	if a.daily.Open {
		t.Fatal("outside click did not dismiss")
	}
}
func TestDailyPopoverScreensAndDetails(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	a.showDaily()
	tt := newTester(t, a.view, 1440, 1000)
	waitDaily(t, a, tt)
	for _, theme := range []string{"light", "dark"} {
		a.state.Theme = theme
		publishFrame(tt)
		tt.Advance(time.Second)
		saveTaskShot(t, tt, "daily-"+theme+".png")
	}
	i18n.Set("zh")
	a.state.Theme = "light"
	publishFrame(tt)
	tt.Advance(time.Second)
	saveTaskShot(t, tt, "daily-zh.png")
	i18n.Set("")
	// Every detail type must work even when sessions outnumber models.
	a.daily.View = 1
	a.daily.Tab = 1
	publishFrame(tt)
	tt.Advance(250 * time.Millisecond)
	saveTaskShot(t, tt, "daily-sessions.png")
	a.daily.Tab = 2
	publishFrame(tt)
	e := a.daily.report.Calls[0]
	a.daily.Expanded = e.Key
	publishFrame(tt)
	tt.Advance(250 * time.Millisecond)
	saveTaskShot(t, tt, "daily-calls.png")
	if !tt.HasText("First token 1.00s · generation 5.00s") {
		t.Fatal("call timing detail missing")
	}
	a.daily.View = 2
	publishFrame(tt)
	tt.Advance(250 * time.Millisecond)
	saveTaskShot(t, tt, "daily-speed.png")
	a.daily.View = 3
	publishFrame(tt)
	tt.Advance(250 * time.Millisecond)
	saveTaskShot(t, tt, "daily-quota.png")
	a.daily.View = 0
	publishFrame(tt)
	tt.Resize(800, 600)
	tt.Advance(time.Second)
	p, ok := tt.Find("Daily agent usage panel")
	if !ok || p.X < 0 || p.Y < 35 || p.X+p.W > 800 || p.Y+p.H > 600 {
		t.Fatalf("compact overflow: %+v", p)
	}
	saveTaskShot(t, tt, "daily-compact.png")
	// Compact windows must scroll to ledger rows and across full call timing.
	tt.Scroll(ui.Point{X: p.X + p.W/2, Y: p.Y + p.H - 60}, 0, 420)
	tt.Advance(250 * time.Millisecond)
	day := a.daily.Day.Format("2006-01-02")
	click(t, tt, Tf("Open day %s", day))
	waitDaily(t, a, tt)
	before, ok := tt.Find("Duration")
	if !ok {
		t.Fatal("missing duration column")
	}
	tt.Scroll(ui.Point{X: p.X + 200, Y: p.Y + 320}, 900, 0)
	tt.Advance(250 * time.Millisecond)
	after, ok := tt.Find("Duration")
	if !ok || after.X >= before.X || after.X+after.W > p.X+p.W {
		t.Fatalf("call table failed to scroll: %v %v", before, after)
	}
}

func TestDailyQuotaUnavailableStates(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	a.showDaily()
	a.daily.View = 3
	tt := newTester(t, a.view, 1000, 720)
	waitDaily(t, a, tt)
	for status, label := range map[quota.Status]string{
		quota.Unsupported: "Passive quota is unavailable for this platform or CLI build",
		quota.NotRunning:  "Start Antigravity CLI to observe its quota cache",
		quota.Denied:      "Permission to read the CLI quota cache was denied",
		quota.NoCache:     "Quota cache unavailable",
	} {
		a.daily.quota = quota.Result{Status: status}
		a.daily.quotaDisplay = nil
		publishFrame(tt)
		if !tt.HasText(label) || a.daily.report.Total.Requests != 36 {
			t.Fatalf("%s blocked local accounting", status)
		}
	}
	a.daily.quotaDisplay = a.daily.history.SnapshotsFor(nil, a.daily.Day)
	publishFrame(tt)
	if len(a.daily.quotaDisplay) == 0 || !tt.HasText("Stale cache · Saved snapshot · "+Tf("Cached %s · read %s", a.daily.quotaDisplay[0].CachedAt.Local().Format("01-02 15:04"), a.daily.quotaDisplay[0].ObservedAt.Local().Format("15:04"))) {
		t.Fatal("saved snapshot unavailable after process exit")
	}
}
func TestDailyCancelAndQueuedFilter(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	gate := make(chan struct{})
	f := a.daily.provider.(dailyFixture)
	f.wait = gate
	a.daily.provider = f
	a.showDaily()
	a.daily.Source = 1
	a.refreshDaily(false)
	tt := newTester(t, a.view, 1440, 1000)
	close(gate)
	waitDaily(t, a, tt)
	if a.daily.report.Total.Requests != 18 {
		t.Fatal("queued filter lost scan")
	}
	a.hideDaily()
	publishFrame(tt)
	if a.daily.Open || a.daily.Loaded || len(a.daily.data.Events) > 0 {
		t.Fatal("hidden state retained")
	}
	gate = make(chan struct{})
	f.wait = gate
	a.daily.provider = f
	a.showDaily()
	a.hideDaily()
	for end := time.Now().Add(time.Second); a.daily.Busy && time.Now().Before(end); {
		publishFrame(tt)
		time.Sleep(time.Millisecond)
	}
	if a.daily.Busy {
		t.Fatal("scan did not cancel")
	}
}

func BenchmarkDailyPopoverFrame(b *testing.B) {
	a := testApp(b)
	setupDaily(a)
	f := a.daily.provider.(dailyFixture)
	a.daily.Open = true
	a.daily.Loaded = true
	a.daily.Day = time.Now()
	a.daily.lastScan = time.Now()
	a.daily.report = usage.Daily(f.events, a.daily.Day, 0)
	a.daily.dashboard = usage.BuildDashboard(f.events, nil, usage.DashboardOptions{Now: a.daily.Day, Days: 7})
	a.daily.quota = a.daily.observer.(quotaFixture).result
	a.daily.quotaDisplay = a.daily.quota.Snapshots
	tt := newTester(b, a.view, 1440, 1000)
	tt.Frame()
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Frame()
	}
}

func TestDailyDashboardDrilldownsAndPeriods(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	a.showDaily()
	tt := newTester(t, a.view, 1440, 1000)
	waitDaily(t, a, tt)
	click(t, tt, "30 days")
	waitDaily(t, a, tt)
	if len(a.daily.dashboard.Ledger) != 30 {
		t.Fatal("period selection")
	}
	click(t, tt, "All history")
	waitDaily(t, a, tt)
	if len(a.daily.dashboard.Ledger) != 35 {
		t.Fatal("all history")
	}
	day := a.daily.dashboard.Ledger[len(a.daily.dashboard.Ledger)-1].Date
	click(t, tt, Tf("Open day %s", day.Format("2006-01-02")))
	waitDaily(t, a, tt)
	if a.daily.View != 1 || a.daily.Tab != 2 || a.daily.report.Total.Requests != 36 {
		t.Fatal("day drilldown")
	}
	click(t, tt, "Models")
	publishFrame(tt)
	model := a.daily.dashboard.DetailsModels[0].Key
	click(t, tt, Tf("Inspect %s", model))
	waitDaily(t, a, tt)
	if a.daily.Model != model || a.daily.Tab != 2 || len(a.daily.dashboard.DetailsModels) != 1 {
		t.Fatal("model drilldown")
	}
	click(t, tt, "Sessions")
	publishFrame(tt)
	session := a.daily.dashboard.DetailsSessions[0].Key
	click(t, tt, Tf("Inspect %s", session))
	waitDaily(t, a, tt)
	if a.daily.Session != session || a.daily.report.Total.Requests != 1 {
		t.Fatal("session drilldown")
	}
	click(t, tt, "Cache misses only")
	waitDaily(t, a, tt)
	if a.daily.report.Total.Requests != 0 {
		t.Fatal("miss filter")
	}
}

func TestDailyDashboardMotion(t *testing.T) {
	ui.TakeTurn(t)
	taskEnglish(t)
	a := testApp(t)
	setupDaily(a)
	a.daily.Day = time.Now()
	a.daily.Loaded = true
	a.daily.lastScan = time.Now()
	a.daily.dashboard = usage.BuildDashboard(a.daily.provider.(dailyFixture).events, nil, usage.DashboardOptions{Now: a.daily.Day, Days: 7})
	tt := newTester(t, a.view, 1440, 1000)
	tt.Advance(time.Second)
	a.daily.Open = true
	publishFrame(tt)
	tt.Advance(50 * time.Millisecond)
	publishFrame(tt)
	half, ok := tt.Find("Daily agent usage panel")
	if !ok {
		t.Fatal("panel missing")
	}
	enter := slices.Clone(tt.Image().Pix)
	tt.Advance(250 * time.Millisecond)
	publishFrame(tt)
	full, _ := tt.Find("Daily agent usage panel")
	if half.Y >= full.Y || bytes.Equal(enter, tt.Image().Pix) {
		t.Fatalf("no enter travel: %v %v", half, full)
	}
	a.hideDaily()
	publishFrame(tt)
	tt.Advance(50 * time.Millisecond)
	exit := slices.Clone(tt.Image().Pix)
	tt.Advance(250 * time.Millisecond)
	if bytes.Equal(exit, tt.Image().Pix) {
		t.Fatal("no exit animation")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	a.daily.Loaded = true
	a.daily.Open = true
	publishFrame(tt)
	still, _ := tt.Find("Daily agent usage panel")
	tt.Advance(250 * time.Millisecond)
	rest, _ := tt.Find("Daily agent usage panel")
	if still.Y != rest.Y {
		t.Fatal("reduced motion moved")
	}
	if icons["daily-dashboard"] == icons["usage"] {
		t.Fatal("shared icon")
	}
	if dailyColor("gemini-4-neon") == dailyColor("gemini-4-hydrogen") {
		t.Fatal("common models share chart color")
	}
}
