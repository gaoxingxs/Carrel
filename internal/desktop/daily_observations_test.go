package desktop

import (
	"carrel/internal/quota"
	"carrel/internal/usage"
	"strings"
	"testing"
	"time"
)

func TestDailyLedgerObservationsKeepProcessIsolation(t *testing.T) {
	taskEnglish(t)
	at := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	makeSnap := func(scope string, pid uint32, at time.Time, left float64) quota.Snapshot {
		return quota.Snapshot{Scope: scope, PID: pid, CachedAt: at, ObservedAt: at, Buckets: []quota.Bucket{{ID: "weekly", Group: "Gemini", Window: "weekly", HasRemaining: true, Remaining: left}}}
	}
	one := makeSnap(strings.Repeat("a", 64), 1, at, .8)
	two := makeSnap(strings.Repeat("a", 64), 1, at.Add(time.Minute), .7)
	other := makeSnap(strings.Repeat("b", 64), 2, at.Add(time.Minute), .1)
	h := quota.History{Observations: []quota.Snapshot{one, two, other}}
	days := []usage.LedgerDay{{Date: at}}
	got := dailyLedgerChanges(h, []quota.Snapshot{two, other}, 0, days)[at.Format("2006-01-02")]
	if len(got) != 1 || got[0].PID != 1 || got[0].Points < 9.99 || got[0].Points > 10.01 {
		t.Fatalf("%+v", got)
	}
	got = dailyLedgerChanges(h, []quota.Snapshot{two, other}, 1, days)[at.Format("2006-01-02")]
	if len(got) != 1 || got[0].PID != 2 || !got[0].Baseline {
		t.Fatalf("%+v", got)
	}
}
