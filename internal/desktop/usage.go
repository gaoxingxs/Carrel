package desktop

import (
	"context"
	"fmt"
	"maps"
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
	list                                     ui.ListState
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
		report := usage.Aggregate(usage.Price(data.Events, prices), filter)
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

func (a *App) usageButton(c *ui.Context) {
	b := ui.ButtonBase(c.Key("usage-button")).Label(T("Usage")).Height(34).Margin(0, 8, 6, 8).Padding(0, 10).Gap(9).Radius(7).TextColor(muted)
	if a.usage.Open {
		b.Background(accent.Alpha(.12)).TextColor(accent)
	} else if b.Hovered() {
		b.Background(hover)
	}
	b.Children(func() { icon(c, "usage").Size(16, 16); ui.Text(c, T("Usage")).FontSize(13) }).OnClick(func() {
		if a.usage.Open {
			a.hideUsage()
		} else {
			a.showUsage()
		}
	})
}

func (a *App) usageView(c *ui.Context) {
	u := &a.usage
	if a.focused && u.Loaded && !u.Busy {
		if time.Since(u.lastScan) >= 10*time.Second {
			a.refreshUsage(true)
		}
		c.After(10 * time.Second)
	}
	body := card(ui.Column(c.Key("usage-panel")).Fill().MinWidth(0).MinHeight(0), bgCenter).Padding(22).Gap(16)
	compact := body.Bounds().W < 700
	body.Children(func() {
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			ui.Text(c, T("Usage")).FontSize(22).FontWeight(700)
			ui.Box(c).Grow(1)
			if u.Busy {
				ui.Text(c, T("Updating…")).FontSize(11).TextColor(muted)
			}
			iconButton(c, "usage-refresh", "refresh", T("Refresh usage")).Disabled(u.Busy).OnClick(func() { a.refreshUsage(true) })
			iconButton(c, "usage-close", "close", T("Close usage")).OnClick(a.hideUsage)
		})
		ui.Row(c).Gap(6).Shrink(0).Children(func() {
			for _, days := range []int{1, 7, 30, 90} {
				label := Tf("%d days", days)
				if days == 1 {
					label = T("Today")
				}
				b := ui.ButtonBase(c.Key(days)).Label(label).Height(28).PaddingX(12).Radius(6).TextColor(muted)
				if u.Days == days {
					b.Background(accent.Alpha(.12)).TextColor(accent)
				} else if b.Hovered() {
					b.Background(hover)
				}
				b.Children(func() { ui.Text(c, label).FontSize(12) }).OnClick(func() { u.Days = days; a.refreshUsage(false) })
			}
			ui.Box(c).Grow(1)
			if !compact {
				ui.Text(c, T("Local logs")).FontSize(11).TextColor(faint).Tooltip(T("All built-in agents. Includes subagents and archived Codex sessions."))
			}
		})
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			agent := u.Agent
			if agent == "" {
				agent = T("All agents")
			}
			ui.Select(c.Key("usage-agent"), &agent, append([]string{T("All agents")}, defaultAgents...)).Label(T("Usage source")).Grow(1).Basis(0).MinWidth(0).Height(30).OnChange(func() {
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
			ui.Select(c.Key("usage-project"), &project, names).Label(T("Usage project")).Grow(1).Basis(0).MinWidth(0).Height(30).OnChange(func() {
				if at := slices.Index(names, project); at >= 0 {
					u.Project = ids[at]
				}
				a.refreshUsage(false)
			})
			model := u.Model
			if model == "" {
				model = T("All models")
			}
			options := append([]string{T("All models")}, u.models...)
			ui.Select(c.Key("usage-model"), &model, options).Label(T("Usage model")).Grow(1).Basis(0).MinWidth(0).Height(30).OnChange(func() {
				u.Model = model
				if model == T("All models") {
					u.Model = ""
				}
				a.refreshUsage(false)
			})
		})
		if !u.Loaded {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(12).Children(func() {
				emptyIcon(c, "usage", muted)
				ui.Text(c, T("Reading local usage…")).FontSize(13).TextColor(muted)
			})
			return
		}
		ui.Scroll(c.Key("usage-scroll")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(20).Children(func() {
				a.usageMetrics(c, compact)
				if u.report.Total.Requests == 0 {
					ui.Column(c).FillWidth().Padding(32, 12).Center().Gap(10).Children(func() {
						emptyIcon(c, "usage", faint)
						ui.Text(c, T("No usage in this period")).FontSize(14).TextColor(muted)
						ui.Text(c, T("Choose another period or source.")).FontSize(12).TextColor(faint)
					})
				} else {
					if compact {
						a.usageTrend(c)
						a.usageModels(c)
					} else {
						ui.Row(c.Key("usage-charts")).FillWidth().AlignItems(ui.Start).Gap(24).Children(func() {
							ui.Column(c).Grow(2).Basis(0).MinWidth(0).Children(func() { a.usageTrend(c) })
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { a.usageModels(c) })
						})
					}
					a.usageSessions(c)
				}
				ui.Row(c).Gap(8).Children(func() {
					button(c, "usage-sources", T("Sources")).FontSize(11).OnClick(func() { u.Sources = true })
					ui.Text(c, Tf("%d log files", u.data.Stats.Files)).FontSize(10).TextColor(faint).Tooltip(Tf("Last scan: %s · Read %s", u.data.Stats.Elapsed.Round(time.Millisecond).String(), fmt.Sprintf("%d KiB", u.data.Stats.Bytes/1024)))
					ui.Box(c).Grow(1)
					if len(u.data.Diagnostics) > 0 {
						button(c, "usage-diagnostics", Tf("%d data notices", len(u.data.Diagnostics))).FontSize(11).TextColor(yellow).OnClick(func() { u.Diagnostics = true })
					}
				})
			})
		})
	})
}

