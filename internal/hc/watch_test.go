package hc

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

// TestWatchSeesOutputAndSizes: a watcher, as a phone is, gets the output and
// each size the terminal takes, and its typing and resizing change nothing.
// Against the real core in Carrel's own session: CARREL_TEST_HC=1.
func TestWatchSeesOutputAndSizes(t *testing.T) {
	if os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("set CARREL_TEST_HC=1")
	}
	defer func(s string) { Session = s }(Session)
	Session = "carrel"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	term, err := c.Run(ctx, RunOptions{Argv: shellArgv(), Labels: spike, Size: &Size{Cols: 100, Rows: 30}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Kill(ctx, term.Address)
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if c.Remove(ctx, term.Address) == nil {
				return
			}
		}
	}()
	desk, err := c.Attach(ctx, term.Address, 100, 30, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	go func() {
		p := make([]byte, 4096)
		for {
			if _, err := desk.Read(p); err != nil {
				return
			}
		}
	}()
	w, err := c.Watch(ctx, term.Address, 100, 30, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	type event struct {
		data []byte
		size *Size
	}
	events := make(chan event, 256)
	go func() {
		for {
			data, size, err := w.Next()
			if err != nil {
				close(events)
				return
			}
			events <- event{data, size}
		}
	}()
	var seen bytes.Buffer
	waitEvent := func(what string, ok func(event) bool) {
		t.Helper()
		timeout := time.After(15 * time.Second)
		for {
			select {
			case e, open := <-events:
				if !open {
					t.Fatalf("stream ended waiting for %s", what)
				}
				seen.Write(e.data)
				if ok(e) {
					return
				}
			case <-timeout:
				t.Fatalf("timed out waiting for %s; saw %q", what, seen.String())
			}
		}
	}
	time.Sleep(time.Second)
	_, _ = desk.Write([]byte("echo WATCH_$(1+1)\r"))
	waitEvent("the output", func(event) bool { return bytes.Contains(seen.Bytes(), []byte("WATCH_2")) })

	_ = desk.Resize(80, 24)
	waitEvent("the new size", func(e event) bool { return e.size != nil && e.size.Cols == 80 && e.size.Rows == 24 })

	_, _ = w.Write([]byte("echo FROM_WATCHER\r"))
	_ = w.Resize(40, 10)
	time.Sleep(time.Second)
	got, err := c.Get(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cols != 80 || got.Rows != 24 {
		t.Fatalf("the watcher resized the terminal: %dx%d", got.Cols, got.Rows)
	}
	if bytes.Contains(seen.Bytes(), []byte("FROM_WATCHER")) {
		t.Fatal("the watcher typed")
	}
}
