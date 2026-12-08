package desktop

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"carrel/internal/datadir"
	"carrel/internal/gitrepo"
	"carrel/internal/hc"
	"carrel/internal/i18n"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestDataDirectoryDialogDefaultsAndDefersMigration(t *testing.T) {
	ui.TakeTurn(t)
	i18n.Set("")
	t.Cleanup(func() { i18n.Set("zh") })
	a := testApp(t)
	dst, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.beginDataChange(dst)
	tt := newTester(t, a.view, 1440, 900)
	if a.dataDirectory.Mode != datadir.KeepWorktrees || !tt.HasText("Migrate settings and history; keep worktrees in place") || !tt.HasText("Also migrate Carrel worktrees") || !tt.HasText("Use an independent data space") {
		t.Fatal("migration choices")
	}
	click(t, tt, "Also migrate Carrel worktrees")
	if a.dataDirectory.Mode != datadir.MoveWorktrees {
		t.Fatal("radio did not select")
	}
	click(t, tt, "Cancel")
	a.beginDataChange(dst)
	publishFrame(tt)
	if a.dataDirectory.Mode != datadir.KeepWorktrees {
		t.Fatal("default not reset")
	}
	tt.Advance(time.Second)
	path := filepath.Join("..", "..", "artifacts", "data-directory-dialog.png")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, tt.Image())
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	click(t, tt, "Use after restart")
	waitUI(t, tt, func() bool { return !a.dataDirectory.Busy })
	if a.dataDirectory.Error != "" || a.dataDirectory.Pending == nil || a.store.Dir == dst {
		t.Fatal(a.dataDirectory)
	}
	location, err := datadir.Read(a.store.Dir)
	if err != nil || location.Pending == nil || location.Pending.Mode != datadir.KeepWorktrees {
		t.Fatal(location, err)
	}
	if _, err = os.Stat(filepath.Join(dst, "workspace.json")); !os.IsNotExist(err) {
		t.Fatal("copied data while app is running")
	}
	a.cancelDataChange()
	waitUI(t, tt, func() bool { return !a.dataDirectory.Busy })
	location, err = datadir.Read(a.store.Dir)
	if err != nil || location.Pending != nil {
		t.Fatal("cancel", err)
	}
}

func TestDataDirectoryMoveBlocksDirtyWorktreesAndNewTerminals(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	w := workspace.Worktree{Path: t.TempDir(), Managed: true}
	a.state.Worktrees = []workspace.Worktree{w}
	d := a.newDocument(workspace.File{Path: filepath.Join(w.Path, "a.txt"), Text: "old"})
	d.modified, d.checked = true, d.state.Buffer.Version()
	a.docs[d.Path] = d
	a.beginDataChange(t.TempDir())
	a.dataDirectory.Mode = datadir.MoveWorktrees
	a.scheduleDataChange()
	if a.dataDirectory.Error == "" || a.dataDirectory.Pending != nil {
		t.Fatal("dirty worktree allowed")
	}
	a.dataDirectory.Pending = &datadir.Change{Mode: datadir.MoveWorktrees}
	if !a.worktreeLaunchBlocked() {
		t.Fatal("new terminals allowed while relocation pending")
	}
	a.state.CoreKey = "stable-namespace"
	if a.coreLabels()[labelApp] != "stable-namespace" {
		t.Fatal("core identity changed with directory")
	}
}

func TestDataDirectoryCorePreflight(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("requires opt-in core status read")
	}
	before := hc.Session
	hc.Session = coreSession
	t.Cleanup(func() { hc.Session = before })
	a := testApp(t)
	a.state.Worktrees = []workspace.Worktree{{Path: t.TempDir(), Managed: true}}
	if err := a.store.Save(a.state); err != nil {
		t.Fatal(err)
	}
	if err := checkDataMoveTerminals(a.ctx, a.store.Dir); err != nil {
		t.Fatal(err)
	}
}

func TestDataDirectoryCoreListingUsesCLIFormat(t *testing.T) {
	ui.TakeTurn(t)
	root := t.TempDir()
	s := workspace.State{Worktrees: []workspace.Worktree{{Path: root, Managed: true}}}
	for _, status := range []any{"working", map[string]string{"state": "working"}} {
		b, err := json.Marshal(map[string]any{"terminals": []any{map[string]any{"cwd": root, "status": status, "state": "live"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err = checkDataMoveListing(s, b); err == nil {
			t.Fatal("in-use worktree was not blocked")
		}
		if err = checkDataMoveListing(workspace.State{}, b); err != nil {
			t.Fatal("unrelated terminal blocked migration", err)
		}
	}
	if err := checkDataMoveListing(s, []byte(`{"terminals":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := checkDataMoveListing(s, []byte(`{"error":"unavailable"}`)); err == nil {
		t.Fatal("accepted unknown CLI output")
	}
}

func TestWorktreeStorageLegacyRemovalAndPathGuard(t *testing.T) {
	ui.TakeTurn(t)
	a, p, tt := worktreeFixture(t)
	path := filepath.Join(legacyWorktreeParent(p.Root), workspace.ID())
	if _, err := gitrepo.AddWorktree(a.ctx, p.Root, path, "legacy", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	_, common, err := gitrepo.GitDirs(a.ctx, p.Root)
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.Worktree{ProjectID: p.ID, Source: p.Root, Path: path, Common: common, Managed: true}
	a.state.Worktrees = append(a.state.Worktrees, w)
	if err = checkManagedWorktree(w); err != nil {
		t.Fatal(err)
	}
	wrong := w
	wrong.Path = filepath.Join(t.TempDir(), workspace.ID())
	if checkManagedWorktree(wrong) == nil {
		t.Fatal("accepted outside allocation")
	}
	a.removeWorktree(w, nil)
	waitUI(t, tt, func() bool { return !a.worktrees.Busy && !a.worktrees.Loading })
	if a.worktrees.Error != "" {
		t.Fatal(a.worktrees.Error)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("legacy path not removed", err)
	}
	if _, err = prepareWorktreeParent(p.Root, p.Root); err == nil {
		t.Fatal("created checkout inside repository")
	}
}
