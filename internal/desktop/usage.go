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
func (a *App) usageButton(c *ui.Context) {
	b := iconButton(c, "usage-button", "usage", T("Usage"))
	if a.usage.Open {
		b.Background(fillActive).TextColor(accentInk)
	}
	b.OnClick(func() {
		if a.usage.Open {
			a.hideUsage()
		} else {
			a.showUsage()
		}
	})
}

// usagePeriods are the periods the page shows, in days.
var usagePeriods = []int{1, 7, 30, 90}

func (a *App) usageView(c *ui.Context) {
	u := &a.usage
	if a.focused && u.Loaded && !u.Busy {
		if time.Since(u.lastScan) >= 10*time.Second {
			a.refreshUsage(true)
		}
		c.After(10 * time.Second)
	}
	body := card(ui.Column(c.Key("usage-panel")).Fill().MinWidth(0).MinHeight(0), bgCenter)
	compact := body.Bounds().W < 760
	body.Children(func() {
		pageHeader(c, "usage-head", T("Usage"), func() {
			period := max(0, slices.Index(usagePeriods, u.Days))
			labels := make([]string, len(usagePeriods))
			for i, days := range usagePeriods {
				labels[i] = Tf("%d days", days)
				if days == 1 {
					labels[i] = T("Today")
				}
			}
			segmented(c.Key("usage-period"), &period, labels...).Label(T("Usage period")).Shrink(0).OnChange(func() {
				u.Days = usagePeriods[period]
				a.refreshUsage(false)
			})
			ui.Spacer(c)
			if u.Busy {
				ui.Text(c, T("Updating…")).FontSize(textSmall).TextColor(faint).SingleLine()
			}
			iconButton(c, "usage-refresh", "refresh", T("Refresh usage")).Disabled(u.Busy).OnClick(func() { a.refreshUsage(true) })
			iconButton(c, "usage-close", "close", T("Close usage")).OnClick(a.hideUsage)
		})
		ui.Row(c.Key("usage-filters")).Shrink(0).Padding(0, 22, 16, 22).Gap(8).Children(func() { a.usageFilters(c, compact) })
		if !u.Loaded {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(12).Children(func() {
				emptyIcon(c, "usage", muted)
				ui.Text(c, T("Reading local usage…")).FontSize(textLabel).TextColor(muted)
			})
			return
		}
		ui.Scroll(c.Key("usage-scroll")).Grow(1).FillWidth().MinHeight(0).Padding(0, 22, 22, 22).Children(func() {
			ui.Column(c.Key("usage-content")).FillWidth().Gap(14).Children(func() {
				if u.report.Total.Requests == 0 {
					ui.Column(c.Key("usage-empty")).FillWidth().Padding(56, 12).Center().Gap(10).Radius(radiusSurface).Border(1, edge).Children(func() {
						emptyIcon(c, "usage", faint)
						ui.Text(c, T("No usage in this period")).FontSize(textTitle).FontWeight(600)
						ui.Text(c, T("Choose another period or source.")).FontSize(textBody).TextColor(muted)
					})
				} else {
					a.usageHero(c, compact)
					a.usageStats(c, compact)
					a.usageTrend(c)
					if compact {
						a.usageBreakdown(c)
						a.usageActivity(c)
					} else {
						ui.Row(c.Key("usage-pair")).FillWidth().Gap(14).AlignItems(ui.Stretch).Children(func() {
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { a.usageBreakdown(c).Grow(1) })
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { a.usageActivity(c).Grow(1) })
						})
					}
					a.usageSessions(c)
				}
				a.usageFooter(c)
			})
		})
	})
}

