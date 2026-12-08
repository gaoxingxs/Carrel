package desktop

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"carrel/internal/agents"
	"carrel/internal/usage"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type usagePanel struct {
	Open, Busy, Loaded, pending, pendingScan bool
	Days                                     int
	Agent, Project, Model                    string
	index                                    *usage.Index
	cancel                                   context.CancelFunc
	generation                               uint64
	lastScan                                 time.Time
	data                                     usage.Snapshot
	report                                   usage.Report
	prices                                   usage.Prices
	models                                   []string
	rows                                     []usageRow
	previous                                 usage.Group
	projects                                 []usage.Group
	Breakdown                                int
	Diagnostics                              bool
	Sources                                  bool
	pricing                                  usagePricing
}
type usageRow struct {
	usage.Group
	Title, Project string
}
type usagePricing struct {
	Open, Busy                        bool
	Model                             string
	Input, Output, Read, Write, Error string
}

func (a *App) showUsage() {
	a.tasks.Open = false
	a.focusMode = false
	a.usage.Open = true
	if a.usage.Days == 0 {
		a.usage.Days = 30
	}
	a.refreshUsage(true)
}
func (a *App) hideUsage() {
	u := &a.usage
	if !u.Open {
		return
	}
	u.Open = false
	u.generation++
	u.pending = false
	u.pendingScan = false
	if u.cancel != nil {
		u.cancel()
	}
	u.Sources, u.Diagnostics, u.pricing.Open = false, false, false
	// Keep the compact report, release raw facts and per-file dedup maps.
	u.index = nil
	u.data = usage.Snapshot{}
	u.Loaded = false
}

