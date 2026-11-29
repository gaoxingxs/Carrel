package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"carrel/internal/agents"
	"carrel/internal/quota"
	"carrel/internal/usage"
	"github.com/egoist/mygo/ui"
)

type dailyPanel struct {
	Open, Busy, Loaded, pending, pendingScan bool
	Day                                      time.Time
	Source, Tab, Page, Process               int
	View, Period, LedgerPage, HourView       int
	Model, Session                           string
	Misses                                   bool
	Expanded                                 string
	provider                                 usage.DailyProvider
	observer                                 quota.Observer
	history                                  quota.History
	historyLoaded                            bool
	cancel                                   context.CancelFunc
	generation                               uint64
	lastScan, lastQuota                      time.Time
	data                                     usage.Snapshot
	report                                   usage.DailyReport
	dashboard                                usage.Dashboard
	quota                                    quota.Result
	quotaDisplay                             []quota.Snapshot
	changes                                  map[string]quota.Change
	historyError                             bool
	ledgerChanges                            map[string][]dailyObservedChange
}

func (a *App) showDaily() {
	u := &a.daily
	u.Open = true
	if u.Day.IsZero() {
		u.Day = time.Now()
	}
	a.refreshDaily(true)
}
func (a *App) hideDaily() {
	u := &a.daily
	u.Open = false
	u.generation++
	u.pending = false
	u.pendingScan = false
	if u.cancel != nil {
		u.cancel()
	}
	u.provider = nil
	u.data = usage.Snapshot{}
	u.report = usage.DailyReport{}
	u.dashboard = usage.Dashboard{}
	u.ledgerChanges = nil
	u.Loaded = false
	// Keep only bounded quota observations and cached locations, never handles.
}
func (a *App) refreshDaily(scan bool) {
	u := &a.daily
	if !u.Open {
		return
	}
	if u.Busy {
		u.pending = true
		u.pendingScan = u.pendingScan || scan
		return
	}
	u.Busy = true
	u.generation++
	gen := u.generation
	ctx, cancel := context.WithCancel(a.ctx)
	u.cancel = cancel
	if u.provider == nil {
		roots := agents.DefaultRoots()
		if a.discoveryRoots != nil {
			roots = *a.discoveryRoots
		}
		u.provider = usage.NewAntigravity(roots.Antigravity, filepath.Join(a.store.Dir, "usage", "daily-index"))
		scan = true
	}
	if u.observer == nil {
		u.observer = quota.NewObserver()
	}
	provider, observer, data := u.provider, u.observer, u.data
	day, source := u.Day, []usage.Source{0, usage.SourceCLI, usage.SourceDesktop}[u.Source]
	process := u.Process
	options := usage.DashboardOptions{Now: time.Now(), Day: day, Source: source, Days: []int{7, 30, 0}[u.Period], Model: u.Model, Session: u.Session, Misses: u.Misses}
	history, loaded, quotaResult := u.history, u.historyLoaded, u.quota
	historyFailed := u.historyError
	readQuota := time.Since(u.lastQuota) >= 30*time.Second
	quotaAt := u.lastQuota
	historyPath := filepath.Join(a.store.Dir, "usage", "quota-observations.json")
	pricePath := filepath.Join(a.store.Dir, "usage", "prices.json")
	go func() {
		defer cancel()
		if scan {
			data = provider.Scan(ctx)
		}
		historyError := historyFailed
		if !loaded {
			var err error
			history, err = quota.ReadHistory(historyPath)
			historyError = err != nil
			loaded = true
		}
		if readQuota && ctx.Err() == nil {
			quotaResult = observer.Observe(ctx)
			quotaAt = time.Now()
			changed := false
			for _, s := range quotaResult.Snapshots {
				changed = history.Add(s) || changed
			}
			if changed && ctx.Err() == nil {
				historyError = history.Save(historyPath) != nil
			}
		}
		prices, err := usage.ReadPrices(pricePath)
		if err != nil {
			data.Diagnostics = append(slices.Clone(data.Diagnostics), usage.Diagnostic{Path: pricePath, Message: err.Error()})
		}
		dashboard := usage.BuildDashboard(data.Events, prices, options)
		display := history.SnapshotsFor(quotaResult.Snapshots, day)
		changes := map[string]quota.Change{}
		for _, s := range display {
			for _, b := range s.Buckets {
				changes[s.Scope+"/"+b.ID+"/"+b.Window] = history.DailyChange(s.Scope, b.ID, b.Window, day)
			}
		}
		ledgerChanges := dailyLedgerChanges(history, display, process, dashboard.Ledger)
		cancelled := ctx.Err() != nil
		a.post(func() {
			u := &a.daily
			u.Busy = false
			if !cancelled && u.Open && u.generation == gen {
				u.data = data
				u.history = history
				u.historyLoaded = loaded
				u.quota = quotaResult
				u.lastQuota = quotaAt
				u.historyError = historyError
				if scan {
					u.lastScan = time.Now()
				}
				if !u.pending {
					u.report = dashboard.Day
					u.dashboard = dashboard
					u.changes = changes
					u.quotaDisplay = display
					u.ledgerChanges = ledgerChanges
					u.Loaded = true
				}
			}
			if u.Open && u.pending {
				scan := u.pendingScan
				u.pending = false
				u.pendingScan = false
				a.refreshDaily(scan)
			}
		})
	}()
}

