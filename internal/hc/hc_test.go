package hc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/agentproc"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// These run against the user's real core and need the terminal library:
// CARREL_TEST_HC=1 MYGO_GHOSTTY_VT=…/ghostty-vt.dll. Every terminal they
// start carries the spike label and is killed and removed afterwards.
var spike = map[string]string{"carrel.spike": "1"}

func connect(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("CARREL_TEST_HC") != "1" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("set CARREL_TEST_HC=1 and MYGO_GHOSTTY_VT")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		items, _ := c.List(ctx, spike, true)
		for _, item := range items {
			if item.State == "live" {
				_ = c.Kill(ctx, item.Address)
			}
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			items, _ = c.List(ctx, spike, true)
			left := 0
			for _, item := range items {
				if item.State != "live" {
					_ = c.Remove(ctx, item.Address)
				} else {
					left++
				}
			}
			if left == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		_ = c.Close()
	})
	return c
}

func shellArgv() []string {
	if runtime.GOOS == "windows" {
		return []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	}
	return []string{"/bin/sh"}
}

func waitFor(t *testing.T, what string, timeout time.Duration, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(15 * time.Millisecond)
		if tt != nil {
			tt.Frame()
		}
	}
}

func view(term *terminal.Terminal) func() {
	return func() {
		terminal.View(term).Key("term").Style(style.Width(style.Fill), style.Height(style.Fill)).AutoFocus()
	}
}

func TestCoreTerminalInNativeView(t *testing.T) {
	ui.TakeTurn(t)
	dir := filepath.Join(t.TempDir(), "中文目录") // before connect: removed after the terminals end
	c := connect(t)
	ctx := context.Background()
	t.Logf("herdr-core %s, generation %d, features %v", c.Hello.Version, c.Hello.Generation, c.Hello.Features)

	var mu sync.Mutex
	var foreground []string
	subCtx, stop := context.WithCancel(ctx)
	defer stop()
	if err := c.Subscribe(subCtx, spike, func(e Event) {
		if e.Params.Type == "foreground" {
			var f *Foreground
			_ = json.Unmarshal(e.Params.Data, &f)
			mu.Lock()
			if f != nil {
				foreground = append(foreground, strings.ToLower(f.Name)+" @ "+f.Cwd)
			}
			mu.Unlock()
		}
	}); err != nil {
		t.Fatal(err)
	}

	_ = os.Mkdir(dir, 0700)
	tm, err := c.Run(ctx, RunOptions{Argv: shellArgv(), Cwd: dir, Labels: spike, Size: &Size{100, 30}})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := c.Attach(ctx, tm.Address, 100, 30, 2000, nil)
	if err != nil {
		t.Fatal(err)
	}
	term, err := terminal.New(terminal.Options{Conn: stream, Theme: terminal.DarkTheme(), NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(view(term), 1000, 600)
	defer tt.Close()
	waitFor(t, "prompt", 15*time.Second, tt, func() bool { return strings.Contains(term.Text(), "PS ") })

	tt.Type("echo CARREL_HC_OK")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, "typed echo", 5*time.Second, tt, func() bool { return strings.Count(term.Text(), "CARREL_HC_OK") >= 2 })

	tt.Type("echo 中文输入验证")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, "Chinese input", 5*time.Second, tt, func() bool { return strings.Count(term.Text(), "中文输入验证") >= 2 })
	if !strings.Contains(term.Text(), "中文目录") {
		t.Fatal("cwd with Chinese name not used")
	}

	before, _ := c.Get(ctx, tm.Address)
	tt.Resize(640, 360)
	waitFor(t, "core follows view size", 5*time.Second, tt, func() bool {
		now, err := c.Get(ctx, tm.Address)
		return err == nil && now.Cols < before.Cols && now.Cols == colsOf(term)
	})

	tt.Type("ping -t 127.0.0.1")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, "ping output", 8*time.Second, tt, func() bool { return strings.Count(term.Text(), "127.0.0.1") >= 3 })
	// On Windows hc reports the terminal's root program as foreground. Its PID
	// lets the existing process-tree walk find what runs inside the shell.
	waitFor(t, "ping under the core's shell PID", 5*time.Second, tt, func() bool {
		procs, err := agentproc.Snapshot()
		if err != nil || tm.PID == nil {
			return false
		}
		return underRoot(*tm.PID, procs, "ping.exe")
	})
	tt.Key(ui.Ctrl, ui.KeyC)
	// The console flushes typeahead on Ctrl+C: type after the prompt is back.
	waitFor(t, "Ctrl+C stops ping", 8*time.Second, tt, func() bool {
		text := term.Text()
		i := strings.LastIndex(text, "Control-C")
		return i >= 0 && strings.Contains(text[i:], "PS ")
	})
	tt.Type("echo AFTER_CTRL_C")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, "Ctrl+C returns to prompt", 8*time.Second, tt, func() bool { return strings.Count(term.Text(), "AFTER_CTRL_C") >= 2 })

	// Detach: the program must survive the view.
	_ = term.Close()
	time.Sleep(300 * time.Millisecond)
	if now, err := c.Get(ctx, tm.Address); err != nil || now.State != "live" {
		t.Fatalf("detach ended the program: %+v %v", now, err)
	}

	again, err := c.Attach(ctx, tm.Address, 80, 24, 2000, nil)
	if err != nil {
		t.Fatal(err)
	}
	exited := make(chan int, 1)
	term2, err := terminal.New(terminal.Options{Conn: again, Theme: terminal.DarkTheme(), NoBlink: true, OnExit: func(code int) { exited <- code }})
	if err != nil {
		t.Fatal(err)
	}
	defer term2.Close()
	tt2 := ui.NewTester(view(term2), 1000, 600)
	defer tt2.Close()
	waitFor(t, "history after reattach", 5*time.Second, tt2, func() bool { return strings.Contains(term2.Text(), "CARREL_HC_OK") })

	tt2.Type("exit 7")
	tt2.Key(0, ui.KeyEnter)
	select {
	case <-exited:
	case <-time.After(8 * time.Second):
		t.Fatal("exit not reported")
	}
	reason, code := again.End()
	if reason != "exited" || code == nil || *code != 7 {
		t.Fatalf("exit reason %q code %v", reason, code)
	}
	mu.Lock()
	t.Logf("foreground events: %v", foreground)
	mu.Unlock()
}