func (a *App) refreshUsage(scan bool) {
	u := &a.usage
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
	if u.index == nil {
		roots := agents.DefaultRoots()
		if a.discoveryRoots != nil {
			roots = *a.discoveryRoots
		}
		u.index = usage.New(roots, filepath.Join(a.store.Dir, "usage", "index"))
		scan = true
	}
	index, data := u.index, u.data
	days := u.Days
	if days == 0 {
		days = 30
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	filter := usage.Filter{Since: today.AddDate(0, 0, -days+1), Until: today.AddDate(0, 0, 1), Agent: u.Agent, Model: u.Model, Location: time.Local}
	projectID := u.Project
	projects := slices.Clone(a.state.Projects)
	worktrees := slices.Clone(a.state.Worktrees)
	// Snapshot roots before the worker starts; no worker reads mutable UI state.
	for n := range projects {
		projects[n].Extra = slices.Clone(projects[n].Extra)
	}
	type projectRoot struct {
		path, id, name string
		score          int
	}
	var roots []projectRoot
	for _, p := range projects {
		for n, root := range p.Roots() {
			score := len(root) * 2
			if n == 0 {
				score++
			}
			roots = append(roots, projectRoot{root, p.ID, p.Name, score})
		}
		for _, w := range worktrees {
			if w.ProjectID == p.ID {
				roots = append(roots, projectRoot{w.Path, p.ID, p.Name, len(w.Path) * 2})
			}
		}
	}
	projectMemo := map[string][2]string{}
	projectFor := func(cwd string) (string, string) {
		if pair, ok := projectMemo[cwd]; ok {
			return pair[0], pair[1]
		}
		best := -1
		id, name := "", ""
		for _, root := range roots {
			if cwd != "" && workspace.Within(root.path, cwd) && root.score > best {
				best, id, name = root.score, root.id, root.name
			}
		}
		projectMemo[cwd] = [2]string{id, name}
		return id, name
	}
	if projectID != "" {
		filter.MatchProject = func(cwd string) bool { id, _ := projectFor(cwd); return id == projectID }
	}
	titles := map[string]string{}
	for _, s := range a.state.Sessions {
		if s.ExternalID != "" {
			titles[s.Agent+"\x00"+s.ExternalID] = s.Name
		}
	}
	pricePath := filepath.Join(a.store.Dir, "usage", "prices.json")
	go func() {
		defer cancel()
		if scan {
			data = index.Scan(ctx)
		}
		prices, err := usage.ReadPrices(pricePath)
		if err != nil {
			data.Diagnostics = append(slices.Clone(data.Diagnostics), usage.Diagnostic{Path: pricePath, Message: err.Error()})
		}
		events := usage.Price(data.Events, prices)
		report := usage.Aggregate(events, filter)
		before := filter
		before.Since, before.Until = filter.Since.AddDate(0, 0, -days), filter.Since
		previous := usage.Total(events, before)
		models := []string{}
		seen := map[string]bool{}
		for _, e := range data.Events {
			if !seen[e.Model] {
				seen[e.Model] = true
				models = append(models, e.Model)
			}
		}
		slices.Sort(models)
		rows := make([]usageRow, 0, len(report.Conversations))
		for _, g := range report.Conversations {
			title := titles[g.Key]
			if title == "" {
				_, id, _ := strings.Cut(g.Key, "\x00")
				title = g.Agent + " · " + shortID(id)
			}
			_, project := projectFor(g.Cwd)
			if project == "" {
				project = filepath.Base(g.Cwd)
				if g.Cwd == "" {
					project = T("Unassigned")
				}
			}
			rows = append(rows, usageRow{g, title, project})
		}
		// Projects, as the models and agents, largest first.
		byProject := map[string]*usage.Group{}
		for _, row := range rows {
			g := byProject[row.Project]
			if g == nil {
				g = &usage.Group{Key: row.Project}
				byProject[row.Project] = g
			}
			g.Tokens = g.Tokens.Add(row.Tokens)
			g.Requests += row.Requests
		}
		projects := make([]usage.Group, 0, len(byProject))
		for _, g := range byProject {
			projects = append(projects, *g)
		}
		slices.SortFunc(projects, func(x, y usage.Group) int {
			return cmp.Or(cmp.Compare(y.Tokens.Total(), x.Tokens.Total()), cmp.Compare(x.Key, y.Key))
		})
		cancelled := ctx.Err() != nil
		a.post(func() {
			u := &a.usage
			u.Busy = false
			if u.Open && u.generation == gen && !cancelled {
				// A filter queued during a scan must aggregate the newly read facts.
				// Only its obsolete presentation is discarded.
				u.data = data
				if scan {
					u.lastScan = time.Now()
				}
				if !u.pending {
					u.report, u.prices, u.models, u.rows = report, prices, models, rows
					u.previous, u.projects = previous, projects
					u.Loaded = true
				}
			}
			if u.pending && u.Open {
				scan := u.pendingScan
				u.pending, u.pendingScan = false, false
				a.refreshUsage(scan)
			}
		})
	}()
}

func shortID(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
func tokenNumber(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return strconv.FormatInt(n, 10)
}
func usagePercent(n, d int64) string {
	if d == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", float64(n)*100/float64(d))
}

// usageButton sits at the sidebar's foot, lit while usage is open.
func (a *App) usageButton() {
	b := iconButton("usage-button", "usage", T("Usage"))
	if a.usage.Open {
		b.Style(themeStyle(func() style.Attr {
			return style.Background(fillActive)
		})).Style(themeStyle(func() style.Attr {
			return style.TextColor(accentInk)
		}))
	}
	b.OnClick(modelAction(func() {
		if a.usage.Open {
			a.hideUsage()
		} else {
			a.showUsage()
		}
	}))
}

// usagePeriods are the periods the page shows, in days.
var usagePeriods = []int{1, 7, 30, 90}

func (a *App) usageView() {
	u := &a.usage
	repeatEvery(10*time.Second, modelAction(func() {
		if a.focused && u.Loaded && !u.Busy {
			a.refreshUsage(true)
		}
	}))
	body := card(ui.Column().Key("usage-panel").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)), &bgCenter)
	size := body.Size()
	compactValue := ui.NewMemo(func() bool { return size.Get().Width < 760 })
	body.Children(func() {
		pageHeader("usage-head", T("Usage"), func() {
			period := max(0, slices.Index(usagePeriods, u.Days))
			labels := make([]string, len(usagePeriods))
			for i, days := range usagePeriods {
				labels[i] = Tf("%d days", days)
				if days == 1 {
					labels[i] = T("Today")
				}
			}
			segmented(&period, labels...).Label(T("Usage period")).Style(style.NoShrink(true)).OnChange(modelAction(func() {
				u.Days = usagePeriods[period]
				a.refreshUsage(false)
			}))
			ui.Spacer()
			modelShow(func() bool { return u.Busy }, func() {
				ui.Text(T("Updating…")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.SingleLine(true))
			})
			iconButton("usage-refresh", "refresh", T("Refresh usage")).Disabled(modelValue(func() bool { return u.Busy })).OnClick(modelAction(func() { a.refreshUsage(true) }))
			iconButton("usage-close", "close", T("Close usage")).OnClick(modelAction(a.hideUsage))
		})
		ui.Row().Key("usage-filters").Style(style.NoShrink(true), style.Padding(0, 22, 16, 22), style.Gap(8)).Children(func() {
			ui.DynamicOn(compactValue.Get, func(compact bool) {
				modelSection(func() any {
					return []any{u.Agent, u.Project, u.Model, slices.Clone(u.models), slices.Clone(a.state.Projects)}
				}, func() { a.usageFilters(compact) })
			})
		})
		modelDynamic(func() bool { return u.Loaded }, func(bool) {
			if !u.Loaded {
				ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
					emptyIcon("usage", muted)
					ui.Text(T("Reading local usage…")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textLabel)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
				})
				return
			}
			ui.ScrollView().Key("usage-scroll").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Padding(0, 22, 22, 22)).Children(func() {
				ui.DynamicOn(compactValue.Get, func(compact bool) {
					ui.DynamicOn(currentModel().appearance.Get, func(appearanceKey) {
						modelSection(func() any { return u.report }, func() {
							ui.Column().Key("usage-content").Style(style.Width(style.Fill), style.Gap(14)).Children(func() {
								if u.report.Total.Requests == 0 {
									ui.Column().Key("usage-empty").Style(style.Width(style.Fill), style.Padding(56, 12), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Radius(radiusSurface), style.BorderWidth(1), themeStyle(func() style.Attr {
										return style.BorderColor(edge)
									})).Children(func() {
										emptyIcon("usage", faint)
										ui.Text(T("No usage in this period")).Style(themeStyle(func() style.Attr {
											return style.FontSize(textTitle)
										}), style.FontWeight(600))
									})
								} else {
									a.usageHero(compact)
									a.usageStats(compact)
									a.usageTrend()
									if compact {
										a.usageBreakdown()
										a.usageActivity()
									} else {
										ui.Row().Key("usage-pair").Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Stretch)).Children(func() {
											ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() { a.usageBreakdown().Style(style.Grow(1)) })
											ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() { a.usageActivity().Style(style.Grow(1)) })
										})
									}
									a.usageSessions()
								}
								a.usageFooter()
							})
						})
					})
				})
			})
		})
	})
}