func (a *App) usageMetrics(c *ui.Context, compact bool) {
	r := a.usage.report
	hero := func() {
		ui.Column(c.Key("usage-hero")).Grow(1).Basis(0).MinWidth(0).Padding(20).Radius(12).Background(accent.Alpha(.06)).Border(1, accent.Alpha(.15)).Gap(8).Children(func() {
			ui.Text(c, T("Tokens processed")).FontSize(12).TextColor(muted)
			ui.Text(c, tokenNumber(r.Total.Tokens.Total())).Label(T("Total tokens")).FontSize(38).FontWeight(700).Tooltip(fmt.Sprintf("%d", r.Total.Tokens.Total()))
			ui.Text(c, Tf("%d requests · %d sessions", r.Total.Requests, r.Sessions)).FontSize(12).TextColor(muted).Tooltip(T("Requests with recorded usage. Tool calls and user messages are not requests."))
			ui.Box(c).Grow(1)
			ui.Text(c, Tf("%s of tokens priced", usagePercent(r.Total.PricedTokens, r.Total.Tokens.Total()))).FontSize(10).TextColor(faint)
		})
	}
	cost := "—"
	if r.Total.PricedTokens > 0 {
		cost = fmt.Sprintf("$%.2f", r.Total.Cost)
	}
	values := []struct{ label, value, hint string }{
		{T("Fresh input"), tokenNumber(r.Total.Tokens.Input), T("Input excluding cache reads and writes.")},
		{T("Output"), tokenNumber(r.Total.Tokens.Output), T("Reasoning is included in output when reported by the source.")},
		{T("Cache hit rate"), usagePercent(r.Total.Tokens.CacheRead, r.Total.Tokens.Prompt()), T("Cache reads / all input tokens, weighted by token count.")},
		{T("Cost estimate"), cost, Tf("%s of tokens priced. Local prices or CLI-reported estimates; not an account bill.", usagePercent(r.Total.PricedTokens, r.Total.Tokens.Total()))},
	}
	metrics := func() {
		ui.Grid(c.Key("usage-metrics")).Columns(2).Gap(10).Grow(1).Basis(0).MinWidth(0).Children(func() {
			for _, v := range values {
				ui.Column(c.Key(v.label)).Padding(14).Gap(6).Radius(8).Background(bgSide).Border(1, edge).Tooltip(v.hint).Children(func() {
					ui.Text(c, v.label).FontSize(11).TextColor(muted)
					ui.Text(c, v.value).FontSize(23).FontWeight(600)
				})
			}
		})
	}
	if compact {
		ui.Column(c.Key("usage-summary")).FillWidth().Gap(12).Children(func() { ui.Row(c).FillWidth().Children(hero); ui.Row(c).FillWidth().Children(metrics) })
	} else {
		ui.Row(c.Key("usage-summary")).FillWidth().Gap(14).AlignItems(ui.Stretch).Children(func() { hero(); metrics() })
	}
}

