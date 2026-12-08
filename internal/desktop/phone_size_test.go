package desktop

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"carrel/internal/hc"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPhoneSizeRestoresLatestDesktop(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	c := newCoreConn(120, 30)
	term, err := terminal.New(terminal.Options{Conn: c, ResizeByConn: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	c.screen = term
	if err := c.Resize(120, 30); err != nil {
		t.Fatal(err)
	}
	first, second := &phoneSize{conn: c}, &phoneSize{conn: c}
	check := func(cols, rows int) {
		t.Helper()
		if x, y := term.Size(); x != cols || y != rows {
			t.Fatalf("grid %dx%d, want %dx%d", x, y, cols, rows)
		}
	}
	_ = first.Resize(44, 36)
	check(44, 36)
	tt := newTester(t, func() { terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill)) }, 1100, 700)
	publishFrame(tt)
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		changed := c.cols != 120
		c.mu.Unlock()
		if changed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("desktop did not report its new bounds")
		}
		time.Sleep(time.Millisecond)
	}
	check(44, 36) // native paint must not steal the phone's size
	_ = second.Resize(80, 16)
	check(80, 16)
	_ = first.Close() // late close of the replaced view
	check(80, 16)
	_ = c.Resize(140, 45)
	check(80, 16)
	_ = second.Close()
	check(140, 45)
	_ = second.Close()
	check(140, 45)
	if err := second.Resize(40, 20); err == nil {
		t.Fatal("closed lease resized the terminal")
	}
}

func TestPhoneSizeDesktopInput(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	c := newCoreConn(120, 30)
	term, err := terminal.New(terminal.Options{Conn: c, ResizeByConn: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	c.screen = term
	tt := newTester(t, func() {
		terminal.View(term).Style(style.Width(style.Fill), style.Height(style.Fill)).AutoFocus().ObserveInput(c.desktopInput)
	}, 1000, 600)
	publishFrame(tt)
	phone := &phoneSize{conn: c}
	check := func(phoneOwns bool) {
		t.Helper()
		c.mu.Lock()
		defer c.mu.Unlock()
		if (len(c.phoneSizes) > 0) != phoneOwns {
			t.Fatalf("phone owns size = %v, want %v", len(c.phoneSizes) > 0, phoneOwns)
		}
		cols, rows := c.cols, c.rows
		if phoneOwns {
			cols, rows = 44, 36
		}
		if x, y := term.Size(); x != cols || y != rows {
			t.Fatalf("grid = %dx%d, want %dx%d", x, y, cols, rows)
		}
	}
	_ = phone.Resize(44, 36)
	_, _ = c.Write([]byte("\x1b[1;1R")) // device reply, not desktop input
	check(true)
	tt.Compose("nihao", 5)
	check(true) // leave an in-progress composition alone
	tt.Type("你好")
	check(false)
	_ = phone.Resize(44, 36) // the next phone input can claim again
	check(true)
	tt.Compose("", 0)
	tt.Key(0, ui.KeyEscape)
	check(false)
	_ = phone.Close() // a stale phone close must not restore a phone grid
	check(false)
}

// A real ConPTY/core process sees the phone's size and returns to the
// desktop's size without restarting. This only starts an isolated shell.
func TestPhoneSizeCoreProcess(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires CARREL_TEST_HC=1 and native terminal library")
	}
	previous := hc.Session
	hc.Session = coreSession
	defer func() { hc.Session = previous }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := hc.Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	argv := []string{"/bin/sh"}
	if runtime.GOOS == "windows" {
		argv = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	}
	record, err := client.Run(ctx, hc.RunOptions{Argv: argv, Size: &hc.Size{Cols: 120, Rows: 30}, Labels: map[string]string{"carrel.test": "phone-size"}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = client.Kill(cleanup, record.Address)
		for cleanup.Err() == nil {
			if client.Remove(cleanup, record.Address) == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	c := newCoreConn(120, 30)
	term, err := terminal.New(terminal.Options{Conn: c, ResizeByConn: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	c.screen = term
	_ = c.Resize(120, 30)
	stream, err := client.AttachOrdered(ctx, record.Address, 120, 30, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.attach(stream)
	w, err := client.Watch(ctx, record.Address, 120, 30, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	sizes := make(chan hc.Size, 16)
	go func() {
		for {
			_, size, err := w.Next()
			if err != nil {
				return
			}
			if size != nil {
				select {
				case sizes <- *size:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	check := func(cols, rows int) {
		t.Helper()
		for {
			select {
			case s := <-sizes:
				if s.Cols == cols && s.Rows == rows {
					got, err := client.Get(ctx, record.Address)
					if err != nil || got.Cols != cols || got.Rows != rows {
						t.Fatalf("process size: %+v, %v", got, err)
					}
					for {
						if x, y := term.Size(); x == cols && y == rows {
							break
						}
						if ctx.Err() != nil {
							t.Fatalf("desktop never consumed core resize to %dx%d", cols, rows)
						}
						time.Sleep(time.Millisecond)
					}
					return
				}
			case <-ctx.Done():
				t.Fatalf("no %dx%d from core", cols, rows)
			}
		}
	}
	check(120, 30)
	lease := &phoneSize{conn: c}
	if err := lease.Resize(44, 36); err != nil {
		t.Fatal(err)
	}
	check(44, 36)
	if err := c.Resize(132, 40); err != nil {
		t.Fatal(err)
	}
	if err := lease.Resize(88, 16); err != nil {
		t.Fatal(err)
	}
	check(88, 16)
	c.desktopInput(ui.InputEvent{Kind: ui.InputText, Text: "desktop"})
	check(132, 40)
	if err := lease.Resize(88, 16); err != nil {
		t.Fatal(err)
	}
	check(88, 16)
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	check(132, 40)
}
