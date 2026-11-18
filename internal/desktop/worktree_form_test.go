package desktop

import (
	"slices"
	"testing"
	"time"

	"carrel/internal/gitrepo"
)

func TestWorktreeFormOffersBranchesNoCheckoutHas(t *testing.T) {
	f := worktreeForm{
		Local:  []string{"main", "feat/a", "feat/b"},
		Remote: []string{"origin/main"},
		Trees:  []gitrepo.Worktree{{Path: "/r", Branch: "main"}, {Path: "/w", Branch: "feat/b"}},
		Base:   "v1.0",
	}
	if free := f.freeBranches(); !slices.Equal(free, []string{"feat/a"}) {
		t.Fatalf("free: %v", free)
	}
	if points := f.startPoints(); !slices.Equal(points, []string{"v1.0", "HEAD", "main", "feat/a", "feat/b", "origin/main"}) {
		t.Fatalf("start points: %v", points)
	}
}

func TestCommitWhenIsExactPastTenMinutes(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-20 * time.Second), T("now")},
		{now.Add(-9 * time.Minute), Tf("%s ago", humanDuration(9*time.Minute))},
		{now.Add(-11 * time.Minute), "11-18 11:49"},
		{now.Add(-30 * 24 * time.Hour), "10-19 12:00"},
		{time.Date(2025, 3, 4, 8, 5, 0, 0, time.Local), "2025-03-04 08:05"},
		{now.Add(time.Hour), "11-18 13:00"}, // a clock ahead
	} {
		if got := commitWhen(c.at, now); got != c.want {
			t.Fatalf("%v: %q, want %q", c.at, got, c.want)
		}
	}
}

func TestBranchSync(t *testing.T) {
	for _, c := range []struct {
		line          string
		ahead, behind int
		upstream      bool
	}{
		{"main...origin/main [ahead 1, behind 2]", 1, 2, true},
		{"main...origin/main", 0, 0, true},
		{"feat/x", 0, 0, false},
		{"main...origin/main [behind 7]", 0, 7, true},
	} {
		if ahead, behind, up := branchSync(c.line); ahead != c.ahead || behind != c.behind || up != c.upstream {
			t.Fatalf("%q: %d %d %v", c.line, ahead, behind, up)
		}
	}
}
