package agents

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchFindsFirstMessageWithWriterStillOpen(t *testing.T) {
	root := t.TempDir()
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	dir := filepath.Join(roots.Codex, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := New(roots, "")
	ctx, cancel := context.WithCancel(context.Background())
	updates := make(chan []Record, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, make(chan struct{}), func(items []Record) {
			select {
			case updates <- items:
			case <-ctx.Done():
			}
		})
	}()
	defer func() { cancel(); <-done }()
	wait := func() []Record {
		t.Helper()
		select {
		case items := <-updates:
			return items
		case <-time.After(5 * time.Second):
			t.Fatal("catalog did not update while writer stayed open")
		}
		return nil
	}
	wait()
	path := filepath.Join(dir, "rollout-first.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	wait() // The empty file's create event has been consumed.
	meta := codexMeta("first", root, "cli")
	if _, err := f.WriteString(meta[:20]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // An incomplete first line is retried too.
	if _, err := f.WriteString(meta[20:]); err != nil {
		t.Fatal(err)
	}
	for {
		items := wait()
		if len(items) == 1 && items[0].ID == "first" {
			break
		}
	}
	// Reading it never requires closing the provider's writer.
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
}

func TestUnfinishedMetadataRetryBudget(t *testing.T) {
	c := New(Roots{}, "")
	root := t.TempDir()
	for i := range 300 {
		path := filepath.Join(root, fmt.Sprintf("rollout-%03d.jsonl", i))
		writeFixture(t, path, "")
		c.read(path, "Codex")
	}
	if len(c.unfinished) != 256 || len(c.retryOrder) != 256 {
		t.Fatal("retry queue is not bounded")
	}
	c.BytesRead, c.Parsed = 0, 0
	for range 20 {
		if c.retryUnfinished() {
			t.Fatal("unchanged empty file emitted an update")
		}
	}
	if c.BytesRead != 0 || c.Parsed != 0 {
		t.Fatal("unchanged files were parsed again")
	}
	path := c.retryOrder[0]
	writeFixture(t, path, codexMeta("ready", root, "cli"))
	if !c.retryUnfinished() || c.cache[path].Record.ID != "ready" {
		t.Fatal("changed file not retried")
	}
	if _, ok := c.unfinished[path]; ok {
		t.Fatal("completed metadata still retried")
	}
}
