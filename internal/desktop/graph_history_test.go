package desktop

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestGraphWheelDistanceAndDirection(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "graph", Name: "Graph", Root: t.TempDir()}}
	a.state.ActiveProject = "graph"
	a.root = a.state.Projects[0].Root
	a.panel, a.showRight = panelGraph, true
	for i := range 500 {
		cm := gitrepo.Commit{Hash: fmt.Sprintf("%040d", i), Short: fmt.Sprintf("%07d", i), Subject: fmt.Sprintf("Commit %d", i), Author: "Author", Time: time.Now()}
		if i%7 == 0 {
			cm.Refs = "main"
		}
		a.graph = append(a.graph, gitrepo.GraphRow{Commit: cm, Width: 12})
	}
	tt := newTester(t, a.view, 1440, 900)
	tt.Advance(time.Second)
	wheel := func(point ui.Point, step float32, precise bool) {
		t.Helper()
		first, last := a.graphUI.list.Visible()
		if last-first > 30 {
			t.Fatal("graph lost virtualization", first, last)
		}
		index := (first + last) / 2
		label := Tf("Commit %s", a.graph[index].Commit.Subject)
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal("missing visible commit", index)
		}
		tt.Wheel(point, 0, step, precise, 0)
		// Terminal output and other background updates publish the model while
		// the 150 ms wheel animation is still moving. These must leave the
		// unchanged graph and its measured row heights alone.
		for range 12 {
			publishFrame(tt)
		}
		after, ok := tt.Find(label)
		if !ok || math.Abs(float64(after.Y-before.Y+step)) > .5 {
			t.Fatalf("wheel %v moved row %d from %v to %v (found=%v)", step, index, before.Y, after.Y, ok)
		}
	}
	for _, precise := range []bool{false, true} {
		for _, start := range []int{0, 200, 450} {
			a.graphUI.list.ScrollTo(start, style.Start)
			tt.Frame()
			bounds := a.graphUI.list.Bounds()
			point := bounds.Center()
			if precise {
				point.X = bounds.X + bounds.W - 3
			}
			tt.MoveTo(point)
			for turn := range 20 {
				step := float32(99) // Windows' default three lines per notch.
				if turn >= 10 {
					step = -step
				}
				wheel(point, step, precise)
			}
		}
	}
	// Reversing at the very bottom must leave it, then reach it again.
	a.graphUI.list.ScrollToEnd()
	tt.Frame()
	point := a.graphUI.list.Bounds().Center()
	tt.MoveTo(point)
	wheel(point, -99, false)
	if a.graphUI.list.AtEnd() {
		t.Fatal("wheel up remained at the bottom")
	}
	wheel(point, 99, false)
	if !a.graphUI.list.AtEnd() {
		t.Fatal("wheel down did not return to the bottom")
	}
}

func TestHistoryQuickActions(t *testing.T) {
	a, p, tt := worktreeFixture(t)
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := gitrepo.Run(a.ctx, dir, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return strings.TrimSpace(out)
	}
	commit := func(dir, name, msg string) {
		_ = os.WriteFile(filepath.Join(dir, name), []byte(msg), 0600)
		git(dir, "add", ".")
		git(dir, "commit", "-qm", msg)
	}
	// A remote, and another clone that moves it on.
	origin := filepath.Join(t.TempDir(), "origin.git")
	git(p.Root, "clone", "-q", "--bare", p.Root, origin)
	git(p.Root, "remote", "add", "origin", origin)
	git(p.Root, "fetch", "-q", "origin")
	git(p.Root, "branch", "-q", "-u", "origin/main")
	git(p.Root, "branch", "-q", "feat/side")
	other := filepath.Join(t.TempDir(), "other")
	git(filepath.Dir(other), "clone", "-q", origin, other)
	git(other, "config", "user.name", "someone")
	git(other, "config", "user.email", "someone@example.invalid")
	commit(other, "remote.txt", "Upstream change")
	git(other, "push", "-q", "origin", "main")

	a.panel, a.showRight = panelGraph, true
	a.graphStale = true
	publishFrame(tt)
	waitUI(t, tt, func() bool { return !a.loading && len(a.graph) > 0 })
	tt.Advance(time.Second)

	// The hash copies, without opening the commit.
	head := a.graph[0].Commit
	click(t, tt, T("Copy commit hash"))
	if tt.Clipboard() != head.Hash || a.commit != nil || !tt.HasText(T("Copied")) {
		t.Fatalf("hash not copied: %q, commit opened %v", tt.Clipboard(), a.commit != nil)
	}
	tt.Advance(2 * time.Second)
	if tt.HasText(T("Copied")) {
		t.Fatal("copied stays")
	}

	// Fetch finds the commit upstream; pull brings it.
	click(t, tt, T("Fetch"))
	waitUI(t, tt, func() bool { return a.graphUI.sync == "" && !a.loading })
	if _, behind, _ := branchSync(a.git.Branch); behind != 1 {
		t.Fatalf("not behind after fetch: %q", a.git.Branch)
	}
	click(t, tt, T("Pull"))
	waitUI(t, tt, func() bool { return a.graphUI.sync == "" && !a.loading })
	if got := git(p.Root, "log", "-1", "--format=%s"); got != "Upstream change" {
		t.Fatalf("not pulled: %q", got)
	}
	if _, behind, _ := branchSync(a.git.Branch); behind != 0 {
		t.Fatalf("still behind: %q", a.git.Branch)
	}

	// One branch's history, then all again.
	click(t, tt, T("Branch shown"))
	if err := chooseMenuItem(tt, "feat/side"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return !a.loading })
	publishFrame(tt)
	if a.graphUI.scope != "refs/heads/feat/side" || len(a.graph) != 1 || tt.HasText("Upstream change") {
		t.Fatalf("branch not shown alone: %q, %d commits", a.graphUI.scope, len(a.graph))
	}
	a.setGraphScope("")
	waitUI(t, tt, func() bool { return !a.loading })

	// The search finds commits by subject.
	click(t, tt, T("Search commits"))
	tt.Type("upstream")
	publishFrame(tt)
	if !tt.HasText("Upstream change") || tt.HasText("base") {
		t.Fatal("search did not filter")
	}

	// Going to the commit checked out ends the search and lights it.
	click(t, tt, T("Go to current commit"))
	publishFrame(tt)
	if a.graphUI.searching || a.graphUI.flash != git(p.Root, "rev-parse", "HEAD") {
		t.Fatal("did not go to the current commit")
	}
}
