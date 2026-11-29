package usage

import (
	"cmp"
	"slices"
	"time"
)

type DashboardOptions struct {
	Now, Day       time.Time
	Days           int // 0: all, bounded to 400 calendar days
	Source         Source
	Model, Session string
	Misses         bool
}
type LedgerDay struct {
	Date     time.Time
	Total    Group
	Sessions int
	Models   []Group
}
type CacheMiss struct {
	Tokens int64
	Cost   float64
	Priced bool
	Reason string
}
type DetailGroup struct {
	Group
	Timing                Timing
	MissCost              float64
	MissCalls, MissPriced int
}
type SpeedSeries struct {
	Model                      string
	Today, Week, Month, Recent Timing
	Hours, TodayHours          []Timing
	Days                       []Timing
}
type Dashboard struct {
	Today                                         DailyReport
	Day                                           DailyReport
	Ledger, Bars                                  []LedgerDay
	Period                                        Group
	Models                                        []string
	DetailsModels, DetailsSessions                []DetailGroup
	Misses                                        map[string]CacheMiss
	MissCost                                      float64
	MissCalls, ExpensiveCalls                     int
	MissPriced, PeriodMissCalls, PeriodMissPriced int
	PeriodMissCost                                float64
	Speed                                         []SpeedSeries
	Start, End, HourStart                         time.Time
}

func DisplayModel(e Event) string {
	if e.DisplayModel != "" {
		return e.DisplayModel
	}
	return e.Model
}
func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
func sampleSpeed(e Event) (float64, bool) {
	d := e.TTFT + e.Streaming
	if e.Tokens.Output < 100 || d < 300*time.Millisecond || e.Streaming <= 0 {
		return 0, false
	}
	return float64(e.Tokens.Output) / d.Seconds(), true
}
func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	x := float64(len(v)-1) * p
	i := int(x)
	if i == len(v)-1 {
		return v[i]
	}
	return v[i] + (v[i+1]-v[i])*(x-float64(i))
}
func timing(events []Event) Timing {
	var speed, first []float64
	for _, e := range events {
		if v, ok := sampleSpeed(e); ok {
			speed = append(speed, v)
			first = append(first, e.TTFT.Seconds())
		}
	}
	return Timing{Samples: len(speed), Median: percentile(speed, .5), P25: percentile(speed, .25), P75: percentile(speed, .75), TTFTP90: percentile(first, .9), TTFTMedian: percentile(first, .5)}
}

// Cache miss estimates deliberately use only accounting data. They cannot
// distinguish a user pause from an agent pause or prove server cache behavior.
func cacheMisses(events []Event, prices Prices) map[string]CacheMiss {
	last := map[string]Event{}
	out := map[string]CacheMiss{}
	ordered := slices.Clone(events)
	slices.SortFunc(ordered, func(a, b Event) int { return a.Time.Compare(b.Time) })
	for _, e := range ordered {
		key := e.Session + "\x00" + e.Model
		prev, ok := last[key]
		if e.Tokens.Prompt() < 20000 {
			continue
		}
		if ok {
			miss := min(prev.Tokens.Prompt(), e.Tokens.Prompt()) - e.Tokens.CacheRead
			if miss >= 20000 {
				m := CacheMiss{Tokens: miss, Reason: "other"}
				if float64(e.Tokens.Prompt()) < float64(prev.Tokens.Prompt())*.6 {
					m.Reason = "context reduction"
				} else if e.Time.Sub(prev.Time) > prev.TTFT+prev.Streaming+time.Minute {
					m.Reason = "pause"
				}
				if r, found := AntigravityRate(e, prices); found {
					input := r.Input
					if e.Tokens.CacheWrite > 0 {
						input = r.CacheWrite
					}
					m.Cost = float64(miss) * max(0, input-r.CacheRead) / 1e6
					m.Priced = true
				}
				out[e.Key] = m
			}
		}
		last[key] = e
	}
	return out
}