func usageColors() []ui.Color { return []ui.Color{accent, green, ui.Hex("#9b87e8"), yellow} }
func (a *App) usageTrend(c *ui.Context) {
	days := a.usage.report.Days
	colors := usageColors()
	peak := int64(1)
	for _, d := range days {
		peak = max(peak, d.Tokens.Total())
	}
	ui.Column(c.Key("usage-trend")).FillWidth().Gap(10).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, T("Daily usage")).FontSize(14).FontWeight(600)
			ui.Box(c).Grow(1)
			ui.Text(c, tokenNumber(peak)).FontSize(10).TextColor(faint)
		})
		ui.Row(c).FillWidth().Height(150).Gap(3).AlignItems(ui.Stretch).Children(func() {
			for _, d := range days {
				t := d.Tokens
				ui.Box(c.Key(d.Date.Format("2006-01-02"))).Grow(1).Basis(0).MinWidth(0).Tooltip(fmt.Sprintf("%s · %s\n%s %s · %s %s\n%s %s · %s %s", d.Date.Format("Jan 02"), tokenNumber(t.Total()), T("Fresh input"), tokenNumber(t.Input), T("Output"), tokenNumber(t.Output), T("Cache read"), tokenNumber(t.CacheRead), T("Cache write"), tokenNumber(t.CacheWrite))).Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, border, 0)
					y := r.Y + r.H
					for j, n := range []int64{t.Input, t.Output, t.CacheRead, t.CacheWrite} {
						h := float32(float64(n)/float64(peak)) * r.H
						if h > 0 {
							y -= h
							p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, colors[j], 1)
						}
					}
				})
			}
		})
		if len(days) > 0 {
			ui.Row(c).Children(func() {
				ui.Text(c, days[0].Date.Format("Jan 02")).FontSize(10).TextColor(faint)
				ui.Box(c).Grow(1)
				ui.Text(c, days[len(days)-1].Date.Format("Jan 02")).FontSize(10).TextColor(faint)
			})
		}
		ui.Row(c).Gap(12).Children(func() {
			for j, name := range []string{"Fresh input", "Output", "Cache read", "Cache write"} {
				ui.Row(c.Key(j)).Gap(4).Children(func() {
					ui.Box(c).Size(6, 6).Radius(2).Background(colors[j])
					ui.Text(c, T(name)).FontSize(10).TextColor(muted)
				})
			}
		})
	})
}

func (a *App) usageModels(c *ui.Context) {
	r := a.usage.report
	ui.Column(c.Key("usage-models")).FillWidth().Gap(10).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, T("Models")).FontSize(14).FontWeight(600)
			ui.Box(c).Grow(1)
			button(c, "usage-pricing", T("Model pricing")).FontSize(11).OnClick(a.openUsagePricing)
		})
		for _, g := range r.Models[:min(8, len(r.Models))] {
			ui.Column(c.Key(g.Key)).FillWidth().Gap(5).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, g.Key).FontSize(12).SingleLine().Grow(1).MinWidth(0).Tooltip(g.Key)
					ui.Text(c, tokenNumber(g.Tokens.Total())).FontSize(12).TextColor(muted)
				})
				ui.Box(c).FillWidth().Height(4).Radius(2).Background(border).Draw(func(p *ui.Painter, rect ui.Rect) {
					rect.W *= float32(float64(g.Tokens.Total()) / float64(max(1, r.Total.Tokens.Total())))
					p.Fill(rect, accent.Alpha(.7), 2)
				})
			})
		}
	})
}