// usageFilters narrows the page to an agent, a project and a model.
func (a *App) usageFilters(c *ui.Context, compact bool) {
	u := &a.usage
	size := func(e ui.Element) ui.Element {
		if compact {
			return e.Grow(1).Basis(0).MinWidth(0)
		}
		return e.Width(200).Shrink(1).MinWidth(0)
	}
	agent := cmp.Or(u.Agent, T("All agents"))
	size(dropdown(c, "usage-agent", &agent, append([]string{T("All agents")}, defaultAgents...))).Label(T("Usage source")).OnChange(func() {
		u.Agent = agent
		if agent == T("All agents") {
			u.Agent = ""
		}
		a.refreshUsage(false)
	})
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
	size(dropdown(c, "usage-project", &project, names)).Label(T("Usage project")).OnChange(func() {
		if at := slices.Index(names, project); at >= 0 {
			u.Project = ids[at]
		}
		a.refreshUsage(false)
	})
	model := cmp.Or(u.Model, T("All models"))
	size(dropdown(c, "usage-model", &model, append([]string{T("All models")}, u.models...))).Label(T("Usage model")).OnChange(func() {
		u.Model = model
		if model == T("All models") {
			u.Model = ""
		}
		a.refreshUsage(false)
	})
	if !compact {
		ui.Spacer(c)
		ui.Text(c, T("Local logs")).FontSize(textSmall).TextColor(faint).SingleLine().Tooltip(T("All built-in agents. Includes subagents and archived Codex sessions."))
	}
}

// usageCard is a block of the page: a card with a title, what acts on it
// at the end of the title's row, and what it shows.
func usageCard(c *ui.Context, key, title string, actions, content func()) ui.Element {
	return ui.Column(c.Key(key)).FillWidth().Padding(16).Gap(14).Radius(radiusSurface).Background(cardFace()).Border(1, edge).Children(func() {
		ui.Row(c).FillWidth().Height(heightControl).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(textTitle).FontWeight(600).SingleLine()
			ui.Spacer(c)
			if actions != nil {
				actions()
			}
		})
		content()
	})
}

// cardFace is the face of a card that lies on the center's: a step up.
func cardFace() ui.Color {
	if dark {
		return gray.step(3).Mix(gray.step(2), .4)
	}
	return gray.step(2)
}

// usageHero is the one number the page is about, and what the cache did.
func (a *App) usageHero(c *ui.Context, compact bool) {
	u := &a.usage
	r := u.report
	t := r.Total.Tokens
	layout := ui.Row
	// Side by side the halves share the width; stacked, each takes its own
	// height.
	half := func(e ui.Element) ui.Element { return e.Grow(1).Basis(0).MinWidth(0) }
	if compact {
		layout = ui.Column
		half = func(e ui.Element) ui.Element { return e.FillWidth() }
	}
	layout(c.Key("usage-hero")).FillWidth().Radius(radiusSurface).Background(cardFace()).Border(1, edge).AlignItems(ui.Stretch).Children(func() {
		half(ui.Column(c.Key("total"))).Padding(20).Gap(8).Children(func() {
			ui.Text(c, T("Tokens processed")).FontSize(textBody).FontWeight(500).TextColor(muted)
			ui.Row(c).Gap(12).Children(func() {
				ui.Text(c, tokenNumber(t.Total())).Label(T("Total tokens")).FontSize(textHero).FontWeight(700).Tooltip(fmt.Sprintf("%d", t.Total()))
				usageDelta(c, t.Total(), u.previous.Tokens.Total())
			})
			ui.Spacer(c)
			priced := usagePercent(r.Total.PricedTokens, t.Total())
			hint := Tf("%s of tokens priced. Local prices or CLI-reported estimates; not an account bill.", priced)
			if r.Total.PricedTokens > 0 {
				ui.Text(c, Tf("≈ %s estimated · %s of tokens priced", fmt.Sprintf("$%.2f", r.Total.Cost), priced)).FontSize(textBody).TextColor(muted).Tooltip(hint)
			} else {
				ui.Text(c, T("No prices for these models")).FontSize(textBody).TextColor(faint).Tooltip(hint)
			}
		})
		cache := half(ui.Row(c.Key("cache"))).Padding(20).Gap(18).BorderColor(edge)
		if compact {
			cache.BorderWidth(1, 0, 0, 0)
		} else {
			cache.BorderWidth(0, 0, 0, 1)
		}
		ratio := float32(0)
		if p := t.Prompt(); p > 0 {
			ratio = float32(float64(t.CacheRead) / float64(p))
		}
		cache.Tooltip(T("Cache reads / all input tokens, weighted by token count.")).Children(func() {
			cacheRing(c, ratio, usagePercent(t.CacheRead, t.Prompt()))
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				title := T("Mostly read from cache")
				if ratio < .5 {
					title = T("Mostly fresh input")
				}
				ui.Text(c, title).FontSize(textTitle).FontWeight(600)
				ui.Text(c, Tf("%s read from cache, %s fresh and %s written to cache.", tokenNumber(t.CacheRead), tokenNumber(t.Input), tokenNumber(t.CacheWrite))).FontSize(textBody).TextColor(muted)
			})
		})
	})
}

