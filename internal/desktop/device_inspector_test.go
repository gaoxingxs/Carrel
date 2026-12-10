package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"carrel/internal/gitrepo"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestResolveSafeCheckoutPathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "src")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	got, norm, err := resolveSafeCheckoutPath(root, "src/main.go")
	if err != nil || norm != "src/main.go" || !strings.HasSuffix(got, filepath.Join("src", "main.go")) {
		t.Fatalf("valid path failed: got=%q norm=%q err=%v", got, norm, err)
	}
	for _, bad := range []string{"../secret", "src/../../outside", "/etc/passwd", `C:\Windows\System32`, "bad\x00path"} {
		if _, _, err := resolveSafeCheckoutPath(root, bad); err == nil {
			t.Fatalf("accepted unsafe path %q", bad)
		}
	}
}

func TestPhoneHostFilesAndGitEndToEnd(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	if _, err := gitrepo.Run(ctx, repo, "init"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitrepo.Run(ctx, repo, "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitrepo.Run(ctx, repo, "config", "user.name", "Test User"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("line1\nline2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0, 1, 2, 3}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitrepo.Run(ctx, repo, "add", "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitrepo.Run(ctx, repo, "commit", "-m", "Initial commit"); err != nil {
		t.Fatal(err)
	}
	// Modify tracked file to produce a working-tree diff.
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("line1\nline2-edited\n"), 0644); err != nil {
		t.Fatal(err)
	}

	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "p1", Name: "Repo", Root: repo}}
	// Use a small goroutine-safe mock for onMain by driving via ui.NewTester.
	ui.TakeTurn(t)
	tt := newTester(t, a.view, 900, 650)
	h := phoneHost{a}

	runBG := func(fn func()) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			fn()
		}()
		waitUI(t, tt, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
	}

	var entries []remote.FileEntry
	var listErr error
	runBG(func() { entries, listErr = h.ListFiles(ctx, "p1", workspace.CheckoutKey("p1", ""), "") })
	if listErr != nil || len(entries) < 2 {
		t.Fatalf("ListFiles = %+v, %v", entries, listErr)
	}

	var fc remote.FileContent
	var readErr error
	runBG(func() { fc, readErr = h.ReadFile(ctx, "p1", workspace.CheckoutKey("p1", ""), "hello.txt", 1024) })
	if readErr != nil || !strings.Contains(fc.Content, "line2-edited") || fc.Binary {
		t.Fatalf("ReadFile(text) = %+v, %v", fc, readErr)
	}
	runBG(func() { fc, readErr = h.ReadFile(ctx, "p1", workspace.CheckoutKey("p1", ""), "bin.dat", 1024) })
	if readErr != nil || !fc.Binary {
		t.Fatalf("ReadFile(bin) = %+v, %v", fc, readErr)
	}

	var st remote.GitStatus
	var stErr error
	runBG(func() { st, stErr = h.GitStatus(ctx, "p1", workspace.CheckoutKey("p1", "")) })
	if stErr != nil || len(st.Changes) == 0 {
		t.Fatalf("GitStatus = %+v, %v", st, stErr)
	}

	var diff string
	var diffErr error
	runBG(func() { diff, _, diffErr = h.GitDiff(ctx, "p1", workspace.CheckoutKey("p1", ""), "hello.txt", false) })
	if diffErr != nil || !strings.Contains(diff, "+line2-edited") {
		t.Fatalf("GitDiff = %q, %v", diff, diffErr)
	}

	var commits []remote.GitCommit
	var gErr error
	runBG(func() { commits, gErr = h.GitGraph(ctx, "p1", workspace.CheckoutKey("p1", ""), 10) })
	if gErr != nil || len(commits) != 1 || commits[0].Subject != "Initial commit" {
		t.Fatalf("GitGraph = %+v, %v", commits, gErr)
	}

	var detail remote.GitCommitDetail
	var cErr error
	runBG(func() { detail, cErr = h.GitCommit(ctx, "p1", workspace.CheckoutKey("p1", ""), commits[0].Hash) })
	if cErr != nil || !strings.Contains(detail.Message, "Initial commit") || len(detail.Files) != 1 {
		t.Fatalf("GitCommit = %+v, %v", detail, cErr)
	}
	// Reject option-injection hash.
	runBG(func() { _, cErr = h.GitCommit(ctx, "p1", workspace.CheckoutKey("p1", ""), "--help") })
	if cErr == nil {
		t.Fatal("accepted invalid git hash")
	}
}

