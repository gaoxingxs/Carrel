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
	"github.com/egoist/mygo/style"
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

func (a *App) dailyButton() {
	b := iconButton("daily-usage", "daily-dashboard", T("Daily agent usage"))
	b.Style(styleWhen(func() bool { return a.daily.Open }, func() style.Attr { return style.Of(style.Background(fillActive), style.TextColor(accentInk)) }))
	b.OnClick(modelAction(func() {
		if a.daily.Open {
			a.hideDaily()
		} else {
			a.showDaily()
		}
	}))
	a.dailyPopover(b)
}

func (a *App) dailyPopover(anchor ui.Element) {
	c := ui.Current()
	u := &a.daily
	open := bindField(&u.Open)
	ui.Watch(open.Get, func(on, prev bool) {
		if prev && !on {
			a.hideDaily()
		}
	})
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		repeatEvery(30*time.Second, modelAction(func() {
			if a.focused && u.Loaded && !u.Busy {
				a.refreshDaily(true)
			}
		}))
		size := c.Size()
		travel := float32(-8)
		if ui.Untrack(c.Preferences).ReduceMotion {
			travel = 0
		}
		panel.Style(style.Enter(style.Opacity(0), style.Y(travel)), style.Exit(style.Opacity(0), style.Y(travel)), ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: easeFluid}, ExitDuration: 150 * time.Millisecond}))
		popoverLook(panel).Key("daily-panel").Role(ui.RoleDialog).Label(T("Daily agent usage panel")).Style(style.Width(func() float32 { return min(600, max(280, size.Get().Width-20)) }), style.Height(func() float32 { return min(800, max(200, size.Get().Height-60)) }), style.Padding(16), style.Gap(12)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
				icon("daily-dashboard").Style(style.Width(18), style.Height(18), themeStyle(func() style.Attr {
					return style.TextColor(accentInk)
				}))
				ui.Text("Antigravity").Style(themeStyle(func() style.Attr {
					return style.FontSize(textTitle)
				}), style.FontWeight(600))
				ui.Spacer()
				modelShow(func() bool { return u.Busy }, func() {
					ui.Text(T("Updating…")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				})
				iconButton("daily-refresh", "refresh", T("Refresh daily usage")).Disabled(modelValue(func() bool { return u.Busy })).OnClick(modelAction(func() { a.refreshDaily(true) }))
				iconButton("daily-close", "close", T("Close daily usage")).OnClick(modelAction(a.hideDaily))
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				segmented(&u.View, T("Daily ledger"), T("Call details"), T("Speed"), T("Quota")).Label(T("Dashboard pages"))
				ui.Spacer()
				segmented(&u.Source, T("All sources"), "CLI", T("Desktop")).Label(T("Daily usage source")).OnChange(modelAction(func() { u.Page = 0; u.Expanded = ""; a.refreshDaily(false) }))
			})
			ui.ScrollView().Key(fmt.Sprintf("daily-scroll-%d", u.View)).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
					modelSection(func() any {
						return []any{
							appearance(), u.Loaded, u.Day, u.View, u.Period, u.Tab, u.Page, u.LedgerPage, u.HourView, u.Process, u.Model, u.Session, u.Misses, u.Expanded,
							u.dashboard, u.quota, u.quotaDisplay, u.changes, u.ledgerChanges, u.data.Diagnostics, u.historyError,
						}
					}, func() {
						if !u.Loaded {
							ui.Text(T("Reading local usage…")).Style(themeStyle(func() style.Attr {
								return style.TextColor(muted)
							}), style.Padding(24, 0))
							return
						}
						switch u.View {
						case 0:
							a.dailyOverview()
						case 1:
							a.dailyCalls()
						case 2:
							a.dailySpeed()
						case 3:
							a.dailyDate()
							a.dailyQuota()
						}
						if len(u.data.Diagnostics) > 0 {
							ui.Text(Tf("%d sources could not be updated", len(u.data.Diagnostics))).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(muted)
							})).Tooltip(T("Showing the last valid records where available."))
						}
						if u.historyError {
							ui.Text(T("Quota history could not be saved or loaded")).Style(themeStyle(func() style.Attr {
								return style.FontSize(textSmall)
							}), themeStyle(func() style.Attr {
								return style.TextColor(muted)
							}))
						}
					})
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: 6})
}

func (a *App) dailyMove(n int) {
	a.daily.Day = a.daily.Day.AddDate(0, 0, n)
	a.daily.Page = 0
	a.daily.Expanded = ""
	a.daily.Model = ""
	a.daily.Session = ""
	a.refreshDaily(false)
}

func (a *App) dailyQuota() {
	u := &a.daily
	ui.Column().Key("daily-quota").Style(style.Width(style.Fill), style.Padding(12), style.Gap(8), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fillHover)
	})).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Text(T("Quota snapshot")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textLabel)
			}), style.FontWeight(600))
			ui.Spacer()
			if len(u.quotaDisplay) > 1 {
				names := []string{}
				for _, s := range u.quotaDisplay {
					names = append(names, fmt.Sprintf("CLI · %d · %s", s.PID, s.ObservedAt.Local().Format("01-02 15:04")))
				}
				u.Process = min(u.Process, len(names)-1)
				selected := names[u.Process]
				dropdown("quota-process", &selected, names).Label(T("Quota process")).Style(style.Width(220)).OnChange(modelAction(func() { u.Process = slices.Index(names, selected); a.refreshDaily(false) }))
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
			ui.Text(T(key)).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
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
			ui.Column().Key("q-"+group).Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
				if group != "" {
					ui.Text(group).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), style.FontWeight(600))
				}
				for _, b := range s.Buckets {
					if b.Group == group {
						a.dailyBucket(s, b)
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
		ui.Text(label).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Text(T("Observed changes in this CLI process only")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		})).Tooltip(T("Not verified account consumption. First samples, resets and gaps establish baselines; account switches cannot be detected."))
	})
}
func (a *App) dailyBucket(s quota.Snapshot, b quota.Bucket) {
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
	ui.Column().Key(b.ID+b.Window).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Text(window).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.Width(54))
			ui.Text(remaining).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.FontWeight(600))
			ui.Spacer()
			reset := T("Reset unknown")
			if !b.Reset.IsZero() {
				reset = Tf("Resets %s", b.Reset.Local().Format("01-02 15:04"))
			}
			ui.Text(reset).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
			ui.Text(delta).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			})).Tooltip(modelValue(func() string {
				return a.daily.Day.Format("2006-01-02")
			}))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(3), style.Radius(2), themeStyle(func() style.Attr {
			return style.Background(edge)
		})).Draw(func(p *ui.Painter, r ui.Rect) {
			if b.HasRemaining && !b.Disabled {
				r.W *= float32(b.Remaining)
				p.Fill(r, accentInk, 2)
			}
		})
	})
}