// usageDelta compares the period with the one before it. More use is
// neither good nor bad, so it stays neutral.
func usageDelta(c *ui.Context, now, before int64) {
	if before == 0 || now == before {
		return
	}
	change := float64(now-before) / float64(before) * 100
	arrow := "up"
	if change < 0 {
		arrow = "down"
	}
	ui.Row(c.Key("delta")).Height(22).Padding(0, 8, 0, 5).Gap(3).Radius(11).Background(gray.step(4)).Shrink(0).Tooltip(T("Compared with the period before")).Children(func() {
		icon(c, arrow).Size(12, 12).TextColor(muted)
		ui.Text(c, fmt.Sprintf("%+.0f%%", change)).FontSize(textSmall).FontWeight(600).TextColor(muted)
	})
}

// cacheRing shows the cache hit rate as a ring round its figure.
func cacheRing(c *ui.Context, ratio float32, label string) {
	const size, width = 76, 7
	ui.Column(c.Key("cache-ring")).Size(size, size).Shrink(0).Center().Label(Tf("Cache hit rate %s", label)).Draw(func(p *ui.Painter, r ui.Rect) {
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
		ui.Text(c, label).FontSize(textTitle).FontWeight(700)
		ui.Text(c, T("cache hit")).FontSize(textMicro).TextColor(muted)
	})
}

// usageStats is a strip of the counts that frame the total.
func (a *App) usageStats(c *ui.Context, compact bool) {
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
	ui.Grid(c.Key("usage-stats")).Columns(cols).FillWidth().Radius(radiusSurface).Background(cardFace()).Border(1, edge).Clip().Children(func() {
		for i, v := range cells {
			var top, left float32
			if i >= cols {
				top = 1
			}
			if i%cols != 0 {
				left = 1
			}
			cell := ui.Column(c.Key(v.label)).MinWidth(0).Padding(14, 18).Gap(4).BorderWidth(top, 0, 0, left).BorderColor(edge)
			if v.tip != "" {
				cell.Tooltip(v.tip)
			}
			cell.Children(func() {
				ui.Text(c, v.label).FontSize(textSmall).TextColor(muted).SingleLine()
				ui.Text(c, v.value).FontSize(textDisplay).FontWeight(600).SingleLine()
				ui.Text(c, v.hint).FontSize(textSmall).TextColor(faint).SingleLine()
			})
		}
	})
}

// usageKinds name the four kinds of tokens, in the order of the series.
var usageKinds = []string{"Fresh input", "Output", "Cache read", "Cache write"}