type inspectorTestHost struct {
	*deviceTestHost
}

func (h *inspectorTestHost) ListFiles(_ context.Context, _, _, relPath string) ([]remote.FileEntry, error) {
	if relPath == "sub" {
		return []remote.FileEntry{{Name: "nested.go", Path: "sub/nested.go", Size: 20}}, nil
	}
	return []remote.FileEntry{
		{Name: "sub", Path: "sub", Dir: true},
		{Name: "README.md", Path: "README.md", Size: 12},
	}, nil
}

func (h *inspectorTestHost) ReadFile(_ context.Context, _, _, relPath string, _ int) (remote.FileContent, error) {
	return remote.FileContent{Path: relPath, Content: "REMOTE_FILE_CONTENT:" + relPath, Size: 32}, nil
}

func (h *inspectorTestHost) GitStatus(_ context.Context, _, _ string) (remote.GitStatus, error) {
	return remote.GitStatus{
		Branch:  "main",
		Changes: []remote.GitChange{{Path: "README.md", Index: " ", Worktree: "M"}},
	}, nil
}

func (h *inspectorTestHost) GitDiff(_ context.Context, _, _, relPath string, _ bool) (string, bool, error) {
	return "@@ -1 +1 @@\n-old\n+REMOTE_DIFF:" + relPath, false, nil
}

func (h *inspectorTestHost) GitGraph(_ context.Context, _, _ string, _ int) ([]remote.GitCommit, error) {
	return []remote.GitCommit{{Hash: "abcdef123456", Short: "abcdef1", Subject: "Remote commit", Author: "Dev"}}, nil
}

func (h *inspectorTestHost) GitCommit(_ context.Context, _, _, hash string) (remote.GitCommitDetail, error) {
	return remote.GitCommitDetail{
		Hash:    hash,
		Message: "Remote commit full message",
		Files:   []remote.GitChange{{Path: "README.md", Index: "M"}},
		Diff:    "+commit-diff",
	}, nil
}

func TestDeviceInspectorUIAndUnsupportedFallback(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1200, 760)

	// 1. Host with files/1 and git/1 capabilities.
	s1, base1 := testDeviceServer(t, "Rich", 1)
	s1.SetHost(&inspectorTestHost{deviceTestHost: base1})
	pairDeviceUI(t, a, tt, s1)
	v := a.deviceView()

	click(t, tt, T("Remote inspector"))
	waitUI(t, tt, func() bool { return v.inspector.open && len(v.inspector.entries) == 2 })
	if !tt.HasText("README.md") {
		t.Fatal("remote file list not rendered")
	}
	click(t, tt, "README.md")
	waitUI(t, tt, func() bool { return v.inspector.fileContent != nil })
	if !tt.HasText("REMOTE_FILE_CONTENT:README.md") {
		t.Fatal("remote file preview not rendered")
	}

	click(t, tt, T("Changes"))
	waitUI(t, tt, func() bool { return len(v.inspector.status.Changes) == 1 })
	click(t, tt, "README.md")
	waitUI(t, tt, func() bool { return strings.Contains(v.inspector.diffText, "REMOTE_DIFF:README.md") })
	if !tt.HasText("+REMOTE_DIFF:README.md") {
		t.Fatal("remote git diff not rendered")
	}

	click(t, tt, T("Graph"))
	waitUI(t, tt, func() bool { return len(v.inspector.commits) == 1 })
	click(t, tt, "Remote commit")
	waitUI(t, tt, func() bool { return v.inspector.commitDetail != nil })
	if !tt.HasText("Remote commit full message") {
		t.Fatal("remote commit detail not rendered")
	}

	// 2. Older host without files/1 or git/1 degrades gracefully.
	s2, _ := testDeviceServer(t, "OldHost", 1)
	pairDeviceUI(t, a, tt, s2)
	click(t, tt, T("Remote inspector"))
	publishFrame(tt)
	if !tt.HasText(T("This device does not support remote file inspection")) {
		t.Fatal("missing graceful fallback for unsupported files/1 host")
	}
}