// usageFilters narrows the page to an agent, a project and a model.
func (a *App) usageFilters(compact bool) {
	u := &a.usage
	size := func(e ui.Element) ui.Element {
		if compact {
			return e.Style(style.Grow(1)).Style(style.Basis(0)).Style(style.MinWidth(0))
		}
		return e.Style(style.Width(200)).Style(style.Shrink(1)).Style(style.MinWidth(0))
	}
	agent := cmp.Or(u.Agent, T("All agents"))
	size(dropdown("usage-agent", &agent, append([]string{T("All agents")}, defaultAgents...))).Label(T("Usage source")).OnChange(modelAction(func() {
		u.Agent = agent
		if agent == T("All agents") {
			u.Agent = ""
		}
		a.refreshUsage(false)
	}))
	project := T("All projects")
	names := []string{project}
	ids := []string{""}
	for _, p := range a.state.Projects {
		label := p.Name
		if slices.Contains(names, label) {
			label += " · " + shortID(p.ID)
		}
		names = append(names, label)
		ids = append(ids, p.ID)
		if p.ID == u.Project {
			project = label
		}
	}
	size(dropdown("usage-project", &project, names)).Label(T("Usage project")).OnChange(modelAction(func() {
		if at := slices.Index(names, project); at >= 0 {
			u.Project = ids[at]
		}
		a.refreshUsage(false)
	}))
	model := cmp.Or(u.Model, T("All models"))
	size(dropdown("usage-model", &model, append([]string{T("All models")}, u.models...))).Label(T("Usage model")).OnChange(modelAction(func() {
		u.Model = model
		if model == T("All models") {
			u.Model = ""
		}
		a.refreshUsage(false)
	}))
	if !compact {
		ui.Spacer()
		ui.Text(T("Local logs")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.SingleLine(true)).Tooltip(T("All built-in agents. Includes subagents and archived Codex sessions."))
	}
}

// usageCard is a block of the page: a card with a title, what acts on it
// at the end of the title's row, and what it shows.
func usageCard(key, title string, actions, content func()) ui.Element {
	return ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(16), style.Gap(14), style.Radius(radiusSurface), themeStyle(func() style.Attr { return style.Background(cardFace()) }), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	})).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(heightControl), style.Gap(10)).Children(func() {
			ui.Text(title).Style(themeStyle(func() style.Attr {
				return style.FontSize(textTitle)
			}), style.FontWeight(600), style.SingleLine(true))
			ui.Spacer()
			if actions != nil {
				actions()
			}
		})
		content()
	})
}

// cardFace is the face of a card that lies on the center's: a step up.
func cardFace() style.Color {
	if dark {
		return gray.step(3).Mix(gray.step(2), .4)
	}
	return gray.step(2)
}

