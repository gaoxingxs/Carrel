package usage

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func TestReferencePricesDatesAliasesAndOverride(t *testing.T) {
	if ReferencePriceDate != "2026-11-22" {
		t.Fatal(ReferencePriceDate)
	}
	before := time.Date(2026, 12, 1, 7, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		model string
		at    time.Time
		input float64
	}{
		{"gemini-4-argon", before, 2}, {"gemini-4-argon", before.Add(time.Second), 4},
		{"gemini-3.8-flash", before, .75}, {"gemini-3-8-flash", before, .75},
		{"orchestrator-neon", before, 3}, {"orchestrator-argon", before, 2},
		{"orchestrator", before, 2}, {"gemini-flash-worker-agy", before, 1.5},
		{"gemini-4-hydrogen-tiered-high", before, 1.5}, {"claude-opus-5.5", before, 4},
		{"claude-opus-5", before, 5},
	} {
		r, ok := AntigravityRate(Event{Model: tc.model, Time: tc.at}, nil)
		if !ok || r.Input != tc.input {
			t.Fatalf("%s: %+v %v", tc.model, r, ok)
		}
	}
	for _, name := range []string{"unknown", "claude-opus-5-9", "gemini-3.1-pro", "claude-opus-55"} {
		if _, ok := AntigravityRate(Event{Model: name}, nil); ok {
			t.Fatalf("invented price for %s", name)
		}
	}
	raw := []Event{{Model: "gemini-4-argon", Time: before, Tokens: Tokens{Input: 1000000, CacheWrite: 2000000}}}
	priced := PriceAntigravity(raw, Prices{"gemini-4-argon": {Input: 7, CacheWrite: 9}})
	if priced[0].Cost != 25 || !priced[0].HasCost || raw[0].HasCost {
		t.Fatalf("override or copy: %+v", priced)
	}
}

func TestDashboardLedgerFiltersAndBoundedHistory(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.FixedZone("local", 8*3600))
	raw := []Event{
		{Key: "old", Time: now.AddDate(0, 0, -500), Model: "gemini-4-neon", Tokens: Tokens{Input: 100}, Sources: SourceCLI},
		{Key: "yesterday", Time: midnight(now).Add(-time.Second), Session: "a", Model: "gemini-4-neon", Tokens: Tokens{Input: 100}, Sources: SourceCLI},
		{Key: "today", Time: midnight(now), Session: "a", Model: "gemini-4-neon", Tokens: Tokens{Input: 100}, Sources: SourceCLI | SourceDesktop},
		{Key: "other", Time: now, Session: "b", Model: "unknown", Tokens: Tokens{Input: 200}, Sources: SourceDesktop},
	}
	d := BuildDashboard(raw, nil, DashboardOptions{Now: now, Days: 0})
	if len(d.Ledger) != 400 || len(d.Bars) != 58 || d.Period.Requests != 3 || d.Today.Total.Requests != 2 || d.Period.PricedTokens != 200 {
		t.Fatalf("ledger: %d %d %+v", len(d.Ledger), len(d.Bars), d.Period)
	}
	var cost float64
	for _, b := range d.Bars {
		cost += b.Total.Cost
	}
	if math.Abs(cost-d.Period.Cost) > 1e-12 {
		t.Fatal("weekly bins changed sum")
	}
	d = BuildDashboard(raw, nil, DashboardOptions{Now: now, Day: now, Days: 7, Source: SourceCLI, Model: "gemini-4-neon", Session: "a"})
	if len(d.Ledger) != 7 || d.Day.Total.Requests != 1 || len(d.DetailsSessions) != 1 || d.Period.Requests != 2 {
		t.Fatal("filters", d)
	}
	d = BuildDashboard(raw, nil, DashboardOptions{Now: now, Day: now.AddDate(0, 0, -1), Days: 30})
	if d.Day.Total.Requests != 1 || d.Day.Calls[0].Key != "yesterday" || len(d.Ledger) != 30 {
		t.Fatal("calendar day")
	}
}
func TestDashboardMissEstimatesKeepPrecedingContext(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	e := Event{Session: "s", Model: "claude-opus-5", Time: now.Add(-2 * time.Minute), Tokens: Tokens{Input: 100000}, Sources: SourceCLI, Key: "a"}
	b := e
	b.Key = "b"
	b.Time = now
	b.Tokens = Tokens{Input: 10000, CacheWrite: 50000, CacheRead: 10000}
	c := b
	c.Key = "c"
	c.Session = "other"
	d := BuildDashboard([]Event{e, b, c}, nil, DashboardOptions{Now: now, Days: 7, Misses: true, Source: SourceCLI})
	m := d.Misses["b"]
	if m.Tokens != 60000 || m.Reason != "pause" || !m.Priced || math.Abs(m.Cost-.345) > 1e-12 {
		t.Fatalf("miss %+v", m)
	}
	if d.Day.Total.Requests != 1 || d.MissCalls != 1 || d.Period.Requests != 3 || d.PeriodMissCalls != 1 {
		t.Fatal("miss filters/totals")
	}
}
func TestDashboardSpeedDailyMediansAndInsufficientSamples(t *testing.T) {
	now := time.Date(2026, 11, 27, 20, 0, 0, 0, time.UTC)
	var es []Event
	for days := 0; days < 4; days++ {
		n := 3
		if days == 2 {
			n = 30
		}
		if days == 3 {
			n = 2
		}
		for i := 0; i < n; i++ {
			es = append(es, Event{Key: fmt.Sprintf("%d-%d", days, i), Model: "gemini-4-neon", DisplayModel: "Neon thinking", Time: now.AddDate(0, 0, -days).Add(-time.Duration(i) * time.Second), Tokens: Tokens{Output: int64(100 * (days + 1))}, Streaming: time.Second, TTFT: time.Second, Sources: SourceCLI})
		}
	}
	es = append(es, Event{Model: "invalid", Time: now, Tokens: Tokens{Output: 99}, Streaming: time.Second, Sources: SourceCLI})
	d := BuildDashboard(es, nil, DashboardOptions{Now: now, Days: 7})
	if len(d.Speed) != 1 {
		t.Fatal("invalid samples", d.Speed)
	}
	s := d.Speed[0]
	if s.Model != "Neon thinking" || s.Today.Median != 50 || s.Week.Median != 125 || s.Month.Median != 100 || s.Week.Samples != 35 || s.Today.TTFTMedian != 1 {
		t.Fatalf("speed: %+v", s)
	}
	if len(s.Hours) != 24 || len(s.Days) != 30 || s.Days[26].Samples != 2 {
		t.Fatal("buckets")
	}
}

func BenchmarkBuildDashboard(b *testing.B) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	es := make([]Event, 10000)
	for i := range es {
		es[i] = Event{Key: fmt.Sprint(i), Session: fmt.Sprint(i % 100), Model: "gemini-4-neon", Time: now.Add(-time.Duration(i) * time.Minute), Tokens: Tokens{Input: 30000, Output: 400, CacheRead: 10000}, Streaming: 5 * time.Second, Sources: SourceCLI}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		BuildDashboard(es, nil, DashboardOptions{Now: now, Days: 30})
	}
}
