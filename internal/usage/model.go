// Package usage reads local provider transcripts. It stores counters and source
// identities only; prompts, replies, credentials and tool output are discarded.
package usage

import (
	"cmp"
	"slices"
	"time"
)

// Tokens are disjoint buckets. Reasoning is a subset of Output, not an extra
// bucket. Providers with inclusive input counters are normalized by the parser.
type Tokens struct {
	Input, Output, CacheRead, CacheWrite, Reasoning int64
}

func (t Tokens) Total() int64  { return t.Input + t.Output + t.CacheRead + t.CacheWrite }
func (t Tokens) Prompt() int64 { return t.Input + t.CacheRead + t.CacheWrite }
func (t Tokens) Add(v Tokens) Tokens {
	return Tokens{t.Input + v.Input, t.Output + v.Output, t.CacheRead + v.CacheRead, t.CacheWrite + v.CacheWrite, t.Reasoning + v.Reasoning}
}
func (t Tokens) Sub(v Tokens) Tokens {
	return Tokens{max(0, t.Input-v.Input), max(0, t.Output-v.Output), max(0, t.CacheRead-v.CacheRead), max(0, t.CacheWrite-v.CacheWrite), max(0, t.Reasoning-v.Reasoning)}
}

type Event struct {
	Key, Agent, Session, Cwd, Model string
	Time                            time.Time
	Tokens                          Tokens
	// Cost is a CLI-reported USD amount, not proof of an account charge.
	Cost    float64
	HasCost bool
}

type Diagnostic struct{ Path, Message string }
type ScanStats struct {
	Files, Changed int
	Bytes          int64
	Elapsed        time.Duration
}
type Snapshot struct {
	Events      []Event
	Sources     []SourceStatus
	Diagnostics []Diagnostic
	Stats       ScanStats
	Updated     time.Time
}

type SourceStatus struct {
	Agent, Path     string
	Files, Requests int
}

type Filter struct {
	Since, Until time.Time // inclusive start, exclusive end
	Agent, Model string
	Location     *time.Location
	// MatchProject is supplied by the caller from an immutable project snapshot.
	MatchProject func(string) bool
}

type Group struct {
	Key, Agent, Model, Cwd string
	Tokens                 Tokens
	Requests               int
	Cost                   float64
	PricedTokens           int64
}
type Day struct {
	Date     time.Time
	Tokens   Tokens
	Requests int
}
type Report struct {
	Total                         Group
	Sessions                      int
	Days                          []Day
	Models, Agents, Conversations []Group
	// Hours is the tokens of each hour of the week, local: Sunday first.
	Hours [7][24]int64
}

func (g *Group) add(e Event) {
	g.Tokens = g.Tokens.Add(e.Tokens)
	g.Requests++
	if e.HasCost {
		g.Cost += e.Cost
		g.PricedTokens += e.Tokens.Total()
	}
}

// match: the event counts under the filter.
func (f Filter) match(e Event) bool {
	return e.Tokens.Total() != 0 && (f.Since.IsZero() || !e.Time.Before(f.Since)) && (f.Until.IsZero() || e.Time.Before(f.Until)) &&
		(f.Agent == "" || e.Agent == f.Agent) && (f.Model == "" || e.Model == f.Model) && (f.MatchProject == nil || f.MatchProject(e.Cwd))
}

// Total sums the events under the filter, as Aggregate's Total without
// its groups: to compare one period with the one before it.
func Total(events []Event, f Filter) Group {
	var g Group
	for _, e := range events {
		if f.match(e) {
			g.add(e)
		}
	}
	return g
}

// Aggregate is run off the UI thread. Zero-token entries are excluded: many
// providers use all-zero counters for cancelled or unavailable usage.
func Aggregate(events []Event, f Filter) Report {
	loc := f.Location
	if loc == nil {
		loc = time.Local
	}
	r := Report{}
	models, agents, sessions := map[string]*Group{}, map[string]*Group{}, map[string]*Group{}
	days := map[string]*Day{}
	add := func(m map[string]*Group, key string, e Event) {
		g := m[key]
		if g == nil {
			g = &Group{Key: key, Agent: e.Agent, Model: e.Model, Cwd: e.Cwd}
			m[key] = g
		}
		g.add(e)
	}
	for _, e := range events {
		if !f.match(e) {
			continue
		}
		r.Total.add(e)
		add(models, e.Model, e)
		add(agents, e.Agent, e)
		add(sessions, e.Agent+"\x00"+e.Session, e)
		at := e.Time.In(loc)
		key := at.Format("2006-01-02")
		d := days[key]
		if d == nil {
			d = &Day{Date: time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)}
			days[key] = d
		}
		d.Tokens = d.Tokens.Add(e.Tokens)
		d.Requests++
		r.Hours[at.Weekday()][at.Hour()] += e.Tokens.Total()
	}
	groups := func(m map[string]*Group) []Group {
		v := make([]Group, 0, len(m))
		for _, g := range m {
			v = append(v, *g)
		}
		slices.SortFunc(v, func(a, b Group) int {
			return cmp.Or(cmp.Compare(b.Tokens.Total(), a.Tokens.Total()), cmp.Compare(a.Key, b.Key))
		})
		return v
	}
	r.Models = groups(models)
	r.Agents = groups(agents)
	r.Conversations = groups(sessions)
	r.Sessions = len(sessions)
	if !f.Since.IsZero() && !f.Until.IsZero() {
		at := f.Since.In(loc)
		at = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
		for ; at.Before(f.Until) && len(r.Days) < 366; at = at.AddDate(0, 0, 1) {
			if d := days[at.Format("2006-01-02")]; d != nil {
				r.Days = append(r.Days, *d)
			} else {
				r.Days = append(r.Days, Day{Date: at})
			}
		}
	} else {
		for _, d := range days {
			r.Days = append(r.Days, *d)
		}
		slices.SortFunc(r.Days, func(a, b Day) int { return a.Date.Compare(b.Date) })
	}
	return r
}