func colsOf(t *terminal.Terminal) int { cols, _ := t.Size(); return cols }

func underRoot(root int, procs []agentproc.Process, name string) bool {
	parent := map[int]int{}
	for _, p := range procs {
		parent[p.PID] = p.Parent
	}
	for _, p := range procs {
		if !strings.EqualFold(p.Name, name) {
			continue
		}
		for id, hops := p.Parent, 0; id != 0 && hops < 32; id, hops = parent[id], hops+1 {
			if id == root {
				return true
			}
		}
	}
	return false
}

// colorProbe asks the terminal its background (OSC 11), as agents do to
// choose light or dark colors, and writes the answer to PROBE_OUT.
const colorProbe = `$e=[char]27; [Console]::Write("$e]11;?$e\"); Start-Sleep -Milliseconds 1500; $r=""; while([Console]::KeyAvailable){$r+=[Console]::ReadKey($true).KeyChar}; Set-Content -Path $env:PROBE_OUT -Value ($r -replace "$e","ESC")`

// The core answers a program's color queries with the colors the caller
// gave as it started the program, then with those of the viewer attached.
func TestDisplayAnswersColorQueries(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the probe is a PowerShell script")
	}
	c := connect(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	for _, attach := range []bool{false, true} {
		out := filepath.Join(dir, fmt.Sprint(attach))
		tm, err := c.Run(ctx, RunOptions{Argv: []string{"powershell.exe", "-NoLogo", "-NoProfile", "-Command", colorProbe}, Labels: spike, Size: &Size{100, 30},
			Env: map[string]string{"TERM": "xterm-256color", "PROBE_OUT": out}, Display: &Display{Bg: "#f7f8fa", Fg: "#1f2328"}})
		if err != nil {
			t.Fatal(err)
		}
		want := "rgb:f7f7/f8f8/fafa"
		if attach {
			s, err := c.Attach(ctx, tm.Address, 100, 30, 0, &Display{Bg: "#fefefe"})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			want = "rgb:fefe/fefe/fefe"
		}
		waitFor(t, "the probe's answer", 15*time.Second, nil, func() bool {
			b, _ := os.ReadFile(out)
			return len(b) > 0
		})
		if b, _ := os.ReadFile(out); !strings.Contains(string(b), "]11;"+want) {
			t.Fatalf("attached=%v: answered %q, want %s", attach, b, want)
		}
	}
}
