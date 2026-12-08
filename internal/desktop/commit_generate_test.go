package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/gitrepo"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// Generation snapshots and verifies with several Git subprocesses. Allow for
// Windows process startup under load, beyond the generic UI helper's 8 seconds.
func waitCommitUI(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !done() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !done() {
		t.Fatal("commit generation did not finish")
	}
}

func clickCommitGenerate(t *testing.T, tt *ui.Tester) {
	t.Helper()
	// The repository watcher may still be refreshing after the dialog opens.
	// A click on the disabled control is ignored; wait for actual UI readiness.
	waitCommitUI(t, tt, func() bool {
		button, ok := tt.AccessNamed(T("Generate commit message"))
		return ok && !button.Disabled
	})
	click(t, tt, T("Generate commit message"))
}

func TestCommitGenerationUI(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	a.panel = panelChanges
	a.state.LastAgent = "Codex"
	a.agentsFound = map[string]bool{"Codex": true, "Pi": true}
	if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("STAGED_GENERATION\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := gitrepo.Stage(a.ctx, p.Root, "a.txt"); err != nil {
		t.Fatal(err)
	}
	a.loadGit()
	waitCommitUI(t, tt, func() bool { return !a.loading })
	click(t, tt, T("Commit…"))
	click(t, tt, T("Commit message agent"))
	if err := chooseMenuItem(tt, "Pi"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second) // let the menu finish its exit transition
	if a.state.CommitMessageAgent != "Pi" {
		t.Fatalf("choice not saved: %q", a.state.CommitMessageAgent)
	}
	if a.currentCommitDraft().Generating {
		t.Fatal("choosing an agent started generation")
	}
	started := make(chan string, 1)
	release := make(chan struct{})
	a.commitGenerator = func(ctx context.Context, name string, command []string, prompt string) (string, error) {
		started <- name + "\n" + prompt
		select {
		case <-release:
			return "feat: generated message", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	// Simulate a background watcher refresh overlapping the click: generation
	// reads its own index snapshot and must not be blocked by read-only loading.
	a.loading = true
	clickCommitGenerate(t, tt)
	d := a.currentCommitDraft()
	if !d.Generating {
		t.Fatalf("Generate did not start: %+v", d)
	}
	a.loading = false
	waitCommitUI(t, tt, func() bool { return len(started) > 0 })
	input := <-started
	if !strings.HasPrefix(input, "Pi\n") || !strings.Contains(input, "STAGED_GENERATION") {
		t.Fatal(input)
	}
	if !d.Generating || d.Message != "" {
		t.Fatal("bad in-progress state", d)
	}
	close(release)
	waitCommitUI(t, tt, func() bool { return !d.Generating })
	if d.Message != "feat: generated message" || d.Error != "" {
		t.Fatalf("result not applied: %+v", d)
	}
	if out, err := gitrepo.Run(a.ctx, p.Root, "log", "-1", "--format=%s"); err != nil || strings.TrimSpace(out) != "base" {
		t.Fatal("generation committed", out, err)
	}
	typeField(t, tt, T("Commit message"), " edited")
	if !strings.Contains(d.Message, "edited") {
		t.Fatal("generated message not editable")
	}
	// Shutdown flushes the actual background state saver before reopening.
	a.shutdown()
	_, state, err := workspace.OpenStore(a.store.Dir)
	if err != nil || state.CommitMessageAgent != "Pi" {
		t.Fatal("selection did not survive reopen", state.CommitMessageAgent, err)
	}
}

func TestCommitGenerationDoesNotOverwriteChanges(t *testing.T) {
	ui.TakeTurn(t)
	for _, mode := range []string{"draft", "index", "head", "cancel", "repository", "error"} {
		t.Run(mode, func(t *testing.T) {
			a, p, tt := worktreeFixture(t)
			a.panel = panelChanges
			if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("staged\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := gitrepo.Stage(a.ctx, p.Root, "a.txt"); err != nil {
				t.Fatal(err)
			}
			a.loadGit()
			waitCommitUI(t, tt, func() bool { return !a.loading })
			click(t, tt, T("Commit…"))
			d := a.currentCommitDraft()
			d.Message = "manual draft"
			started := make(chan struct{}, 1)
			release := make(chan struct{})
			a.commitGenerator = func(ctx context.Context, name string, command []string, prompt string) (string, error) {
				started <- struct{}{}
				<-release // deliberately ignores cancellation to test stale callbacks
				if mode == "error" {
					return "", context.DeadlineExceeded
				}
				return "generated", nil
			}
			clickCommitGenerate(t, tt)
			waitCommitUI(t, tt, func() bool { return len(started) > 0 })
			<-started
			switch mode {
			case "draft":
				typeField(t, tt, T("Commit message"), " edited")
				if d.Revision == 0 {
					t.Fatal("editing not observed")
				}
				d.Message = "manual draft" // edit and revert must still protect the draft
			case "index":
				if err := os.WriteFile(filepath.Join(p.Root, "a.txt"), []byte("new stage\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := gitrepo.Stage(a.ctx, p.Root, "a.txt"); err != nil {
					t.Fatal(err)
				}
			case "head":
				if _, err := gitrepo.Run(a.ctx, p.Root, "switch", "-c", "another"); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				click(t, tt, T("Cancel"))
			case "repository":
				next := workspace.Project{ID: workspace.ID(), Name: "Another project", Root: t.TempDir()}
				a.state.Projects = append(a.state.Projects, next)
				a.selectProject(next.ID)
			}
			close(release)
			if mode == "cancel" {
				// Ensure the worker has had a chance to post its obsolete result.
				until := time.Now().Add(300 * time.Millisecond)
				for time.Now().Before(until) {
					publishFrame(tt)
					time.Sleep(10 * time.Millisecond)
				}
			} else {
				waitCommitUI(t, tt, func() bool { return !d.Generating })
			}
			if mode == "repository" {
				if a.currentCommitDraft().Message != "" || d.Message != "generated" {
					t.Fatalf("cross-repository draft leak: current=%+v original=%+v root=%q top=%q", a.currentCommitDraft(), d, a.root, a.gitTop)
				}
			} else if d.Message != "manual draft" || (mode != "cancel" && d.Error == "") {
				t.Fatalf("draft overwritten or error lost: %+v", d)
			}
		})
	}
}
