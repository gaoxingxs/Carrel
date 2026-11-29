package usage

import (
	"context"
	"slices"
	"time"

	"carrel/internal/agents"
)

type Capabilities struct{ Accounting, Timing, PassiveQuota bool }

// DailyProvider is the extension point for other built-in agents. An unsupported
// capability is not an invitation to query an agent's remote API.
type DailyProvider interface {
	ID() string
	Capabilities() Capabilities
	Scan(context.Context) Snapshot
}

type AntigravityProvider struct{ *Index }

func NewAntigravity(root, cache string) *AntigravityProvider {
	return &AntigravityProvider{New(agents.Roots{Antigravity: root}, cache)}
}
func (*AntigravityProvider) ID() string                 { return "antigravity" }
func (*AntigravityProvider) Capabilities() Capabilities { return Capabilities{true, true, true} }

type Timing struct {
	Samples                   int
	Median, P25, P75, TTFTP90 float64
	TTFTMedian                float64
}
type DailyReport struct {
	Report
	Trend  []Day
	Calls  []Event
	Timing Timing
}

func Daily(events []Event, day time.Time, source Source) DailyReport {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	f := Filter{Since: day, Until: day.AddDate(0, 0, 1), Source: source, Location: day.Location()}
	r := DailyReport{Report: Aggregate(events, f)}
	trend := f
	trend.Since = day.AddDate(0, 0, -6)
	r.Trend = Aggregate(events, trend).Days
	var speed, first []float64
	for _, e := range events {
		if !f.match(e) {
			continue
		}
		r.Calls = append(r.Calls, e)
		d := e.TTFT + e.Streaming
		if e.Tokens.Output >= 100 && d >= 300*time.Millisecond && e.Streaming > 0 {
			speed = append(speed, float64(e.Tokens.Output)/d.Seconds())
			first = append(first, e.TTFT.Seconds())
		}
	}
	slices.Sort(speed)
	slices.Sort(first)
	quantile := func(v []float64, p float64) float64 {
		if len(v) == 0 {
			return 0
		}
		x := float64(len(v)-1) * p
		n := int(x)
		if n == len(v)-1 {
			return v[n]
		}
		return v[n] + (v[n+1]-v[n])*(x-float64(n))
	}
	r.Timing = Timing{len(speed), quantile(speed, .5), quantile(speed, .25), quantile(speed, .75), quantile(first, .9), quantile(first, .5)}
	slices.SortFunc(r.Calls, func(a, b Event) int { return b.Time.Compare(a.Time) })
	return r
}
