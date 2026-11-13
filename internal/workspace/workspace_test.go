package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProjectDirectoriesAndReadBoundary(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "主目录")
	extra := filepath.Join(base, "shared")
	for _, p := range []string{root, extra} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	p, err := NormalizeProject(Project{Root: root, Extra: []string{extra, base, root, extra}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Extra) != 2 {
		t.Fatalf("deduplication: %v", p.Extra)
	}
	if _, err = Resolve(p, root, "../shared"); err == nil {
		t.Fatal("allowed traversal")
	}
	if _, err = Resolve(p, t.TempDir(), "."); err == nil {
		t.Fatal("allowed unknown root")
	}
	if err = os.WriteFile(filepath.Join(extra, "上下文.md"), []byte("你好"), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(root, relative string) (string, error) {
		full, err := Resolve(p, root, relative)
		if err != nil {
			return "", err
		}
		f, err := ReadFile(full)
		return f.Text, err
	}
	text, err := read(extra, "上下文.md")
	if err != nil || text != "你好" {
		t.Fatalf("read additional root: %q %v", text, err)
	}
	if err = os.Symlink(extra, filepath.Join(root, "outside")); err == nil {
		if _, err = read(root, "outside/上下文.md"); err == nil {
			t.Fatal("symlink escaped root")
		}
	}
	if err = os.WriteFile(filepath.Join(root, "binary"), []byte{0, 1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = read(root, "binary"); err == nil {
		t.Fatal("binary rendered as text")
	}
}

func TestPersistenceAndRecentSessions(t *testing.T) {
	dir := t.TempDir()
	store, state, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NormalizeProject(Project{Root: t.TempDir(), Name: "项目"})
	if err != nil {
		t.Fatal(err)
	}
	state.Projects = []Project{p}
	old := Session{ID: ID(), ProjectID: p.ID, Name: "旧会话", Updated: time.Now().Add(-time.Hour)}
	recent := Session{ID: ID(), ProjectID: p.ID, Name: "新会话", Updated: time.Now()}
	state.Sessions = []Session{old, recent}
	state.ActiveSession = recent.ID
	if state.ProjectSessions(p.ID)[0].ID != recent.ID {
		t.Fatal("not sorted by activity")
	}
	for i := 0; i < 2; i++ {
		if err = store.Save(state); err != nil {
			t.Fatal(err)
		}
	}
	if err = store.SaveHistory(recent.ID, []byte("\x1b[31mreal history")); err != nil {
		t.Fatal(err)
	}
	_, loaded, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ActiveSession != recent.ID || len(loaded.Projects) != 1 {
		t.Fatal("state not preserved")
	}
	history, err := store.History(recent.ID)
	if err != nil || string(history) != "\x1b[31mreal history" {
		t.Fatal("history not preserved", err)
	}
	if err = store.SaveHistory("../outside", nil); err == nil {
		t.Fatal("history traversal")
	}
}

// The corrupt file is never overwritten: it is kept, byte for byte, as a backup.
func TestCorruptWorkspaceIsSetAside(t *testing.T) {
	for _, data := range []string{"{not json", `{"version":9,"projects":[]}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "workspace.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		store, state, err := OpenStore(dir)
		if err != nil || store.Warning == "" || len(state.Projects) != 0 || state.Version != 1 {
			t.Fatalf("%q: err=%v warning=%q", data, err, store.Warning)
		}
		backups, _ := filepath.Glob(filepath.Join(dir, "workspace.json.*.bad"))
		if len(backups) != 1 {
			t.Fatalf("%q: backup missing", data)
		}
		if b, _ := os.ReadFile(backups[0]); string(b) != data {
			t.Fatalf("%q: backup changed", data)
		}
		if err = store.Save(state); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSweepRemovesOnlyStaleFiles(t *testing.T) {
	dir := t.TempDir()
	store, _, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	keep, gone, fresh := ID(), ID(), ID()
	old := time.Now().Add(-time.Hour)
	for _, id := range []string{keep, gone, fresh} {
		if err = store.SaveHistory(id, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Chtimes(filepath.Join(dir, "history", keep+".vt"), old, old)
	_ = os.Chtimes(filepath.Join(dir, "history", gone+".vt"), old, old)
	_ = os.MkdirAll(filepath.Join(dir, "runtime"), 0700)
	_ = os.WriteFile(filepath.Join(dir, "runtime", "x.json"), nil, 0600)
	tmp := filepath.Join(dir, ".carrel-123")
	_ = os.WriteFile(tmp, nil, 0600)
	_ = os.Chtimes(tmp, old, old)

	if err = store.Sweep(map[string]bool{keep: true}, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if !exists(filepath.Join(dir, "history", keep+".vt")) || !exists(filepath.Join(dir, "history", fresh+".vt")) {
		t.Fatal("kept or fresh snapshot removed")
	}
	if exists(filepath.Join(dir, "history", gone+".vt")) || exists(filepath.Join(dir, "runtime")) || exists(tmp) {
		t.Fatal("stale files left")
	}
	if err = store.DeleteHistory(keep); err != nil || exists(filepath.Join(dir, "history", keep+".vt")) {
		t.Fatal("delete failed", err)
	}
	if err = store.DeleteHistory(keep); err != nil {
		t.Fatal("deleting a missing snapshot is not an error", err)
	}
}

func TestAdoptMovesTheEarlierData(t *testing.T) {
	base := t.TempDir()
	from, dir := filepath.Join(base, "AgentDesk"), filepath.Join(base, "Carrel")
	write := func(path, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(path), 0700)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	write(filepath.Join(from, "workspace.json"), "old")
	write(filepath.Join(from, "history", "a.vt"), "a")
	write(filepath.Join(from, "window-state.json"), "old window")
	if moved, err := Adopt(dir, from); err != nil || !moved {
		t.Fatal(moved, err)
	}
	if read(filepath.Join(dir, "workspace.json")) != "old" || read(filepath.Join(dir, "history", "a.vt")) != "a" || exists(from) {
		t.Fatal("not moved whole")
	}
	if moved, _ := Adopt(dir, from); moved {
		t.Fatal("adopted twice")
	}

	// A launch while the earlier app still ran made a directory: the
	// earlier data replaces what it has.
	_ = os.RemoveAll(dir)
	write(filepath.Join(from, "workspace.json"), "old")
	write(filepath.Join(from, "history", "a.vt"), "a")
	write(filepath.Join(from, "window-state.json"), "old window")
	write(filepath.Join(dir, "workspace.json"), "empty")
	write(filepath.Join(dir, "window-state.json"), "new window")
	write(filepath.Join(dir, "history", "b.vt"), "b")
	if moved, err := Adopt(dir, from); err != nil || !moved {
		t.Fatal(moved, err)
	}
	if read(filepath.Join(dir, "workspace.json")) != "old" || read(filepath.Join(dir, "history", "a.vt")) != "a" || read(filepath.Join(dir, "window-state.json")) != "old window" || exists(from) {
		t.Fatal("not merged")
	}

	// The earlier app, started again, keeps what it then saves.
	write(filepath.Join(from, "workspace.json"), "later")
	if moved, _ := Adopt(dir, from); moved || read(filepath.Join(dir, "workspace.json")) != "old" {
		t.Fatal("adopted twice")
	}
}