func BuildDashboard(raw []Event, prices Prices, o DashboardOptions) Dashboard {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.Day.IsZero() {
		o.Day = o.Now
	}
	today := midnight(o.Now)
	day := midnight(o.Day)
	events := slices.DeleteFunc(PriceAntigravity(raw, prices), func(e Event) bool { return e.Tokens.Total() == 0 })
	d := Dashboard{End: today.AddDate(0, 0, 1), Misses: cacheMisses(events, prices)}
	d.Today = Daily(events, today, o.Source)
	var selected []Event
	names := map[string]bool{}
	for _, e := range events {
		if o.Source != 0 && e.Sources&o.Source == 0 {
			continue
		}
		if e.Time.Before(day) || !e.Time.Before(day.AddDate(0, 0, 1)) {
			continue
		}
		names[e.Model] = true
		if o.Model != "" && e.Model != o.Model || o.Session != "" && e.Session != o.Session || o.Misses && d.Misses[e.Key].Tokens == 0 {
			continue
		}
		selected = append(selected, e)
	}
	for m := range names {
		d.Models = append(d.Models, m)
	}
	slices.Sort(d.Models)
	d.Day = Daily(selected, day, o.Source)
	for _, e := range selected {
		if m := d.Misses[e.Key]; m.Tokens > 0 {
			d.MissCalls++
			d.MissCost += m.Cost
			if m.Priced {
				d.MissPriced++
			}
		}
		if e.HasCost && e.Cost >= .5 {
			d.ExpensiveCalls++
		}
	}
	d.DetailsModels = detailGroups(selected, d.Misses, false)
	d.DetailsSessions = detailGroups(selected, d.Misses, true)
	days := o.Days
	if days <= 0 {
		days = 1
		earliest := today
		for _, e := range events {
			if (o.Source == 0 || e.Sources&o.Source != 0) && e.Time.Before(earliest) {
				earliest = e.Time.In(today.Location())
			}
		}
		for at := today; at.After(midnight(earliest)) && days < 400; at = at.AddDate(0, 0, -1) {
			days++
		}
	}
	days = min(400, max(1, days))
	d.Start = today.AddDate(0, 0, 1-days)
	byDay := map[string][]Event{}
	for _, e := range events {
		if e.Time.Before(d.Start) || !e.Time.Before(d.End) || o.Source != 0 && e.Sources&o.Source == 0 {
			continue
		}
		key := e.Time.In(today.Location()).Format("2006-01-02")
		byDay[key] = append(byDay[key], e)
		d.Period.add(e)
		if m := d.Misses[e.Key]; m.Tokens > 0 {
			d.PeriodMissCalls++
			d.PeriodMissCost += m.Cost
			if m.Priced {
				d.PeriodMissPriced++
			}
		}
	}
	for at := d.Start; at.Before(d.End); at = at.AddDate(0, 0, 1) {
		r := Aggregate(byDay[at.Format("2006-01-02")], Filter{})
		d.Ledger = append(d.Ledger, LedgerDay{at, r.Total, r.Sessions, r.Models})
	}
	d.Bars = slices.Clone(d.Ledger)
	if days > 62 {
		d.Bars = nil
		for j := 0; j < len(d.Ledger); j += 7 {
			end := min(j+7, len(d.Ledger))
			var week []Event
			for _, v := range d.Ledger[j:end] {
				week = append(week, byDay[v.Date.Format("2006-01-02")]...)
			}
			r := Aggregate(week, Filter{})
			d.Bars = append(d.Bars, LedgerDay{d.Ledger[j].Date, r.Total, r.Sessions, r.Models})
		}
	}
	d.HourStart = o.Now.Truncate(time.Hour).Add(-23 * time.Hour)
	d.Speed = speedSeries(events, o.Source, o.Now)
	return d
}

func detailGroups(events []Event, misses map[string]CacheMiss, session bool) []DetailGroup {
	groups := map[string][]Event{}
	for _, e := range events {
		key := e.Model
		if session {
			key = e.Session
		}
		groups[key] = append(groups[key], e)
	}
	var out []DetailGroup
	for key, es := range groups {
		g := DetailGroup{Group: Group{Key: key}, Timing: timing(es)}
		for _, e := range es {
			g.add(e)
			if m := misses[e.Key]; m.Tokens > 0 {
				g.MissCalls++
				g.MissCost += m.Cost
				if m.Priced {
					g.MissPriced++
				}
			}
		}
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b DetailGroup) int {
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), cmp.Compare(b.Tokens.Total(), a.Tokens.Total()), cmp.Compare(a.Key, b.Key))
	})
	return out
}

func speedSeries(events []Event, source Source, now time.Time) []SpeedSeries {
	today := midnight(now)
	start := today.AddDate(0, 0, -29)
	hours := now.Truncate(time.Hour).Add(-23 * time.Hour)
	models := map[string][]Event{}
	for _, e := range events {
		if e.Time.Before(start) || e.Time.After(now) || source != 0 && e.Sources&source == 0 {
			continue
		}
		if _, ok := sampleSpeed(e); ok {
			models[DisplayModel(e)] = append(models[DisplayModel(e)], e)
		}
	}
	type named struct {
		name   string
		events []Event
	}
	var ordered []named
	for name, es := range models {
		ordered = append(ordered, named{name, es})
	}
	slices.SortFunc(ordered, func(a, b named) int { return cmp.Or(len(b.events)-len(a.events), cmp.Compare(a.name, b.name)) })
	var out []SpeedSeries
	for _, v := range ordered[:min(5, len(ordered))] {
		s := SpeedSeries{Model: v.name}
		daily := make([][]Event, 30)
		hourly := make([][]Event, 24)
		dayHours := make([][]Event, 24)
		var recent []Event
		for _, e := range v.events {
			at := e.Time.In(today.Location())
			for j := 29; j >= 0; j-- {
				if !at.Before(start.AddDate(0, 0, j)) {
					daily[j] = append(daily[j], e)
					break
				}
			}
			if !e.Time.Before(hours) {
				j := int(e.Time.Sub(hours) / time.Hour)
				if j < 24 {
					hourly[j] = append(hourly[j], e)
				}
			}
			if !at.Before(today) {
				dayHours[at.Hour()] = append(dayHours[at.Hour()], e)
			}
			if !e.Time.Before(now.Add(-time.Hour)) {
				recent = append(recent, e)
			}
		}
		for _, es := range daily {
			s.Days = append(s.Days, timing(es))
		}
		for _, es := range hourly {
			s.Hours = append(s.Hours, timing(es))
		}
		for _, es := range dayHours {
			s.TodayHours = append(s.TodayHours, timing(es))
		}
		s.Today = s.Days[29]
		s.Recent = timing(recent)
		span := func(from, to int) Timing {
			var speeds, first []float64
			n := 0
			for _, t := range s.Days[from:to] {
				n += t.Samples
				if t.Samples >= 3 {
					speeds = append(speeds, t.Median)
					first = append(first, t.TTFTMedian)
				}
			}
			return Timing{Samples: n, Median: percentile(speeds, .5), TTFTMedian: percentile(first, .5)}
		}
		s.Week = span(22, 29)
		s.Month = span(0, 30)
		out = append(out, s)
	}
	return out
}