// usageHero is the one number the page is about, and what the cache did.
func (a *App) usageHero(compact bool) {
	u := &a.usage
	r := u.report
	t := r.Total.Tokens
	layout := ui.Row
	// Side by side the halves share the width; stacked, each takes its own
	// height.
	half := func(e ui.Element) ui.Element {
		return e.Style(style.Grow(1)).Style(style.Basis(0)).Style(style.MinWidth(0))
	}
	if compact {
		layout = ui.Column
		half = func(e ui.Element) ui.Element {
			return e.Style(style.Width(style.
				Fill))
		}
	}

	layout().Key("usage-hero").Style(style.Width(style.Fill)).Style(style.Radius(radiusSurface)).Style(themeStyle(func() style.Attr { return style.Background(cardFace()) })).Style(style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	})).Style(style.Align(style.Stretch)).Children(func() {
		half(ui.Column().Key("total")).Style(style.Padding(20)).Style(style.Gap(8)).Children(func() {
			ui.Text(T("Tokens processed")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.FontWeight(500), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
			ui.Row().Style(style.Gap(12)).Children(func() {
				ui.Text(tokenNumber(t.Total())).Label(T("Total tokens")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textHero)
				}), style.FontWeight(700)).Tooltip(fmt.Sprintf("%d", t.Total()))
				usageDelta(t.Total(), u.previous.Tokens.Total())
			})
			ui.Spacer()
			priced := usagePercent(r.Total.PricedTokens, t.Total())
			hint := Tf("%s of tokens priced. Local prices or CLI-reported estimates; not an account bill.", priced)
			if r.Total.PricedTokens > 0 {
				ui.Text(Tf("≈ %s estimated · %s of tokens priced", fmt.Sprintf("$%.2f", r.Total.Cost), priced)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				})).Tooltip(hint)
			} else {
				ui.Text(T("No prices for these models")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				})).Tooltip(hint)
			}
		})
		cache := half(ui.Row().Key("cache")).Style(style.Padding(20)).Style(style.Gap(18)).Style(themeStyle(func() style.Attr {
			return style.BorderColor(edge)
		}))
		if compact {
			cache.Style(style.BorderWidth(1, 0, 0, 0))
		} else {
			cache.Style(style.BorderWidth(0, 0, 0, 1))
		}
		ratio := float32(0)
		if p := t.Prompt(); p > 0 {
			ratio = float32(float64(t.CacheRead) / float64(p))
		}
		cache.Tooltip(T("Cache reads / all input tokens, weighted by token count.")).Children(func() {
			cacheRing(ratio, usagePercent(t.CacheRead, t.Prompt()))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
				title := T("Mostly read from cache")
				if ratio < .5 {
					title = T("Mostly fresh input")
				}
				ui.Text(title).Style(themeStyle(func() style.Attr {
					return style.FontSize(textTitle)
				}), style.FontWeight(600))
				ui.Text(Tf("%s read from cache, %s fresh and %s written to cache.", tokenNumber(t.CacheRead), tokenNumber(t.Input), tokenNumber(t.CacheWrite))).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}))
			})
		})
	})
}

