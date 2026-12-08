package desktop

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestSessionEndKeepsDraftWithoutPromptOrOverwrite(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("original\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := workspace.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := a.newDocument(f)
	a.docs[path] = d
	d.state.Buffer.Edit(editor.Edit{Text: "draft "})
	if err := os.WriteFile(path, []byte("changed elsewhere"), 0600); err != nil {
		t.Fatal(err)
	}
	// Normal quit remains cancelable and leaves the draft in memory.
	a.beforeQuit(&mygo.QuitEvent{})
	e := &mygo.CloseEvent{}
	a.beforeClose(e)
	if !e.DefaultPrevented() || !a.confirmOpen || a.sessionEnding {
		t.Fatal("ordinary close stopped asking")
	}
	tt := newTester(t, a.view, 1100, 720)
	click(t, tt, "取消")
	if a.confirmOpen || !d.dirty() {
		t.Fatal("cancel discarded the draft")
	}
	a.beforeQuit(&mygo.QuitEvent{SessionEnding: true})
	e = &mygo.CloseEvent{}
	a.beforeClose(e)
	if e.DefaultPrevented() || a.confirmOpen || !a.sessionEnding {
		t.Fatal("system session end tried to ask")
	}
	a.beforeQuit(&mygo.QuitEvent{SessionEnding: true})
	indexes, _ := filepath.Glob(filepath.Join(a.store.Dir, "recovery", "*", "index.json"))
	if len(indexes) != 1 {
		t.Fatalf("backup missing or duplicated: %v", indexes)
	}
	var files []struct{ Original, Backup string }
	b, err := os.ReadFile(indexes[0])
	if err != nil || json.Unmarshal(b, &files) != nil || len(files) != 1 || files[0].Original != path {
		t.Fatalf("backup index: %s %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(filepath.Dir(indexes[0]), files[0].Backup))
	if err != nil || string(b) != "draft original\r\n" {
		t.Fatalf("draft: %q %v", b, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "changed elsewhere" {
		t.Fatalf("external edits overwritten: %q", b)
	}
	// Pending autosaves cannot write a draft after session end starts.
	a.saveDocument(d, true)
	if d.saving {
		t.Fatal("save started while the session was ending")
	}
	a.noticeRecovery()
	waitFor(t, tt, func() bool { return strings.Contains(a.message, filepath.Join(a.store.Dir, "recovery")) })
}

func TestSessionEndWithNoDraftCreatesNoBackup(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.beforeQuit(&mygo.QuitEvent{SessionEnding: true})
	if dir, err := a.store.RecoveryDir(); err != nil || dir != "" {
		t.Fatal("empty recovery created", dir, err)
	}
}

type delayedTerminalConn struct{ done <-chan struct{} }

func (d delayedTerminalConn) Read([]byte) (int, error)    { <-d.done; return 0, io.EOF }
func (d delayedTerminalConn) Write(b []byte) (int, error) { return len(b), nil }
func (d delayedTerminalConn) Close() error                { return nil }

func TestShutdownDeadlineCoversAllTerminals(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	done := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(done) }) }
	defer release()
	for range 2 {
		term, err := terminal.New(terminal.Options{Conn: delayedTerminalConn{done: done}})
		if err != nil {
			t.Fatal(err)
		}
		if err := term.Close(); err != nil {
			t.Fatal(err)
		}
		a.ending = append(a.ending, term)
	}
	// A regression must fail rather than leave the suite hanging forever.
	timer := time.AfterFunc(5*time.Second, release)
	defer timer.Stop()
	started := time.Now()
	a.shutdown()
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("shutdown exceeded its shared deadline: %s", elapsed)
	}
}
