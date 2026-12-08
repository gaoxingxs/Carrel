package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type deviceTerminalPiece struct {
	data       string
	cols, rows int
}
type deviceTerminalWatcher struct {
	events  chan deviceTerminalPiece
	done    chan struct{}
	once    sync.Once
	onClose func()
}

func (w *deviceTerminalWatcher) Size() (int, int) { return 80, 24 }
func (w *deviceTerminalWatcher) Next() ([]byte, int, int, error) {
	select {
	case p := <-w.events:
		return []byte(p.data), p.cols, p.rows, nil
	case <-w.done:
		return nil, 0, 0, io.EOF
	}
}
func (w *deviceTerminalWatcher) Close() error {
	w.once.Do(func() {
		close(w.done)
		if w.onClose != nil {
			w.onClose()
		}
	})
	return nil
}

type deviceTerminalTestHost struct {
	*deviceTestHost
	mu                sync.Mutex
	w                 *deviceTerminalWatcher
	inputs            []string
	sizes             [][2]int
	leases            int
	watchers, watches int
}

func (h *deviceTerminalTestHost) TerminalTarget(_ context.Context, id, run string) (string, error) {
	if id != "s-0000" || run != "run" {
		return "", errors.New("stale_session_run")
	}
	return "terminal", nil
}
func (h *deviceTerminalTestHost) Watch(string) (remote.Watcher, error) {
	w := &deviceTerminalWatcher{events: make(chan deviceTerminalPiece, 16), done: make(chan struct{})}
	h.mu.Lock()
	h.w = w
	h.watchers++
	h.watches++
	w.onClose = func() { h.mu.Lock(); h.watchers--; h.mu.Unlock() }
	h.mu.Unlock()
	w.events <- deviceTerminalPiece{data: "INITIAL 中文\r\n\x1b[5n\x1b[6n\x1b[c\x1b[>c\x1b]10;?\a\x1b]52;c;?\a\x1b]52;c;dW53YW50ZWQ=\a\x1b[?2004h"}
	return w, nil
}
func (h *deviceTerminalTestHost) InputRun(_ context.Context, id, run, data string, _ bool, allowed func() bool) error {
	if !allowed() || id != "s-0000" || run != "run" {
		return remote.ErrAccessDenied
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inputs = append(h.inputs, data)
	return nil
}

type deviceTerminalLease struct {
	h      *deviceTerminalTestHost
	closed bool
}

func (h *deviceTerminalTestHost) TerminalSize(string) (remote.SizeLease, error) {
	h.mu.Lock()
	h.leases++
	h.mu.Unlock()
	return &deviceTerminalLease{h: h}, nil
}
func (l *deviceTerminalLease) Resize(c, r int) error {
	l.h.mu.Lock()
	defer l.h.mu.Unlock()
	l.h.sizes = append(l.h.sizes, [2]int{c, r})
	l.h.w.events <- deviceTerminalPiece{cols: c, rows: r}
	return nil
}
func (l *deviceTerminalLease) Close() error {
	l.h.mu.Lock()
	defer l.h.mu.Unlock()
	if !l.closed {
		l.closed = true
		l.h.leases--
	}
	return nil
}
func (h *deviceTerminalTestHost) text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.inputs, "")
}
func (h *deviceTerminalTestHost) output(data string) {
	h.mu.Lock()
	w := h.w
	h.mu.Unlock()
	w.events <- deviceTerminalPiece{data: data}
}

// This target has directory support but only the original unlabelled terminal
// protocol. Reopening a view must not reuse its old connection.
type legacyDeviceTerminalHost struct {
	*deviceTestHost
	backing *deviceTerminalTestHost
}

func (h *legacyDeviceTerminalHost) Watch(id string) (remote.Watcher, error) {
	return h.backing.Watch(id)
}

func TestDeviceTerminalUnavailableDoesNotSubscribe(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	s, _ := testDeviceServer(t, "No history", 1)
	pairDeviceUI(t, a, tt, s)
	click(t, tt, "No history session 0000")
	v := a.deviceView()
	waitUI(t, tt, func() bool { return v.terminal != nil })
	if v.terminal.err == "" || v.terminal.conn != nil || v.terminal.source != nil {
		t.Fatal("unsupported history allocated a live terminal")
	}
}

func TestDeviceTerminalLegacyReopenIsolatesLateOutput(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	s, base := testDeviceServer(t, "Legacy", 1)
	base.entries[2].State, base.entries[2].Terminal, base.entries[2].TerminalID = "running", "stream", "terminal"
	h := &deviceTerminalTestHost{deviceTestHost: base}
	s.SetHost(&legacyDeviceTerminalHost{deviceTestHost: base, backing: h})
	pairDeviceUI(t, a, tt, s)
	click(t, tt, "Legacy session 0000")
	v := a.deviceView()
	waitUI(t, tt, func() bool { return v.terminal != nil && v.terminal.ready })
	oldRun := a.devices.run
	oldTerminal := v.terminal
	a.closeFrontTerminal()
	click(t, tt, "Legacy session 0000")
	waitUI(t, tt, func() bool { return a.devices.run != oldRun && v.terminal != nil && v.terminal.ready })
	if oldTerminal.conn.ctx.Err() == nil {
		t.Fatal("old terminal input worker survived detach")
	}
	done := make(chan bool, 1)
	go func() {
		done <- a.postDevice(oldRun, 0, func(v *deviceView) {
			a.deviceTerminalMessage(v, json.RawMessage(`{"t":"out","id":"terminal","data":"V1JPTkc="}`))
		})
	}()
	waitUI(t, tt, func() bool { return len(done) != 0 })
	if <-done || strings.Contains(v.terminal.display.Text(), "WRONG") {
		t.Fatal("old unlabelled stream reached reopened terminal")
	}
}