// usageDelta compares the period with the one before it. More use is
// neither good nor bad, so it stays neutral.
func usageDelta(now, before int64) {
	if before == 0 || now == before {
		return
	}
	change := float64(now-before) / float64(before) * 100
	arrow := "up"
	if change < 0 {
		arrow = "down"
	}
	ui.Row().Key("delta").Style(style.Height(22), style.Padding(0, 8, 0, 5), style.Gap(3), style.Radius(11), themeStyle(func() style.Attr {
		return style.Background(gray.step(4))
	}), style.NoShrink(true)).Tooltip(T("Compared with the period before")).Children(func() {
		icon(arrow).Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Textf("%+.0f%%", change).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.FontWeight(600), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
}

// cacheRing shows the cache hit rate as a ring round its figure.
func cacheRing(ratio float32, label string) {
	const size, width = 76, 7
	ui.Column().Key("cache-ring").Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(Tf("Cache hit rate %s", label)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-width)/2
		var track ui.Path
		p.StrokePath(track.Circle(cx, cy, rad), width, gray.step(4))
		if ratio > 0 {
			// From twelve o'clock, clockwise.
			var arc ui.Path
			steps := max(2, int(64*min(ratio, 1)))
			for i := 0; i <= steps; i++ {
				angle := float64(min(ratio, 1))*2*math.Pi*float64(i)/float64(steps) - math.Pi/2
				x, y := cx+rad*float32(math.Cos(angle)), cy+rad*float32(math.Sin(angle))
				if i == 0 {
					arc.MoveTo(x, y)
				} else {
					arc.LineTo(x, y)
				}
			}
			p.StrokePath(arc.Cap(ui.RoundCap), width, accent)
		}
	}).Children(func() {
		ui.Text(label).Style(themeStyle(func() style.Attr {
			return style.FontSize(textTitle)
		}), style.FontWeight(700))
		ui.Text(T("cache hit")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
}

// usageStats is a strip of the counts that frame the total.
func (a *App) usageStats(compact bool) {
	r := a.usage.report
	t := r.Total.Tokens
	active, peak := 0, usage.Day{}
	for _, d := range r.Days {
		if d.Tokens.Total() > 0 {
			active++
		}
		if d.Tokens.Total() > peak.Tokens.Total() {
			peak = d
		}
	}
	per := func(n int) string { return tokenNumber(t.Total() / int64(max(1, n))) }
	peakHint := "—"
	if peak.Tokens.Total() > 0 {
		peakHint = Tf("Peak %s · %s", peak.Date.Format("Jan 02"), tokenNumber(peak.Tokens.Total()))
	}
	cells := []struct{ label, value, hint, tip string }{
		{T("Sessions"), strconv.Itoa(r.Sessions), Tf("%s per session", per(r.Sessions)), ""},
		{T("Requests"), strconv.Itoa(r.Total.Requests), Tf("%s per request", per(r.Total.Requests)), T("Requests with recorded usage. Tool calls and user messages are not requests.")},
		{T("Active days"), Tf("%d of %d days", active, len(r.Days)), peakHint, ""},
		{T("Output"), tokenNumber(t.Output), Tf("%s fresh input", tokenNumber(t.Input)), T("Reasoning is included in output when reported by the source.")},
	}
	cols := 4
	if compact {
		cols = 2
	}
	ui.Box().Key("usage-stats").Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Width(style.Fill), style.Radius(radiusSurface), themeStyle(func() style.Attr { return style.Background(cardFace()) }), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	}), style.Overflow(style.Clip)).Children(func() {
		for i, v := range cells {
			var top, left float32
			if i >= cols {
				top = 1
			}
			if i%cols != 0 {
				left = 1
			}
			cell := ui.Column().Key(v.label).Style(style.MinWidth(0), style.Padding(14, 18), style.Gap(4), themeStyle(func() style.Attr {
				return style.BorderColor(edge)
			}), style.BorderWidth(top, 0, 0, left))
			if v.tip != "" {
				cell.Tooltip(modelValue(func() string {
					return v.tip
				}))
			}
			cell.Children(func() {
				ui.Text(modelValue(func() string {
					return v.label
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.SingleLine(true))
				ui.Text(modelValue(func() string {
					return v.value
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textDisplay)
				}), style.FontWeight(600), style.SingleLine(true))
				ui.Text(modelValue(func() string {
					return v.hint
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.SingleLine(true))
			})
		}
	})
}

// usageKinds name the four kinds of tokens, in the order of the series.
var usageKinds = []string{"Fresh input", "Output", "Cache read", "Cache write"}

func (a *App) usageTrend() {
	r := a.usage.report
	days := r.Days
	colors := series()
	peak := int64(1)
	var top usage.Day
	idle := 0
	for _, d := range days {
		peak = max(peak, d.Tokens.Total())
		if d.Tokens.Total() > top.Tokens.Total() {
			top = d
		}
		if d.Tokens.Total() == 0 {
			idle++
		}
	}
	usageCard("usage-trend", T("Daily usage"), func() {
		for j, name := range usageKinds {
			ui.Row().Key(j).Style(style.Gap(6)).Children(func() {
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(2), style.Background(colors[j]))
				ui.Text(T(name)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.SingleLine(true))
			})
		}
	}, func() {
		gap := float32(4)
		if len(days) > 45 {
			gap = 2
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Width(style.Fill)).Children(func() {
				ui.Spacer()
				ui.Text(tokenNumber(peak)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}))
			})
			ui.Row().Key("bars").Style(style.Width(style.Fill), style.Height(150), style.Gap(gap), style.Justify(style.Center), style.Align(style.Stretch)).Children(func() {
				for _, d := range days {
					t := d.Tokens
					bar := ui.Box().Key(d.Date.Format("2006-01-02")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxWidth(48))
					hovered := hoverSignal(bar)
					ui.Effect(func() { hovered.Get(); bar.Repaint() })
					bar.Tooltip(modelValue(func() string {
						return fmt.Sprintf("%s · %s\n%s %s · %s %s\n%s %s · %s %s", d.Date.Format("Jan 02"), tokenNumber(t.Total()), T("Fresh input"), tokenNumber(t.Input), T("Output"), tokenNumber(t.Output), T("Cache read"), tokenNumber(t.CacheRead), T("Cache write"), tokenNumber(t.CacheWrite))
					})).Draw(func(p *ui.Painter, r ui.Rect) {
						if hovered.Peek() {
							p.Fill(r, fillHover, 3)
						}
						p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, border, 0)
						parts := []int64{t.Input, t.Output, t.CacheRead, t.CacheWrite}
						last := -1
						for j, n := range parts {
							if n > 0 {
								last = j
							}
						}
						y := r.Y + r.H - 1
						for j, n := range parts {
							h := float32(float64(n)/float64(peak)) * (r.H - 1)
							if h <= 0 {
								continue
							}
							y -= h
							// A hairline of the card between the parts; the
							// top one rounded.
							seg := ui.Rect{X: r.X, Y: y, W: r.W, H: max(h-1, .5)}
							if j == last {
								rad := min(3, r.W/2, h)
								p.FillRadii(seg, [4]float32{rad, rad, 0, 0}, colors[j])
							} else {
								p.Fill(seg, colors[j], 0)
							}
						}
					})
				}
			})
			if len(days) > 0 {
				ui.Row().Style(style.Width(style.Fill)).Children(func() {
					ui.Text(days[0].Date.Format("Jan 02")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
					ui.Spacer()
					if len(days) > 2 {
						ui.Text(days[len(days)/2].Date.Format("Jan 02")).Style(themeStyle(func() style.Attr {
							return style.FontSize(textMicro)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
						ui.Spacer()
					}
					ui.Text(days[len(days)-1].Date.Format("Jan 02")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				})
			}
		})
		ui.Row().Key("trend-notes").Style(style.Width(style.Fill), style.Gap(20), style.Padding(12, 0, 0, 0), themeStyle(func() style.Attr {
			return style.BorderColor(edge)
		}), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			note := func(label, value string) {
				ui.Row().Key(label).Style(style.Gap(6)).Children(func() {
					ui.Text(label).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}), style.SingleLine(true))
					ui.Text(value).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), style.FontWeight(600), style.SingleLine(true))
				})
			}
			if top.Tokens.Total() > 0 {
				note(T("Peak day"), top.Date.Format("Jan 02")+" · "+tokenNumber(top.Tokens.Total()))
			}
			if h := busiestHour(r.Hours); h >= 0 {
				note(T("Busiest hour"), fmt.Sprintf("%02d:00", h))
			}
			note(T("Idle days"), strconv.Itoa(idle))
		})
	})
}

