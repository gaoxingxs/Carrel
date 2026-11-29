package quota

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const maxObservations = 12000
const historyVersion = 1

type History struct {
	Version      int
	Observations []Snapshot
}
type Change struct {
	Points         float64
	Samples        int
	Gaps, Baseline bool
	From, Until    time.Time
}

// SnapshotsFor exposes saved observations without merging process identities.
func (h History) SnapshotsFor(current []Snapshot, day time.Time) []Snapshot {
	out := slices.Clone(current)
	seen := map[string]bool{}
	for _, s := range out {
		seen[s.Scope] = true
	}
	latest := map[string]Snapshot{}
	date := day.Format("2006-01-02")
	for _, s := range h.Observations {
		if seen[s.Scope] || s.CachedAt.In(day.Location()).Format("2006-01-02") != date {
			continue
		}
		if previous, ok := latest[s.Scope]; !ok || s.CachedAt.After(previous.CachedAt) {
			latest[s.Scope] = s
		}
	}
	var saved []Snapshot
	for _, s := range latest {
		saved = append(saved, s)
	}
	slices.SortFunc(saved, func(a, b Snapshot) int { return b.CachedAt.Compare(a.CachedAt) })
	for _, s := range saved {
		if len(out) >= 16 {
			break
		}
		out = append(out, s)
	}
	return out
}

func ReadHistory(path string) (History, error) {
	h := History{Version: historyVersion}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	defer f.Close()
	err = json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&h)
	if err != nil || h.Version != historyVersion || len(h.Observations) > maxObservations {
		return History{Version: historyVersion}, errors.New("invalid quota observation history")
	}
	for _, s := range h.Observations {
		if !validObservation(s) {
			return History{Version: historyVersion}, errors.New("invalid quota observation history")
		}
	}
	return h, nil
}
func validObservation(s Snapshot) bool {
	if len(s.Scope) != 64 || s.CachedAt.IsZero() || s.ObservedAt.IsZero() || len(s.Buckets) > 64 {
		return false
	}
	for _, b := range s.Buckets {
		if len(b.ID) > 512 || len(b.Name) > 512 || len(b.Group) > 512 || b.Window != "5h" && b.Window != "weekly" || math.IsNaN(b.Remaining) || math.IsInf(b.Remaining, 0) || b.Remaining < 0 || b.Remaining > 1 {
			return false
		}
	}
	return true
}
func (h *History) Add(s Snapshot) bool {
	if !validObservation(s) {
		return false
	}
	for i := len(h.Observations) - 1; i >= 0; i-- {
		old := h.Observations[i]
		if old.Scope == s.Scope {
			if !s.CachedAt.After(old.CachedAt) {
				return false
			}
			break
		}
	}
	h.Version = historyVersion
	h.Observations = append(h.Observations, s)
	cutoff := s.ObservedAt.AddDate(0, 0, -90)
	h.Observations = slices.DeleteFunc(h.Observations, func(v Snapshot) bool { return v.ObservedAt.Before(cutoff) })
	if len(h.Observations) > maxObservations {
		h.Observations = slices.Clone(h.Observations[len(h.Observations)-maxObservations:])
	}
	return true
}
func (h History) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "quota-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(h)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// DailyChange measures net movement in observed reset segments. It does not
// estimate unobserved consumption or combine unverified process identities.
// Samples are dated by cache time, not by the time stale memory was read.
func (h History) DailyChange(scope, id, window string, day time.Time) Change {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	end := start.AddDate(0, 0, 1)
	type segment struct {
		reset       time.Time
		first, last float64
		count       int
	}
	var segments []segment
	segmentStart := 0
	var out Change
	var last time.Time
	observations := slices.Clone(h.Observations)
	slices.SortFunc(observations, func(a, b Snapshot) int { return a.CachedAt.Compare(b.CachedAt) })
	for _, s := range observations {
		if s.Scope != scope || s.CachedAt.Before(start) || !s.CachedAt.Before(end) {
			continue
		}
		for _, b := range s.Buckets {
			if b.ID != id || b.Window != window || !b.HasRemaining || b.Disabled {
				continue
			}
			if out.From.IsZero() {
				out.From = s.CachedAt
			}
			out.Until = s.CachedAt
			out.Samples++
			gap := !last.IsZero() && s.CachedAt.Sub(last) > 10*time.Minute
			if gap {
				out.Gaps = true
				segmentStart = len(segments)
			}
			last = s.CachedAt
			idx := -1
			if !gap {
				for i := len(segments) - 1; i >= segmentStart; i-- {
					v := segments[i]
					d := b.Reset.Sub(v.reset)
					if b.Reset.IsZero() == v.reset.IsZero() && d > -time.Hour && d < time.Hour {
						idx = i
						break
					}
				}
			}
			if idx < 0 {
				segments = append(segments, segment{b.Reset, b.Remaining, b.Remaining, 1})
			} else {
				segments[idx].last = b.Remaining
				segments[idx].count++
			}
		}
	}
	out.Baseline = true
	for _, s := range segments {
		if s.count > 1 {
			out.Baseline = false
			out.Points += max(0, s.first-s.last) * 100
		}
	}
	return out
}
