package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
)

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