// busiestHour is the hour of the day with the most tokens, or -1.
func busiestHour(hours [7][24]int64) int {
	best, at := int64(0), -1
	for h := range 24 {
		var n int64
		for d := range 7 {
			n += hours[d][h]
		}
		if n > best {
			best, at = n, h
		}
	}
	return at
}

// usageBreakdown ranks the projects, agents or models by tokens.
func (a *App) usageBreakdown() ui.Element {
	u := &a.usage
	r := u.report
	labels := []string{T("Projects"), T("Agents"), T("Models")}
	return usageCard("usage-breakdown", T("Breakdown"), func() {
		segmented(&u.Breakdown, labels...).Label(T("Break down by"))
	}, func() {
		list := [][]usage.Group{u.projects, r.Agents, r.Models}[min(u.Breakdown, 2)]
		total := max(1, r.Total.Tokens.Total())
		const most = 7
		ui.Column().Key(u.Breakdown).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			if len(list) == 0 {
				ui.Text(T("No usage in this period")).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.Padding(12, 0))
			}
			for i, g := range list[:min(most, len(list))] {
				name := g.Key
				if name == "" {
					name = T("Unknown")
				}
				rankedBar(i, name, g.Tokens.Total(), total, u.Breakdown == 1)
			}
			if len(list) > most {
				var rest int64
				for _, g := range list[most:] {
					rest += g.Tokens.Total()
				}
				rankedBar(most, Tf("%d more", len(list)-most), rest, total, false)
			}
		})
	})
}

// rankedBar is a row of a ranking: its place, its name, its share as a bar.
func rankedBar(i int, name string, n, total int64, agent bool) {
	ui.Row().Key(name).Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		ui.Textf("%02d", i+1).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.Width(18), style.NoShrink(true))
		if agent {
			agentIcon(name, 20)
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Text(name).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).Tooltip(name)
				ui.Text(tokenNumber(n)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.FontWeight(600))
				ui.Text(usagePercent(n, total)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.Width(44), style.TextAlign(style.End))
			})
			ui.Box().Style(style.Width(style.Fill), style.Height(4), style.Radius(2), themeStyle(func() style.Attr {
				return style.Background(gray.step(4))
			})).Draw(func(p *ui.Painter, r ui.Rect) {
				r.W *= float32(float64(n) / float64(total))
				p.Fill(r, accent, 2)
			})
		})
	})
}