func (a *App) dailyButton(c *ui.Context) {
	b := iconButton(c, "daily-usage", "daily-dashboard", T("Daily agent usage"))
	if a.daily.Open {
		b.Background(fillActive).TextColor(accentInk)
	}
	b.OnClick(func() {
		if a.daily.Open {
			a.hideDaily()
		} else {
			a.showDaily()
		}
	})
	if a.daily.Open {
		a.dailyPopover(c, b)
	}
}

func (a *App) dailyPopover(c *ui.Context, anchor ui.Element) {
	u := &a.daily
	if a.focused && u.Loaded && !u.Busy {
		if time.Since(u.lastScan) >= 30*time.Second {
			a.refreshDaily(true)
		}
		c.After(30 * time.Second)
	}
	w, h := c.Size()
	ui.Overlay(c.Key("daily-overlay"), func() {
		back := ui.Box(c.Key("daily-backdrop")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Modal().
			Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, ExitDuration: 130 * time.Millisecond, Enter: &ui.Motion{Y: -8}, Exit: &ui.Motion{Y: -5}})
		if back.OverlayShortcut(0, ui.KeyEscape) {
			a.hideDaily()
			return
		}
		back.OnClick(a.hideDaily).Children(func() {
			panel := popoverLook(ui.Column(c.Key("daily-panel"))).Role(ui.RoleDialog).Label(T("Daily agent usage panel")).
				AttachTo(anchor, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(6, 0, 0, 0).Width(min(600, max(280, w-20))).
				Height(min(800, max(200, h-60))).Padding(16).Gap(12)
			// Consume clicks on panel whitespace so they cannot reach the backdrop.
			panel.OnClick(func() {}).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					icon(c, "daily-dashboard").Size(18, 18).TextColor(accentInk)
					ui.Text(c, "Antigravity").FontSize(textTitle).FontWeight(600)
					ui.Spacer(c)
					if u.Busy {
						ui.Text(c, T("Updating…")).FontSize(textSmall).TextColor(faint)
					}
					iconButton(c, "daily-refresh", "refresh", T("Refresh daily usage")).Disabled(u.Busy).OnClick(func() { a.refreshDaily(true) })
					iconButton(c, "daily-close", "close", T("Close daily usage")).OnClick(a.hideDaily)
				})
				ui.Row(c).FillWidth().Gap(8).Wrap().AlignItems(ui.Center).Shrink(0).Children(func() {
					segmented(c.Key("daily-nav"), &u.View, T("Daily ledger"), T("Call details"), T("Speed"), T("Quota")).Label(T("Dashboard pages"))
					ui.Spacer(c)
					segmented(c.Key("daily-source"), &u.Source, T("All sources"), "CLI", T("Desktop")).Label(T("Daily usage source")).OnChange(func() { u.Page = 0; u.Expanded = ""; a.refreshDaily(false) })
				})
				ui.Scroll(c.Key(fmt.Sprintf("daily-scroll-%d", u.View))).Grow(1).MinHeight(0).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(14).Children(func() {
						if !u.Loaded {
							ui.Text(c, T("Reading local usage…")).TextColor(muted).Padding(24, 0)
							return
						}
						switch u.View {
						case 0:
							a.dailyOverview(c)
						case 1:
							a.dailyCalls(c)
						case 2:
							a.dailySpeed(c)
						case 3:
							a.dailyDate(c)
							a.dailyQuota(c)
						}
						if len(u.data.Diagnostics) > 0 {
							ui.Text(c, Tf("%d sources could not be updated", len(u.data.Diagnostics))).FontSize(textSmall).TextColor(muted).Tooltip(T("Showing the last valid records where available."))
						}
						if u.historyError {
							ui.Text(c, T("Quota history could not be saved or loaded")).FontSize(textSmall).TextColor(muted)
						}
					})
				})
			})
		})
	})
}
func (a *App) dailyMove(n int) {
	a.daily.Day = a.daily.Day.AddDate(0, 0, n)
	a.daily.Page = 0
	a.daily.Expanded = ""
	a.daily.Model = ""
	a.daily.Session = ""
	a.refreshDaily(false)
}

