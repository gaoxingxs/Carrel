package desktop

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"carrel/internal/usage"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func dailyCost(g usage.Group) string {
	if g.Requests == 0 {
		return "$0.00"
	}
	if g.PricedTokens == 0 {
		return "—"
	}
	s := fmt.Sprintf("$%.2f", g.Cost)
	if g.PricedTokens < g.Tokens.Total() {
		s += "*"
	}
	return s
}
func dailyColor(model string) style.Color {
	// Keep the most common families distinct, including the two Gemini models
	// usually present together in real Antigravity accounting.
	switch name := strings.ToLower(model); {
	case strings.Contains(name, "hydrogen"), strings.Contains(name, "flash-worker"):
		return green
	case strings.Contains(name, "neon"):
		return accentInk
	case strings.Contains(name, "argon"):
		return style.RGB(151, 117, 250)
	case strings.Contains(name, "carbon"), strings.Contains(name, "orchestrator"):
		return style.RGB(35, 160, 183)
	case strings.Contains(name, "opus"):
		return style.RGB(224, 125, 150)
	case strings.Contains(name, "sonnet"):
		return yellow
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(model))
	palette := []style.Color{accentInk, green, yellow, style.RGB(151, 117, 250), style.RGB(35, 160, 183), style.RGB(224, 125, 150)}
	return palette[int(h.Sum32())%len(palette)]
}
func dailyPriceHint() string {
	return Tf("Offline reference prices: %s · local prices override · estimates, not subscription charges. * Partially priced.", usage.ReferencePriceDate)
}
func (a *App) dailyDate() {
	u := &a.daily
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		iconButton("daily-prev", "back", T("Previous day")).OnClick(modelAction(func() { a.dailyMove(-1) }))
		ui.Text(u.Day.Format("2006-01-02")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textLabel)
		}), style.FontWeight(600))
		iconButton("daily-next", "forward", T("Next day")).Disabled(u.Day.Format("2006-01-02") >= time.Now().Format("2006-01-02")).OnClick(modelAction(func() { a.dailyMove(1) }))
		ui.Spacer()
		ui.Text(Tf("%d calls · %d sessions", u.report.Total.Requests, u.report.Sessions)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
}
func (a *App) dailyOverview() {
	c := ui.Current()
	u := &a.daily
	d := u.dashboard
	today := d.Today.Total
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Text(T("Today")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Spacer()
		ui.Text(Tf("Reference prices · %s", usage.ReferencePriceDate)).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		})).Tooltip(dailyPriceHint())
	})
	size := c.Size()
	ui.Box().Key("daily-metrics").Style(style.Dynamic(func() style.Attr {
		columns := 4
		if size.Get().Width < 540 {
			columns = 2
		}
		return style.Columns(style.Repeat(columns, style.Fr(1)))
	}), style.Width(style.Fill), style.Gap(8)).Children(func() {
		for _, v := range []struct{ label, value string }{
			{"Estimated cost", dailyCost(today)}, {"Calls", strconv.Itoa(today.Requests)},
			{"Tokens", tokenNumber(today.Tokens.Total())}, {"Cache hit", usagePercent(today.Tokens.CacheRead, today.Tokens.Prompt())},
		} {
			ui.Column().Key(v.label).Style(style.MinWidth(0), style.Padding(10), style.Gap(4), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.Background(fillHover)
			})).Children(func() {
				ui.Text(modelValue(func() string {
					return T(v.label)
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
			})
		}
	})
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Text(T("Cost by model")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textLabel)
		}), style.FontWeight(600))
		ui.Spacer()
		segmented(&u.Period, T("7 days"), T("30 days"), T("All history")).Label(T("History range")).OnChange(modelAction(func() { u.LedgerPage = 0; a.refreshDaily(false) }))
	})
	a.dailyCostChart()
	dailyLegend(dailyLedgerModels(d.Bars))
	ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Wrap(true)).Children(func() {
		ui.Text(modelValue(func() string {
			return Tf("Period %s", dailyCost(d.Period))
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.FontWeight(600)).Tooltip(dailyPriceHint())
		avg := d.Period
		avg.Cost /= float64(max(1, len(d.Ledger)))
		ui.Text(Tf("Daily average %s", dailyCost(avg))).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Spacer()
		ui.Text(modelValue(func() string {
			return Tf("%d calls · %s tokens", d.Period.Requests, tokenNumber(d.Period.Tokens.Total()))
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	a.dailyLedger()
	modelShow(
		func() bool {
			return d.PeriodMissCalls > 0
		}, func() {
			ui.Text(modelValue(func() string {
				return dailyMissSummary(d.PeriodMissCalls, d.PeriodMissPriced, d.PeriodMissCost)
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			})).Tooltip(T("Compared with the previous large prompt in the same conversation and model. An accounting heuristic, not proof of server cache behavior."))
		})
}
func dailyMissSummary(calls, priced int, cost float64) string {
	return Tf("%d suspected cache misses · %s estimated overhead", calls, dailyMissCost(calls, priced, cost))
}
func dailyMissCost(calls, priced int, cost float64) string {
	if calls == 0 {
		return "$0.0000"
	}
	value := "—"
	if priced > 0 {
		value = fmt.Sprintf("$%.4f", cost)
		if priced < calls {
			value += "*"
		}
	}
	return value
}
func dailyLedgerModels(days []usage.LedgerDay) []string {
	var models []string
	for _, d := range days {
		for _, g := range d.Models {
			if !slices.Contains(models, g.Key) {
				models = append(models, g.Key)
			}
		}
	}
	slices.Sort(models)
	return models
}
func dailyLegend(models []string) {
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
		for _, m := range models {
			ui.Row().Key(m).Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(2), style.Background(dailyColor(m)))
				ui.Text(m).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(muted)
				}), style.SingleLine(true))
			})
		}
	})
}
func (a *App) dailyCostChart() {
	d := a.daily.dashboard
	peak := .01
	for _, b := range d.Bars {
		peak = max(peak, b.Total.Cost)
	}
	ui.Column().Key("daily-cost-chart").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			ui.Spacer()
			ui.Textf("$%.2f", peak).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
		})
		ui.Row().Style(style.Width(style.Fill), style.Height(108), style.Gap(4)).Children(func() {
			for _, b := range d.Bars {
				var tip strings.Builder
				fmt.Fprintf(&tip, "%s · %s", b.Date.Format("2006-01-02"), dailyCost(b.Total))
				for _, g := range b.Models {
					fmt.Fprintf(&tip, "\n%s  %s", g.Key, dailyCost(g))
				}
				colors := make([]style.Color, len(b.Models))
				for j, g := range b.Models {
					colors[j] = dailyColor(g.Key)
				}
				base := edge
				ui.ButtonBase().Key(b.Date.String()).Label(Tf("Usage on %s", b.Date.Format("2006-01-02"))).Tooltip(tip.String()).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(108)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, base, 0)
						y := r.Y + r.H - 1
						for j, g := range b.Models {
							h := float32(g.Cost/peak) * (r.H - 2)
							if h <= 0 {
								continue
							}
							y -= h
							p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: max(.5, h-.5)}, colors[j], 2)
						}
					}).OnClick(modelAction(func() { a.dailySelectDay(b.Date) }))
			}
		})
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			ui.Text(modelValue(func() string {
				return d.Start.Format("01-02")
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
			ui.Spacer()
			modelShow(
				func() bool {
					return len(d.Ledger) > 62
				}, func() {
					ui.Text(T("Weekly bars")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
					ui.Spacer()
				})
			ui.Text(modelValue(func() string {
				return d.End.AddDate(0, 0, -1).Format("01-02")
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
		})
	})
}
func (a *App) dailySelectDay(day time.Time) {
	u := &a.daily
	u.Day = day
	u.View = 1
	u.Tab = 2
	u.Page = 0
	u.Expanded = ""
	u.Model = ""
	u.Session = ""
	u.Misses = false
	a.refreshDaily(false)
}

// Horizontal tables retain legible columns in compact windows.
type dailyColumn struct {
	title string
	width float32
}

func dailyTable(key string, cols []dailyColumn, body func()) {
	var width float32
	for _, col := range cols {
		width += col.width
	}
	width += 16
	ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Key(key).Children(func() {
		ui.Column().Style(style.Width(width), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Padding(8), themeStyle(func() style.Attr {
				return style.Background(fillHover)
			}), style.Radius(4)).Children(func() {
				for _, col := range cols {
					ui.Text(T(col.title)).Style(style.Width(col.width), style.NoShrink(true), style.SingleLine(true), themeStyle(func() style.Attr {
						return style.FontSize(textMicro)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
				}
			})
			body()
		})
	})
}
func dailyCells(cols []dailyColumn, values []string) {
	for i, col := range cols {
		ui.Text(values[i]).Style(style.Width(col.width), style.NoShrink(true), style.SingleLine(true), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		})).Tooltip(values[i])
	}
}
func dailyPager(key string, page *int, count int) {
	pages := max(1, (count+7)/8)
	*page = min(*page, pages-1)
	if pages == 1 {
		return
	}
	ui.Row().Key(key).Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Spacer()
		iconButton("prev", "back", T("Previous page")).Disabled(*page == 0).OnClick(modelAction(func() { *page-- }))
		ui.Textf("%d / %d", *page+1, pages).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}))
		iconButton("next", "forward", T("Next page")).Disabled(*page == pages-1).OnClick(modelAction(func() { *page++ }))
	})
}
func (a *App) dailyLedger() {
	u := &a.daily
	days := u.dashboard.Ledger
	u.LedgerPage = min(u.LedgerPage, max(0, (len(days)-1)/8))
	cols := []dailyColumn{{"Date", 92}, {"Cost", 74}, {"Sessions", 64}, {"Calls", 56}, {"Tokens", 82}, {"Fresh input", 80}, {"Cache read", 80}, {"Cache write", 80}, {"Output", 72}, {"Cache hit", 70}, {"Weekly observed change", 300}}
	dailyTable("daily-ledger", cols, func() {
		for n := u.LedgerPage * 8; n < min(len(days), (u.LedgerPage+1)*8); n++ {
			d := days[len(days)-1-n]
			t := d.Total.Tokens
			observed, tip := dailyObservedText(u.ledgerChanges[d.Date.Format("2006-01-02")])
			row := ui.ButtonBase().Key(d.Date.String()).Label(modelValue(func() string {
				return Tf("Open day %s", d.Date.Format("2006-01-02"))
			})).Style(style.Width(style.Fill), style.Padding(8), themeStyle(func() style.Attr {
				return style.BorderColor(edge)
			}), style.BorderWidth(0, 0, 1, 0))
			row.Tooltip(tip)
			row.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.Background(fillHover))
			}))

			row.Children(func() {
				ui.Row().Children(func() {
					dailyCells(cols, []string{d.Date.Format("2006-01-02"), dailyCost(d.Total), strconv.Itoa(d.Sessions), strconv.Itoa(d.Total.Requests), tokenNumber(t.Total()), tokenNumber(t.Input), tokenNumber(t.CacheRead), tokenNumber(t.CacheWrite), tokenNumber(t.Output), usagePercent(t.CacheRead, t.Prompt()), observed})
				})
			}).OnClick(modelAction(func() { a.dailySelectDay(d.Date) }))
		}
	})
	dailyPager("daily-ledger-pages", &u.LedgerPage, len(days))
}
func (a *App) dailyCalls() {
	u := &a.daily
	d := u.dashboard
	a.dailyDate()
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		segmented(&u.Tab, T("Models"), T("Sessions"), T("Calls")).Label(T("Daily usage details")).OnChange(modelAction(func() { u.Page = 0; u.Expanded = "" }))
		names := append([]string{T("All models")}, d.Models...)
		selected := u.Model
		if selected == "" {
			selected = names[0]
		}
		dropdown("daily-model", &selected, names).Style(style.Width(220)).Label(T("Model filter")).OnChange(modelAction(func() {
			u.Model = selected
			if selected == names[0] {
				u.Model = ""
			}
			u.Page = 0
			a.refreshDaily(false)
		}))
		ui.Checkbox(bindField(&u.Misses), T("Cache misses only")).Key("daily-misses").Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		})).OnChange(modelAction(func() { u.Page = 0; a.refreshDaily(false) }))
		if u.Session != "" {
			ui.Button(Tf("Session %s ×", shortID(u.Session))).OnClick(modelAction(func() { u.Session = ""; u.Page = 0; a.refreshDaily(false) }))
		}
	})
	ui.Row().Style(style.Width(style.Fill), style.Gap(14), style.Wrap(true)).Children(func() {
		ui.Text(dailyCost(u.report.Total)).Style(style.FontSize(24), style.FontWeight(600)).Tooltip(dailyPriceHint())
		ui.Text(Tf("%d calls · %s tokens", u.report.Total.Requests, tokenNumber(u.report.Total.Tokens.Total()))).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Text(Tf("Cache hit %s", usagePercent(u.report.Total.Tokens.CacheRead, u.report.Total.Tokens.Prompt()))).Style(themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	})
	modelShow(
		func() bool {
			return d.MissCalls > 0
		}, func() {
			ui.Text(modelValue(func() string {
				return dailyMissSummary(d.MissCalls, d.MissPriced, d.MissCost)
			})).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(yellow)
			})).
				Tooltip(T("Compared with the previous large prompt in the same conversation and model. An accounting heuristic, not proof of server cache behavior."))
		})
	if len(u.report.Calls) == 0 {
		ui.Text(T("No usage on this day")).Style(themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		return
	}
	if u.Tab == 2 {
		a.dailyCallRows()
	} else {
		a.dailyGroupRows()
	}
}
func (a *App) dailyCallRows() {
	u := &a.daily
	calls := u.report.Calls
	u.Page = min(u.Page, max(0, (len(calls)-1)/8))
	cols := []dailyColumn{{"Time", 76}, {"Session", 84}, {"Model", 194}, {"Cost", 76}, {"Fresh input", 80}, {"Output", 72}, {"Cache read", 80}, {"Cache write", 80}, {"Cache hit", 76}, {"tok/s", 64}, {"TTFT", 64}, {"Duration", 70}}
	dailyTable("daily-calls", cols, func() {
		for i := u.Page * 8; i < min(len(calls), (u.Page+1)*8); i++ {
			e := calls[i]
			t := e.Tokens
			cost := "—"
			if e.HasCost {
				cost = fmt.Sprintf("$%.4f", e.Cost)
			}
			speed, first, duration := "—", "—", "—"
			if e.Streaming > 0 {
				seconds := (e.TTFT + e.Streaming).Seconds()
				speed = fmt.Sprintf("%.1f", float64(t.Output)/seconds)
				first = fmt.Sprintf("%.2fs", e.TTFT.Seconds())
				duration = fmt.Sprintf("%.2fs", seconds)
			}
			row := ui.ButtonBase().Key(e.Key).Label(Tf("Call at %s", e.Time.Local().Format("15:04:05"))).Style(style.Width(style.Fill), style.Padding(8), themeStyle(func() style.Attr {
				return style.BorderColor(edge)
			}), style.BorderWidth(0, 0, 1, 0))
			if e.HasCost && e.Cost >= .5 {
				row.Style(themeStyle(func() style.Attr {
					return style.Background(yellow.Alpha(.08))
				}))
			}
			row.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.Background(fillHover))
			}))

			row.Children(func() {
				ui.Row().Children(func() {
					dailyCells(cols, []string{e.Time.Local().Format("15:04:05"), shortID(e.Session), usage.DisplayModel(e), cost, tokenNumber(t.Input), tokenNumber(t.Output), tokenNumber(t.CacheRead), tokenNumber(t.CacheWrite), usagePercent(t.CacheRead, t.Prompt()), speed, first, duration})
				})
			}).
				OnClick(modelAction(func() {
					if u.Expanded == e.Key {
						u.Expanded = ""
					} else {
						u.Expanded = e.Key
					}
				}))
			if u.Expanded == e.Key {
				ui.Column().Style(style.Padding(8, 12), style.Gap(6)).Children(func() {
					ui.Text(Tf("Session %s · input %s · output %s · cache read %s · cache write %s", e.Session, tokenNumber(t.Input), tokenNumber(t.Output), tokenNumber(t.CacheRead), tokenNumber(t.CacheWrite))).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					if e.Streaming > 0 {
						ui.Text(Tf("First token %.2fs · generation %.2fs", e.TTFT.Seconds(), e.Streaming.Seconds())).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(muted)
						}))
					}
					if miss := u.dashboard.Misses[e.Key]; miss.Tokens > 0 {
						ui.Text(Tf("Suspected cache miss: %s tokens · %s", tokenNumber(miss.Tokens), T(miss.Reason))).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), themeStyle(func() style.Attr {
							return style.TextColor(yellow)
						}))
					}
					ui.Button(T("Filter this session")).OnClick(modelAction(func() { u.Session = e.Session; u.Page = 0; u.Expanded = ""; a.refreshDaily(false) }))
				})
			}
		}
	})
	dailyPager("daily-call-pages", &u.Page, len(calls))
}
func (a *App) dailyGroupRows() {
	u := &a.daily
	groups := u.dashboard.DetailsModels
	title := "Model"
	if u.Tab == 1 {
		groups = u.dashboard.DetailsSessions
		title = "Session"
	}
	u.Page = min(u.Page, max(0, (len(groups)-1)/8))
	cols := []dailyColumn{{title, 220}, {"Calls", 60}, {"Cost", 82}, {"Tokens", 82}, {"Cache hit", 80}, {"Median tok/s", 92}, {"TTFT", 72}, {"Miss overhead", 108}}
	dailyTable("daily-groups", cols, func() {
		for i := u.Page * 8; i < min(len(groups), (u.Page+1)*8); i++ {
			g := groups[i]
			name := g.Key
			if u.Tab == 1 {
				name = shortID(name)
			}
			speed, ttft := "—", "—"
			if g.Timing.Samples > 0 {
				speed = fmt.Sprintf("%.1f", g.Timing.Median)
				ttft = fmt.Sprintf("%.2fs", g.Timing.TTFTMedian)
			}
			ui.ButtonBase().Key(g.Key).Label(Tf("Inspect %s", g.Key)).Style(style.Width(style.Fill), style.Padding(8), themeStyle(func() style.Attr {
				return style.BorderColor(edge)
			}), style.BorderWidth(0, 0, 1, 0)).
				Children(func() {
					ui.Row().Children(func() {
						dailyCells(cols, []string{name, strconv.Itoa(g.Requests), dailyCost(g.Group), tokenNumber(g.Tokens.Total()), usagePercent(g.Tokens.CacheRead, g.Tokens.Prompt()), speed, ttft, dailyMissCost(g.MissCalls, g.MissPriced, g.MissCost)})
					})
				}).
				OnClick(modelAction(func() {
					if u.Tab == 1 {
						u.Session = g.Key
					} else {
						u.Model = g.Key
					}
					u.Tab = 2
					u.Page = 0
					a.refreshDaily(false)
				}))
		}
	})
	dailyPager("daily-group-pages", &u.Page, len(groups))
}
func dailySpeedText(t usage.Timing) string {
	if t.Samples < 3 || t.Median == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f", t.Median)
}
func (a *App) dailySpeed() {
	u := &a.daily
	d := u.dashboard
	if len(d.Speed) == 0 {
		ui.Text(T("Not enough timed calls yet")).Style(themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Text(T("Generation speed · tok/s")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textLabel)
		}), style.FontWeight(600))
		ui.Spacer()
		segmented(&u.HourView, T("Last 24 hours"), T("Today")).Label(T("Speed time range"))
	})
	var names []string
	var hours, days [][]usage.Timing
	for _, s := range d.Speed {
		names = append(names, s.Model)
		h := s.Hours
		if u.HourView == 1 {
			h = s.TodayHours
		}
		hours = append(hours, h)
		days = append(days, s.Days)
	}
	dailySpeedChart("daily-hour-speed", names, hours, true)
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		start := d.HourStart.Format("01-02 15:04")
		if u.HourView == 1 {
			start = "00:00"
		}
		ui.Text(start).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
		ui.Spacer()
		end := "23:00"
		if u.HourView == 0 {
			end = d.HourStart.Add(23 * time.Hour).Format("01-02 15:04")
		}
		ui.Text(end).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
	})
	ui.Text(T("Last 30 days · daily median")).Style(themeStyle(func() style.Attr {
		return style.FontSize(textLabel)
	}), style.FontWeight(600))
	dailySpeedChart("daily-month-speed", names, days, false)
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		ui.Text(modelValue(func() string {
			return d.End.AddDate(0, 0, -30).Format("01-02")
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
		ui.Spacer()
		ui.Text(T("Today")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textMicro)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
	})
	dailyLegend(names)
	cols := []dailyColumn{{"Model", 230}, {"Last hour", 88}, {"Today", 88}, {"Previous 7d", 96}, {"30 days", 88}, {"TTFT today", 92}, {"Samples today", 100}}
	dailyTable("daily-speed-stats", cols, func() {
		for _, s := range d.Speed {
			first := "—"
			if s.Today.Samples >= 3 {
				first = fmt.Sprintf("%.2fs", s.Today.TTFTMedian)
			}
			ui.Row().Key(s.Model).Style(style.Padding(8)).Children(func() {
				dailyCells(cols, []string{s.Model, dailySpeedText(s.Recent), dailySpeedText(s.Today), dailySpeedText(s.Week), dailySpeedText(s.Month), first, strconv.Itoa(s.Today.Samples)})
			})
		}
	})
	ui.Text(T("At least 3 samples per point · includes thinking and first-token wait")).Style(themeStyle(func() style.Attr {
		return style.FontSize(textMicro)
	}), themeStyle(func() style.Attr {
		return style.TextColor(faint)
	})).
		Tooltip(T("Top 5 models by valid samples. Output ≥100 tokens and duration ≥0.3s. 7/30-day baselines are medians of daily medians; gaps stay disconnected."))
}
func dailySpeedChart(key string, names []string, values [][]usage.Timing, hourly bool) {
	peak := 1.0
	count := 0
	for _, line := range values {
		count = max(count, len(line))
		for _, t := range line {
			if t.Samples >= 3 {
				peak = max(peak, t.Median)
			}
		}
	}
	colors := make([]style.Color, len(names))
	for i, name := range names {
		colors[i] = dailyColor(name)
	}
	grid := edge
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			ui.Spacer()
			ui.Textf("%.0f tok/s", peak).Style(themeStyle(func() style.Attr {
				return style.FontSize(textMicro)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(120)).Draw(func(p *ui.Painter, r ui.Rect) {
			for j := 0; j < 3; j++ {
				y := r.Y + r.H*float32(j)/2
				p.Line(r.X, y, r.X+r.W, y, 1, grid)
			}
			for n, line := range values {
				prev := -1
				var px, py float32
				for i, t := range line {
					if t.Samples < 3 {
						continue
					}
					x := r.X + 3 + float32(i)/float32(max(1, count-1))*(r.W-6)
					y := r.Y + r.H - 3 - float32(t.Median/peak)*(r.H-6)
					if prev >= 0 && (i-prev == 1 || hourly && i-prev <= 2) {
						p.StrokePath((&ui.Path{}).MoveTo(px, py).LineTo(x, y), 2, colors[n])
					}
					p.Fill(ui.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5}, colors[n], 3)
					prev = i
					px = x
					py = y
				}
			}
		}).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				for i := 0; i < count; i++ {
					var tip strings.Builder
					for n, line := range values {
						if i < len(line) && line[i].Samples > 0 {
							fmt.Fprintf(&tip, "%s · %s tok/s · %d\n", names[n], dailySpeedText(line[i]), line[i].Samples)
						}
					}
					ui.Box().Key(i).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill)).Tooltip(strings.TrimSpace(tip.String()))
				}
			})
		})
	})
}