func (a *App) usageTrend(c *ui.Context) {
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
	usageCard(c, "usage-trend", T("Daily usage"), func() {
		for j, name := range usageKinds {
			ui.Row(c.Key(j)).Gap(6).Children(func() {
				ui.Box(c).Size(8, 8).Radius(2).Background(colors[j])
				ui.Text(c, T(name)).FontSize(textSmall).TextColor(muted).SingleLine()
			})
		}
	}, func() {
		gap := float32(4)
		if len(days) > 45 {
			gap = 2
		}
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().Children(func() {
				ui.Spacer(c)
				ui.Text(c, tokenNumber(peak)).FontSize(textMicro).TextColor(faint)
			})
			ui.Row(c.Key("bars")).FillWidth().Height(150).Gap(gap).Justify(ui.Center).AlignItems(ui.Stretch).Children(func() {
				for _, d := range days {
					t := d.Tokens
					bar := ui.Box(c.Key(d.Date.Format("2006-01-02"))).Grow(1).Basis(0).MinWidth(0).MaxWidth(48)
					hovered := bar.Hovered()
					bar.Tooltip(fmt.Sprintf("%s · %s\n%s %s · %s %s\n%s %s · %s %s", d.Date.Format("Jan 02"), tokenNumber(t.Total()), T("Fresh input"), tokenNumber(t.Input), T("Output"), tokenNumber(t.Output), T("Cache read"), tokenNumber(t.CacheRead), T("Cache write"), tokenNumber(t.CacheWrite))).Draw(func(p *ui.Painter, r ui.Rect) {
						if hovered {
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
				ui.Row(c).FillWidth().Children(func() {
					ui.Text(c, days[0].Date.Format("Jan 02")).FontSize(textMicro).TextColor(faint)
					ui.Spacer(c)
					if len(days) > 2 {
						ui.Text(c, days[len(days)/2].Date.Format("Jan 02")).FontSize(textMicro).TextColor(faint)
						ui.Spacer(c)
					}
					ui.Text(c, days[len(days)-1].Date.Format("Jan 02")).FontSize(textMicro).TextColor(faint)
				})
			}
		})
		ui.Row(c.Key("trend-notes")).FillWidth().Gap(20).Padding(12, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(edge).Children(func() {
			note := func(label, value string) {
				ui.Row(c.Key(label)).Gap(6).Children(func() {
					ui.Text(c, label).FontSize(textSmall).TextColor(muted).SingleLine()
					ui.Text(c, value).FontSize(textSmall).FontWeight(600).SingleLine()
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
func (a *App) usageBreakdown(c *ui.Context) ui.Element {
	u := &a.usage
	r := u.report
	labels := []string{T("Projects"), T("Agents"), T("Models")}
	return usageCard(c, "usage-breakdown", T("Breakdown"), func() {
		segmented(c.Key("usage-breakdown-by"), &u.Breakdown, labels...).Label(T("Break down by"))
	}, func() {
		list := [][]usage.Group{u.projects, r.Agents, r.Models}[min(u.Breakdown, 2)]
		total := max(1, r.Total.Tokens.Total())
		const most = 7
		ui.Column(c.Key(u.Breakdown)).FillWidth().Gap(12).Children(func() {
			if len(list) == 0 {
				ui.Text(c, T("No usage in this period")).FontSize(textBody).TextColor(faint).Padding(12, 0)
			}
			for i, g := range list[:min(most, len(list))] {
				name := g.Key
				if name == "" {
					name = T("Unknown")
				}
				rankedBar(c, i, name, g.Tokens.Total(), total, u.Breakdown == 1)
			}
			if len(list) > most {
				var rest int64
				for _, g := range list[most:] {
					rest += g.Tokens.Total()
				}
				rankedBar(c, most, Tf("%d more", len(list)-most), rest, total, false)
			}
		})
	})
}

// rankedBar is a row of a ranking: its place, its name, its share as a bar.
func rankedBar(c *ui.Context, i int, name string, n, total int64, agent bool) {
	ui.Row(c.Key(name)).FillWidth().Gap(10).Children(func() {
		ui.Text(c, fmt.Sprintf("%02d", i+1)).FontSize(textSmall).TextColor(faint).Width(18).Shrink(0)
		if agent {
			agentIcon(c, name, 20)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, name).FontSize(textBody).SingleLine().Grow(1).MinWidth(0).Tooltip(name)
				ui.Text(c, tokenNumber(n)).FontSize(textBody).FontWeight(600)
				ui.Text(c, usagePercent(n, total)).FontSize(textSmall).TextColor(faint).Width(44).TextAlign(ui.End)
			})
			ui.Box(c).FillWidth().Height(4).Radius(2).Background(gray.step(4)).Draw(func(p *ui.Painter, r ui.Rect) {
				r.W *= float32(float64(n) / float64(total))
				p.Fill(r, accent, 2)
			})
		})
	})
}

// usageActivity is when in the week the tokens went: a cell for each hour
// of each day, deeper in the primary as it holds more.
func (a *App) usageActivity(c *ui.Context) ui.Element {
	hours := a.usage.report.Hours
	peak := int64(1)
	for d := range 7 {
		for h := range 24 {
			peak = max(peak, hours[d][h])
		}
	}
	shade := func(n int64) ui.Color {
		if n == 0 {
			return gray.step(4)
		}
		return primary.step(4 + min(5, int(float64(n)/float64(peak)*5.999)))
	}
	return usageCard(c, "usage-activity", T("Activity"), nil, func() {
		ui.Column(c.Key("heat")).FillWidth().Gap(3).Children(func() {
			for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
				ui.Row(c.Key(int(d))).FillWidth().Gap(3).Children(func() {
					ui.Text(c, T(d.String()[:3])).FontSize(textMicro).TextColor(faint).Width(30).Shrink(0)
					for h := range 24 {
						n := hours[d][h]
						ui.Box(c.Key(h)).Grow(1).Basis(0).MinWidth(0).Height(16).Radius(3).Background(shade(n)).
							Tooltip(fmt.Sprintf("%s %02d:00 · %s", T(d.String()[:3]), h, tokenNumber(n)))
					}
				})
			}
			ui.Row(c.Key("hours")).FillWidth().Gap(3).Margin(2, 0, 0, 0).Children(func() {
				ui.Box(c).Width(30).Shrink(0)
				for h := range 24 {
					ui.Box(c.Key(h)).Grow(1).Basis(0).MinWidth(0).Children(func() {
						if h%6 == 0 {
							ui.Text(c, fmt.Sprintf("%02d", h)).FontSize(textMicro).TextColor(faint).SingleLine()
						}
					})
				}
			})
		})
		ui.Spacer(c)
		ui.Row(c.Key("heat-legend")).FillWidth().Gap(3).Children(func() {
			ui.Spacer(c)
			ui.Text(c, T("Less")).FontSize(textMicro).TextColor(faint).Margin(0, 3, 0, 0)
			ui.Box(c).Size(12, 12).Radius(3).Background(gray.step(4))
			for s := 4; s <= 9; s++ {
				ui.Box(c.Key(s)).Size(12, 12).Radius(3).Background(primary.step(s))
			}
			ui.Text(c, T("More")).FontSize(textMicro).TextColor(faint).Margin(0, 0, 0, 3)
		})
	})
}

// usageSessions lists the sessions that used the most.
func (a *App) usageSessions(c *ui.Context) {
	u := &a.usage
	rows := u.rows[:min(10, len(u.rows))]
	usageCard(c, "usage-sessions", T("Top sessions"), func() {
		ui.Text(c, Tf("%d sessions", len(u.rows))).FontSize(textSmall).TextColor(faint)
	}, func() {
		ui.Column(c.Key("usage-session-list")).FillWidth().Margin(-6, 0, -6, 0).Children(func() {
			for i, row := range rows {
				var top float32
				if i > 0 {
					top = 1
				}
				ui.Row(c.Key(row.Key)).FillWidth().Height(48).Gap(10).BorderWidth(top, 0, 0, 0).BorderColor(edge).Children(func() {
					ui.Text(c, fmt.Sprintf("%02d", i+1)).FontSize(textSmall).TextColor(faint).Width(18).Shrink(0)
					agentIcon(c, row.Agent, 22)
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, row.Title).FontSize(textBody).SingleLine().Tooltip(row.Title)
						ui.Text(c, row.Project).FontSize(textSmall).TextColor(faint).SingleLine().Tooltip(row.Cwd)
					})
					ui.Column(c).AlignItems(ui.End).Gap(3).Shrink(0).Children(func() {
						ui.Text(c, tokenNumber(row.Tokens.Total())).FontSize(textBody).FontWeight(600)
						ui.Text(c, Tf("%d requests", row.Requests)).FontSize(textSmall).TextColor(faint)
					})
				})
			}
		})
	})
}

// usageFooter: where the figures come from, and the prices behind them.
func (a *App) usageFooter(c *ui.Context) {
	u := &a.usage
	ui.Row(c.Key("usage-foot")).FillWidth().Gap(8).Children(func() {
		button(c, "usage-sources", T("Sources")).OnClick(func() { u.Sources = true })
		button(c, "usage-pricing", T("Model pricing")).OnClick(a.openUsagePricing)
		ui.Text(c, Tf("%d log files", u.data.Stats.Files)).FontSize(textSmall).TextColor(faint).Margin(0, 0, 0, 4).Tooltip(Tf("Last scan: %s · Read %s", u.data.Stats.Elapsed.Round(time.Millisecond).String(), fmt.Sprintf("%d KiB", u.data.Stats.Bytes/1024)))
		ui.Spacer(c)
		if len(u.data.Diagnostics) > 0 {
			button(c, "usage-diagnostics", Tf("%d data notices", len(u.data.Diagnostics))).TextColor(yellow).OnClick(func() { u.Diagnostics = true })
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
func (a *App) usageDialogs(c *ui.Context) {
	modal(c, "usage-sources-dialog", &a.usage.Sources, 560, func() {
		dialogTitle(c, T("Usage sources"))
		for _, s := range a.usage.data.Sources {
			ui.Column(c.Key(s.Agent)).FillWidth().Gap(4).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					agentIcon(c, s.Agent, 20)
					ui.Text(c, s.Agent).FontSize(textLabel)
					ui.Box(c).Grow(1)
					label := Tf("%d requests", s.Requests)
					if s.Files == 0 {
						label = T("No local logs")
					} else if s.Requests == 0 {
						label = T("No recorded usage")
					}
					ui.Text(c, label).FontSize(textSmall).TextColor(muted)
				})
				ui.Text(c, s.Path).FontSize(textMicro).TextColor(faint).SingleLine().Tooltip(s.Path)
			})
		}
		button(c, "close", T("Close")).OnClick(func() { a.usage.Sources = false })
	})
	modal(c, "usage-prices", &a.usage.pricing.Open, 440, func() {
		f := &a.usage.pricing
		dialogTitle(c, T("Model pricing"))
		ui.Text(c, T("USD per million tokens")).FontSize(textBody).TextColor(muted)
		dropdown(c, "price-model", &f.Model, a.usage.models).Label(T("Price model")).Disabled(f.Busy).OnChange(a.loadUsageRate)
		for _, v := range []struct {
			name  string
			value *string
		}{{"Fresh input", &f.Input}, {"Output", &f.Output}, {"Cache read", &f.Read}, {"Cache write", &f.Write}} {
			field(c, T(v.name), func() {
				ui.TextInput(c.Key(v.name), v.value).Label(Tf("%s price", T(v.name))).Placeholder("0.00").Height(heightControl).Disabled(f.Busy)
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(textBody).TextColor(red)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			button(c, "cancel", T("Cancel")).Disabled(f.Busy).OnClick(func() { f.Open = false })
			primaryButton(c, "save-prices", T("Save prices")).Disabled(f.Busy).OnClick(a.saveUsageRate)
		})
	})
	modal(c, "usage-data-notices", &a.usage.Diagnostics, 620, func() {
		dialogTitle(c, T("Usage data notices"))
		ui.Scroll(c).MaxHeight(380).FillWidth().Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				for _, d := range a.usage.data.Diagnostics {
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, d.Message).FontSize(textBody)
						ui.Text(c, d.Path).FontSize(textMicro).TextColor(faint)
					})
				}
			})
		})
		button(c, "close", T("Close")).OnClick(func() { a.usage.Diagnostics = false })
	})
}