func (a *App) dailyQuota(c *ui.Context) {
	u := &a.daily
	ui.Column(c.Key("daily-quota")).FillWidth().Padding(12).Gap(8).Radius(radiusControl).Background(fillHover).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("Quota snapshot")).FontSize(textLabel).FontWeight(600)
			ui.Spacer(c)
			if len(u.quotaDisplay) > 1 {
				names := []string{}
				for _, s := range u.quotaDisplay {
					names = append(names, fmt.Sprintf("CLI · %d · %s", s.PID, s.ObservedAt.Local().Format("01-02 15:04")))
				}
				u.Process = min(u.Process, len(names)-1)
				selected := names[u.Process]
				dropdown(c, "quota-process", &selected, names).Label(T("Quota process")).Width(220).OnChange(func() { u.Process = slices.Index(names, selected); a.refreshDaily(false) })
			}
		})
		if len(u.quotaDisplay) == 0 {
			key := "Quota cache unavailable"
			switch u.quota.Status {
			case quota.NotRunning:
				key = "Start Antigravity CLI to observe its quota cache"
			case quota.Unsupported:
				key = "Passive quota is unavailable for this platform or CLI build"
			case quota.Denied:
				key = "Permission to read the CLI quota cache was denied"
			}
			ui.Text(c, T(key)).FontSize(textSmall).TextColor(muted)
			return
		}
		s := u.quotaDisplay[min(max(0, u.Process), len(u.quotaDisplay)-1)]
		groups := []string{}
		for _, b := range s.Buckets {
			if !slices.Contains(groups, b.Group) {
				groups = append(groups, b.Group)
			}
		}
		for _, group := range groups {
			ui.Column(c.Key("q-" + group)).FillWidth().Gap(5).Children(func() {
				if group != "" {
					ui.Text(c, group).FontSize(textSmall).FontWeight(600)
				}
				for _, b := range s.Buckets {
					if b.Group == group {
						a.dailyBucket(c, s, b)
					}
				}
			})
		}
		label := Tf("Cached %s · read %s", s.CachedAt.Local().Format("01-02 15:04"), s.ObservedAt.Local().Format("15:04"))
		if !slices.ContainsFunc(u.quota.Snapshots, func(v quota.Snapshot) bool { return v.Scope == s.Scope }) {
			label = T("Saved snapshot") + " · " + label
		}
		if s.Stale(time.Now()) {
			label = T("Stale cache") + " · " + label
		}
		ui.Text(c, label).FontSize(textMicro).TextColor(muted)
		ui.Text(c, T("Observed changes in this CLI process only")).FontSize(textMicro).TextColor(faint).Tooltip(T("Not verified account consumption. First samples, resets and gaps establish baselines; account switches cannot be detected."))
	})
}
func (a *App) dailyBucket(c *ui.Context, s quota.Snapshot, b quota.Bucket) {
	window := T("5 hours")
	if b.Window == "weekly" {
		window = T("Weekly")
	}
	remaining := "—"
	if b.HasRemaining && !b.Disabled {
		remaining = Tf("%.1f%% left", b.Remaining*100)
	}
	if b.Disabled {
		remaining = T("Unavailable")
	}
	change := a.daily.changes[s.Scope+"/"+b.ID+"/"+b.Window]
	delta := T("Baseline")
	if change.Samples == 0 {
		delta = T("No observations")
	} else if !change.Baseline {
		delta = Tf("−%.1f pp observed", change.Points)
		if change.Gaps {
			delta += " · " + T("Gaps")
		}
	}
	ui.Column(c.Key(b.ID + b.Window)).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, window).FontSize(textSmall).Width(54)
			ui.Text(c, remaining).FontSize(textSmall).FontWeight(600)
			ui.Spacer(c)
			reset := T("Reset unknown")
			if !b.Reset.IsZero() {
				reset = Tf("Resets %s", b.Reset.Local().Format("01-02 15:04"))
			}
			ui.Text(c, reset).FontSize(textMicro).TextColor(muted)
			ui.Text(c, delta).FontSize(textMicro).TextColor(faint).Tooltip(a.daily.Day.Format("2006-01-02"))
		})
		ui.Box(c).FillWidth().Height(3).Radius(2).Background(edge).Draw(func(p *ui.Painter, r ui.Rect) {
			if b.HasRemaining && !b.Disabled {
				r.W *= float32(b.Remaining)
				p.Fill(r, accentInk, 2)
			}
		})
	})
}