// usageActivity is when in the week the tokens went: a cell for each hour
// of each day, deeper in the primary as it holds more.
func (a *App) usageActivity() ui.Element {
	hours := a.usage.report.Hours
	peak := int64(1)
	for d := range 7 {
		for h := range 24 {
			peak = max(peak, hours[d][h])
		}
	}
	shade := func(n int64) style.Color {
		if n == 0 {
			return gray.step(4)
		}
		return primary.step(4 + min(5, int(float64(n)/float64(peak)*5.999)))
	}
	return usageCard("usage-activity", T("Activity"), nil, func() {
		ui.Column().Key("heat").Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
			for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
				ui.Row().Key(int(d)).Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
					ui.Text(modelValue(func() string {
						return T(d.String()[:3])
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.Width(30), style.NoShrink(true))
					for h := range 24 {
						n := hours[d][h]
						ui.Box().Key(h).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(16), style.Radius(3), style.Background(shade(n))).
							Tooltip(modelValue(func() string {
								return fmt.Sprintf("%s %02d:00 · %s", T(d.String()[:3]), h, tokenNumber(n))
							}))
					}
				})
			}
			ui.Row().Key("hours").Style(style.Width(style.Fill), style.Gap(3), style.Margin(2, 0, 0, 0)).Children(func() {
				ui.Box().Style(style.Width(30), style.NoShrink(true))
				for h := range 24 {
					ui.Box().Key(h).Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						if h%6 == 0 {
							ui.Textf("%02d", h).Style(themeStyle(func() style.Attr {
								return style.FontSize(textMicro)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}), style.SingleLine(true))
						}
					})
				}
			})
		})
		ui.Spacer()
		ui.Row().Key("heat-legend").Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
			ui.Spacer()
			ui.Text(T("Less")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.Margin(0, 3, 0, 0))
			ui.Box().Style(style.Width(12), style.Height(12), style.Radius(3), themeStyle(func() style.Attr {
				return style.Background(gray.step(4))
			}))
			for s := 4; s <= 9; s++ {
				ui.Box().Key(s).Style(style.Width(12), style.Height(12), style.Radius(3), themeStyle(func() style.Attr {
					return style.Background(primary.step(s))
				}))
			}
			ui.Text(T("More")).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.Margin(0, 0, 0, 3))
		})
	})
}

// usageSessions lists the sessions that used the most.
func (a *App) usageSessions() {
	u := &a.usage
	rows := u.rows[:min(10, len(u.rows))]
	usageCard("usage-sessions", T("Top sessions"), func() {
		ui.Text(Tf("%d sessions", len(u.rows))).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
	}, func() {
		ui.Column().Key("usage-session-list").Style(style.Width(style.Fill), style.Margin(-6, 0, -6, 0)).Children(func() {
			for i, row := range rows {
				var top float32
				if i > 0 {
					top = 1
				}
				ui.Row().Key(row.Key).Style(style.Width(style.Fill), style.Height(48), style.Gap(10), themeStyle(func() style.Attr {
					return style.BorderColor(edge)
				}), style.BorderWidth(top, 0, 0, 0)).Children(func() {
					ui.Textf("%02d", i+1).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.Width(18), style.NoShrink(true))
					agentIcon(row.Agent, 22)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						ui.Text(row.Title).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), style.SingleLine(true)).Tooltip(row.Title)
						ui.Text(row.Project).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}), style.SingleLine(true)).Tooltip(row.Cwd)
					})
					ui.Column().Style(style.Align(style.End), style.Gap(3), style.NoShrink(true)).Children(func() {
						ui.Text(tokenNumber(row.Tokens.Total())).Style(themeStyle(func() style.Attr {
							return style.FontSize(textBody)
						}), style.FontWeight(600))
						ui.Text(Tf("%d requests", row.Requests)).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(faint)
						}))
					})
				})
			}
		})
	})
}

// usageFooter: where the figures come from, and the prices behind them.
func (a *App) usageFooter() {
	u := &a.usage
	ui.Row().Key("usage-foot").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		button("usage-sources", T("Sources")).OnClick(modelAction(func() { u.Sources = true }))
		button("usage-pricing", T("Model pricing")).OnClick(modelAction(a.openUsagePricing))
		ui.Text(Tf("%d log files", u.data.Stats.Files)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}), style.Margin(0, 0, 0, 4)).Tooltip(Tf("Last scan: %s · Read %s", u.data.Stats.Elapsed.Round(time.Millisecond).String(), fmt.Sprintf("%d KiB", u.data.Stats.Bytes/1024)))
		ui.Spacer()
		if len(u.data.Diagnostics) > 0 {
			button("usage-diagnostics", Tf("%d data notices", len(u.data.Diagnostics))).Style(themeStyle(func() style.Attr {
				return style.TextColor(yellow)
			})).OnClick(modelAction(func() { u.Diagnostics = true }))
		}
	})
}

