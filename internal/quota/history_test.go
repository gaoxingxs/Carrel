package quota

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistorySegmentsIsolationAndPersistence(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	scope := strings.Repeat("a", 64)
	h := History{}
	add := func(minute int, remaining float64, reset time.Time, which string) {
		t.Helper()
		s := Snapshot{Scope: which, CachedAt: at.Add(time.Duration(minute) * time.Minute), ObservedAt: at.Add(time.Duration(minute) * time.Minute), Buckets: []Bucket{{ID: "g", Window: "5h", HasRemaining: true, Remaining: remaining, Reset: reset}}}
		if !h.Add(s) {
			t.Fatal("add rejected")
		}
	}
	reset := at.Add(5 * time.Hour)
	add(0, .8, reset, scope)
	if c := h.DailyChange(scope, "g", "5h", at); !c.Baseline || c.Points != 0 {
		t.Fatal(c)
	}
	add(1, .7, reset, scope)
	add(2, .75, reset, scope)
	add(3, .7, reset, scope)
	if c := h.DailyChange(scope, "g", "5h", at); mathAbs(c.Points-10) > .001 {
		t.Fatal(c)
	}
	// Early new-period snapshot, old period backtrack, then new again.
	add(4, 1, reset.Add(5*time.Hour), scope)
	add(5, .7, reset, scope)
	add(6, .9, reset.Add(5*time.Hour), scope)
	if c := h.DailyChange(scope, "g", "5h", at); mathAbs(c.Points-20) > .001 {
		t.Fatal(c)
	}
	add(30, .5, reset.Add(5*time.Hour), scope)
	if c := h.DailyChange(scope, "g", "5h", at); !c.Gaps || mathAbs(c.Points-20) > .001 {
		t.Fatal(c)
	}
	add(31, .1, reset, strings.Repeat("b", 64))
	if c := h.DailyChange(strings.Repeat("b", 64), "g", "5h", at); !c.Baseline {
		t.Fatal("process scopes merged")
	}
	path := filepath.Join(t.TempDir(), "quota.json")
	if err := h.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadHistory(path)
	if err != nil || len(loaded.Observations) != len(h.Observations) {
		t.Fatal(err)
	}
	if loaded.Add(loaded.Observations[len(loaded.Observations)-1]) {
		t.Fatal("unchanged cache added")
	}
	if saved := loaded.SnapshotsFor(nil, at); len(saved) != 2 {
		t.Fatal("stopped process history unavailable", saved)
	}
	if saved := loaded.SnapshotsFor(nil, at.AddDate(0, 0, 1)); len(saved) != 0 {
		t.Fatal("wrong history day", saved)
	}
}
func mathAbs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