func (a *App) usageSessions(c *ui.Context) {
	u := &a.usage
	ui.Column(c.Key("usage-sessions")).FillWidth().Gap(10).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, T("Sessions")).FontSize(14).FontWeight(600)
			ui.Box(c).Grow(1)
			ui.Text(c, strconv.Itoa(len(u.rows))).FontSize(11).TextColor(muted)
		})
		u.list.Key = func(i int) any { return u.rows[i].Key }
		ui.List(c.Key("usage-session-list"), &u.list, len(u.rows), func(i int) {
			row := u.rows[i]
			ui.Row(c.Key(row.Key)).FillWidth().Height(52).Gap(10).Padding(6, 10).Radius(6).Background(bgSide).Children(func() {
				agentIcon(c, row.Agent, 22)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, row.Title).FontSize(12).SingleLine().Tooltip(row.Title)
					ui.Text(c, row.Project).FontSize(10).TextColor(faint).SingleLine().Tooltip(row.Cwd)
				})
				ui.Column(c).AlignItems(ui.End).Gap(3).Children(func() {
					ui.Text(c, tokenNumber(row.Tokens.Total())).FontSize(12).FontWeight(600)
					ui.Text(c, Tf("%d requests", row.Requests)).FontSize(10).TextColor(faint)
				})
			})
		}).Height(float32(min(5, len(u.rows))) * 56).FillWidth().Gap(4)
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
					ui.Text(c, s.Agent).FontSize(13)
					ui.Box(c).Grow(1)
					label := Tf("%d requests", s.Requests)
					if s.Files == 0 {
						label = T("No local logs")
					} else if s.Requests == 0 {
						label = T("No recorded usage")
					}
					ui.Text(c, label).FontSize(11).TextColor(muted)
				})
				ui.Text(c, s.Path).FontSize(10).TextColor(faint).SingleLine().Tooltip(s.Path)
			})
		}
		button(c, "close", T("Close")).OnClick(func() { a.usage.Sources = false })
	})
	modal(c, "usage-prices", &a.usage.pricing.Open, 440, func() {
		f := &a.usage.pricing
		dialogTitle(c, T("Model pricing"))
		ui.Text(c, T("USD per million tokens")).FontSize(12).TextColor(muted)
		ui.Select(c.Key("price-model"), &f.Model, a.usage.models).Label(T("Price model")).Disabled(f.Busy).OnChange(a.loadUsageRate)
		for _, v := range []struct {
			name  string
			value *string
		}{{"Fresh input", &f.Input}, {"Output", &f.Output}, {"Cache read", &f.Read}, {"Cache write", &f.Write}} {
			field(c, T(v.name), func() {
				ui.TextInput(c.Key(v.name), v.value).Label(Tf("%s price", T(v.name))).Placeholder("0.00").Height(32).Disabled(f.Busy)
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(12).TextColor(red)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			button(c, "cancel", T("Cancel")).Disabled(f.Busy).OnClick(func() { f.Open = false })
			ui.PrimaryButton(c, T("Save prices")).Height(32).Disabled(f.Busy).OnClick(a.saveUsageRate)
		})
	})
	modal(c, "usage-data-notices", &a.usage.Diagnostics, 620, func() {
		dialogTitle(c, T("Usage data notices"))
		ui.Scroll(c).MaxHeight(380).FillWidth().Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				for _, d := range a.usage.data.Diagnostics {
					ui.Column(c).Gap(4).Children(func() { ui.Text(c, d.Message).FontSize(12); ui.Text(c, d.Path).FontSize(10).TextColor(faint) })
				}
			})
		})
		button(c, "close", T("Close")).OnClick(func() { a.usage.Diagnostics = false })
	})
}