func TestDeviceTerminalNativeModesAndNoAutomaticReplies(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	s, base := testDeviceServer(t, "Display", 1)
	base.entries[2].State, base.entries[2].RunID, base.entries[2].Terminal = "running", "run", "stream"
	h := &deviceTerminalTestHost{deviceTestHost: base}
	s.SetHost(h)
	tt := newTester(t, a.view, 1100, 780)
	pairDeviceUI(t, a, tt, s)
	click(t, tt, "Display session 0000")
	v := a.deviceView()
	waitUI(t, tt, func() bool {
		return v.terminal != nil && v.terminal.display != nil && strings.Contains(v.terminal.display.Text(), "INITIAL 中文")
	})
	dt := v.terminal
	defer func() {
		if t.Failed() {
			active, noIME := tt.TextInputActive()
			t.Logf("terminal: error=%s enabled=%v ready=%v active=%v noIME=%v input=%q", dt.err, dt.conn.enabled.Load(), dt.ready, active, noIME, h.text())
		}
	}()
	for range 10 {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
	}
	if h.text() != "" || tt.Clipboard() != "" {
		t.Fatalf("automatic reply or clipboard side effect: %q / %q", h.text(), tt.Clipboard())
	}
	e, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("native terminal missing")
	}
	tt.ClickAt(ui.Point{X: e.X + 40, Y: e.Y + 40})
	tt.Compose("中文输入", 4)
	for range 3 {
		publishFrame(tt)
	}
	if h.text() != "" {
		t.Fatal("IME composition was sent before commit")
	}
	tt.Compose("", 0)
	tt.Type("中文输入")
	waitUI(t, tt, func() bool { return strings.Contains(h.text(), "中文输入") })
	tt.SetClipboard("PASTE\nSECOND")
	tt.Command("paste")
	waitUI(t, tt, func() bool { return strings.Contains(h.text(), "\x1b[200~PASTE\nSECOND\x1b[201~") })
	h.output("\x1b[?1000h\x1b[?1006h")
	for range 10 {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
	}
	tt.ClickAt(ui.Point{X: e.X + 60, Y: e.Y + 60})
	waitUI(t, tt, func() bool { return strings.Contains(h.text(), "\x1b[<0;") })
	// A stale subscription cannot draw into this terminal or re-enable input.
	stale, _ := json.Marshal(map[string]any{"t": "out", "id": dt.id, "runId": dt.run, "token": "old", "data": []byte("WRONG")})
	a.deviceTerminalMessage(v, stale)
	if strings.Contains(dt.display.Text(), "WRONG") {
		t.Fatal("stale stream displayed")
	}
	before := h.text()
	if err := s.SetRole(s.Devices()[0].ID, remote.RoleWatch); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return v.role == remote.RoleWatch })
	dt.display.Send([]byte("FORBIDDEN"))
	for range 10 {
		time.Sleep(10 * time.Millisecond)
		publishFrame(tt)
	}
	if h.text() != before {
		t.Fatal("watch-only input sent")
	}
	a.closeFrontTerminal()
	waitUI(t, tt, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.leases == 0 })
	if v.terminal != nil {
		t.Fatal("closed view retained terminal")
	}
}

func TestDeviceTerminalControlledWindowsShellDetach(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" || os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("requires native terminal and controlled core")
	}
	target, core := coreApp(t, t.TempDir())
	p := workspace.Project{ID: workspace.ID(), Name: "Remote terminal", Root: shellDir(t)}
	target.state.Projects = []workspace.Project{p}
	target.state.Shell = []string{"powershell.exe", "-NoLogo", "-NoProfile"}
	if runtime.GOOS != "windows" {
		target.state.Shell = []string{"/bin/sh"}
	}
	session, err := target.spawnShell(p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := remote.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.SetHost(phoneHost{target})
	s.SetInfo(remote.Info{Name: "Target"})
	if err = s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	a := testApp(t)
	tt := newTester(t, func() { mountTestApp(target); a.view() }, 1100, 780)
	waitUI(t, tt, func() bool { return target.live[session.ID].Address != "" })
	address := target.live[session.ID].Address
	pairDeviceUI(t, a, tt, s)
	v := a.deviceView()
	v.session = session.ID
	waitUI(t, tt, func() bool { return v.terminal != nil && v.terminal.ready && v.terminal.conn.enabled.Load() })
	dt := v.terminal
	e, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("terminal missing")
	}
	tt.ClickAt(ui.Point{X: e.X + 40, Y: e.Y + 40})
	tt.Compose("中文测试", 4)
	tt.Compose("", 0)
	tt.Type("echo REMOTE_中文测试")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(dt.display.Text(), "REMOTE_中文测试") >= 2 })
	tt.SetClipboard("echo REMOTE_PASTE")
	tt.Command("paste")
	tt.Key(0, ui.KeyEnter)
	waitUI(t, tt, func() bool { return strings.Count(dt.display.Text(), "REMOTE_PASTE") >= 2 })
	// Input captures the view's current size before going to the original PTY.
	dt.conn.Resize(71, 19)
	dt.display.Send([]byte("echo RESIZED\r"))
	waitUI(t, tt, func() bool { return strings.Count(dt.display.Text(), "RESIZED") >= 2 })
	a.closeFrontTerminal()
	waitUI(t, tt, func() bool { return v.terminal == nil })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := core.Get(ctx, address)
	if err != nil || m.State != "live" {
		t.Fatalf("detach stopped original process: %+v %v", m, err)
	}
}