func (a *App) openUsagePricing() {
	f := usagePricing{Open: true}
	if len(a.usage.models) > 0 {
		f.Model = a.usage.models[0]
	}
	a.usage.pricing = f
	a.loadUsageRate()
}
func (a *App) loadUsageRate() {
	f := &a.usage.pricing
	r, ok := a.usage.prices[f.Model]
	f.Input, f.Output, f.Read, f.Write = "", "", "", ""
	if ok {
		f.Input = fmt.Sprint(r.Input)
		f.Output = fmt.Sprint(r.Output)
		f.Read = fmt.Sprint(r.CacheRead)
		f.Write = fmt.Sprint(r.CacheWrite)
	}
	f.Error = ""
}
func (a *App) saveUsageRate() {
	f := &a.usage.pricing
	var values [4]float64
	for j, s := range []string{f.Input, f.Output, f.Read, f.Write} {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			f.Error = T("Enter four non-negative prices.")
			return
		}
		values[j] = v
	}
	r := usage.Rate{Input: values[0], Output: values[1], CacheRead: values[2], CacheWrite: values[3]}
	if !r.Valid() || f.Model == "" {
		f.Error = T("Enter four non-negative prices.")
		return
	}
	prices := maps.Clone(a.usage.prices)
	if prices == nil {
		prices = usage.Prices{}
	}
	prices[f.Model] = r
	f.Busy = true
	path := filepath.Join(a.store.Dir, "usage", "prices.json")
	go func() {
		err := usage.WritePrices(path, prices)
		a.post(func() {
			f := &a.usage.pricing
			f.Busy = false
			if err != nil {
				f.Error = err.Error()
				return
			}
			f.Open = false
			a.usage.prices = prices
			a.refreshUsage(false)
		})
	}()
}
func (a *App) usageDialogs() {
	modal("usage-sources-dialog", &a.usage.Sources, 560, func() {
		dialogTitle(T("Usage sources"))
		modelSection(func() any { return slices.Clone(a.usage.data.Sources) }, func() {
			for _, s := range a.usage.data.Sources {
				ui.Column().Key(s.Agent).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						agentIcon(s.Agent, 20)
						ui.Text(s.Agent).Style(themeStyle(func() style.Attr {
							return style.FontSize(textLabel)
						}))
						ui.Box().Style(style.Grow(1))
						label := Tf("%d requests", s.Requests)
						if s.Files == 0 {
							label = T("No local logs")
						} else if s.Requests == 0 {
							label = T("No recorded usage")
						}
						ui.Text(label).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(muted)
						}))
					})
					ui.Text(s.Path).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true)).Tooltip(s.Path)
				})
			}
		})
		button("close", T("Close")).OnClick(modelAction(func() { a.usage.Sources = false }))
	})
	modal("usage-prices", &a.usage.pricing.Open, 440, func() {
		f := &a.usage.pricing
		dialogTitle(T("Model pricing"))
		ui.Text(T("USD per million tokens")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		dropdown("price-model", &f.Model, a.usage.models).Label(T("Price model")).Disabled(modelValue(func() bool {
			return f.Busy
		})).OnChange(modelAction(a.loadUsageRate))
		for _, v := range []struct {
			name  string
			value *string
		}{{"Fresh input", &f.Input}, {"Output", &f.Output}, {"Cache read", &f.Read}, {"Cache write", &f.Write}} {
			field(T(v.name), func() {
				ui.TextInput(bindField(v.value)).Placeholder("0.00").Key(v.name).Label(modelValue(func() string {
					return Tf("%s price", T(v.name))
				})).Style(style.Height(heightControl)).Disabled(modelValue(func() bool {

					return f.Busy
				}))
			})
		}
		modelShow(func() bool {
			return f.Error != ""
		}, func() {
			ui.Text(modelValue(func() string {
				return f.Error
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(red)
			}))
		})
		ui.Row().Style(style.Justify(style.End), style.Gap(8)).Children(func() {
			button("cancel", T("Cancel")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("save-prices", T("Save prices")).Disabled(modelValue(func() bool {
				return f.Busy
			})).OnClick(modelAction(a.saveUsageRate))
		})
	})
	modal("usage-data-notices", &a.usage.Diagnostics, 620, func() {
		dialogTitle(T("Usage data notices"))
		ui.ScrollView().Style(style.MaxHeight(380), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Gap(12)).Children(func() {
				modelSection(func() any { return slices.Clone(a.usage.data.Diagnostics) }, func() {
					for _, d := range a.usage.data.Diagnostics {
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(modelValue(func() string {
								return d.Message
							})).Style(themeStyle(func() style.Attr {
								return style.FontSize(textBody)
							}))
							ui.Text(modelValue(func() string {
								return d.Path
							})).Style(themeStyle(func() style.Attr {
								return style.FontSize(textMicro)
							}), themeStyle(func() style.Attr {
								return style.TextColor(faint)
							}))
						})
					}
				})
			})
		})
		button("close", T("Close")).OnClick(modelAction(func() { a.usage.Diagnostics = false }))
	})
}
