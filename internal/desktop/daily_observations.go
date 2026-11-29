package desktop

import (
	"fmt"
	"strings"

	"carrel/internal/quota"
	"carrel/internal/usage"
)

type dailyObservedChange struct {
	Group string
	PID   uint32
	quota.Change
}

// Group once on the worker: no scanning or sorting quota history per UI frame.
// One selected process identity only, never a sum of unverified accounts.
func dailyLedgerChanges(h quota.History, display []quota.Snapshot, process int, days []usage.LedgerDay) map[string][]dailyObservedChange {
	out := map[string][]dailyObservedChange{}
	if len(display) == 0 || len(days) == 0 {
		return out
	}
	s := display[min(max(0, process), len(display)-1)]
	byDay := map[string]quota.History{}
	for _, o := range h.Observations {
		if o.Scope != s.Scope {
			continue
		}
		key := o.CachedAt.In(days[0].Date.Location()).Format("2006-01-02")
		v := byDay[key]
		v.Observations = append(v.Observations, o)
		byDay[key] = v
	}
	for _, day := range days {
		key := day.Date.Format("2006-01-02")
		history := byDay[key]
		for _, b := range s.Buckets {
			if b.Window != "weekly" {
				continue
			}
			change := history.DailyChange(s.Scope, b.ID, b.Window, day.Date)
			out[key] = append(out[key], dailyObservedChange{b.Group, s.PID, change})
		}
	}
	return out
}
func dailyObservedText(changes []dailyObservedChange) (string, string) {
	var values, tips []string
	for _, v := range changes {
		value := "—"
		if v.Samples > 0 {
			value = T("Baseline")
		}
		if v.Samples > 1 && !v.Baseline {
			value = fmt.Sprintf("−%.1f pp", v.Points)
			if v.Gaps {
				value += "*"
			}
		}
		values = append(values, v.Group+" "+value)
		tips = append(tips, fmt.Sprintf("%s · CLI %d · %s—%s", v.Group, v.PID, v.From.Local().Format("01-02 15:04"), v.Until.Local().Format("01-02 15:04")))
	}
	if len(values) == 0 {
		return "—", T("No observations")
	}
	return strings.Join(values, " / "), strings.Join(tips, "\n") + "\n" + T("Observed changes in this CLI process only")
}
