package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
	"sync/atomic"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Raw output is parsed only by source. Its automatic replies are discarded.
// The displayed terminal consumes Mirror frames, which contain screen and mode
// updates, but no device queries. Thus its writes are user key/paste/mouse input.
type deviceTerminal struct {
	id, run, token      string
	wireID              string
	legacy, previewMode bool
	generation          uint64
	source, display     *terminal.Terminal
	mirror              *terminal.Mirror
	conn                *deviceTerminalConn
	preview, err        string
	ready, snapshot     bool
	dirty               bool
}

type deviceTerminalConn struct {
	ctx        context.Context
	cancel     context.CancelFunc
	input      chan []byte
	resize     chan struct{}
	enabled    atomic.Bool
	mu         sync.Mutex
	cols, rows int
}

func (c *deviceTerminalConn) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *deviceTerminalConn) Close() error             { c.cancel(); return nil }
func (c *deviceTerminalConn) Write(data []byte) (int, error) {
	if c.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	if !c.enabled.Load() {
		return len(data), nil
	}
	if len(data) > 64<<10 {
		return 0, errors.New("terminal_input_too_large")
	}
	select {
	case c.input <- slices.Clone(data):
		return len(data), nil
	default:
		c.cancel()
		return 0, errors.New("terminal_input_queue_full")
	}
}
func (c *deviceTerminalConn) Resize(cols, rows int) error {
	c.mu.Lock()
	c.cols, c.rows = max(2, min(500, cols)), max(1, min(200, rows))
	c.mu.Unlock()
	select {
	case c.resize <- struct{}{}:
	default:
	}
	return nil
}
func (c *deviceTerminalConn) size() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cols, c.rows
}

func (v *deviceView) stopTerminal() {
	if t := v.terminal; t != nil {
		if t.conn != nil {
			t.conn.Close()
		}
		if t.mirror != nil {
			t.mirror.Close()
		}
		if t.source != nil {
			t.source.Close()
		}
		if t.display != nil {
			t.display.Close()
		}
	}
	v.terminal = nil
}

func (a *App) newDeviceTerminal(v *deviceView, e remote.DirectoryEntry) *deviceTerminal {
	t := &deviceTerminal{id: e.ID, run: e.RunID, token: workspace.ID(), generation: v.generation, snapshot: e.State == "stopped"}
	t.wireID = e.ID
	t.legacy = !slices.Contains(v.capabilities, remote.CapabilityTerminalStream)
	if t.legacy && e.TerminalID != "" {
		t.wireID = e.TerminalID
	}
	if t.snapshot && !slices.Contains(v.capabilities, remote.CapabilityHistory) || e.Terminal == "" {
		t.err = T("Terminal unavailable")
		return t
	}
	ctx, cancel := context.WithCancel(a.devices.run.ctx)
	c := &deviceTerminalConn{ctx: ctx, cancel: cancel, input: make(chan []byte, 32), resize: make(chan struct{}, 1), cols: 80, rows: 24}
	t.conn = c
	if e.Terminal == "preview" && !t.snapshot && !t.legacy {
		t.previewMode = true
		return t
	}
	// NoClipboardWrite plus ClipboardDeny on the source also prevents Mirror
	// from forwarding clipboard reads/writes to the visiting computer.
	opts := terminal.Options{Conn: &historyConn{done: make(chan struct{})}, Theme: terminalTheme(), Transparent: true, Font: a.terminalFont(), Scrollback: 2 << 20, ImageLimit: 8 << 20, NoClipboardWrite: true, ClipboardRead: terminal.ClipboardDeny}
	var err error
	t.source, err = terminal.New(opts)
	if err == nil {
		t.mirror, err = t.source.NewMirror()
	}
	opts.Conn, opts.ResizeByConn = c, true
	opts.OnKey = a.terminalKey
	opts.OpenLink = func(string) bool { return true }
	if err == nil {
		t.display, err = terminal.New(opts)
	}
	if err != nil {
		t.err = err.Error()
		c.Close()
		return t
	}
	client, generation := a.devices.run.client, v.generation
	hostID, epoch := v.target.ID, v.epoch
	a.devices.workers.Add(1)
	go func() {
		defer a.devices.workers.Done()
		for ctx.Err() == nil {
			r := remote.Request{HostID: hostID, Epoch: epoch, ID: t.wireID, RunID: t.run, Token: t.token}
			select {
			case <-ctx.Done():
				return
			case data := <-c.input:
				r.T, r.Data = "input", string(data)
			case <-c.resize:
				r.T = "resize"
			}
			if !c.enabled.Load() {
				continue
			}
			r.Cols, r.Rows = c.size()
			if err := client.Send(ctx, generation, r); err != nil {
				c.cancel()
				a.post(func() {
					if v.terminal == t {
						t.err = err.Error()
					}
				})
				return
			}
		}
	}()
	return t
}

func (a *App) syncDeviceTerminal(v *deviceView, e remote.DirectoryEntry) bool {
	chat := v.chats[e.ID]
	show := e.ID != "" && (!e.Chat || chat != nil && chat.terminal)
	if !show {
		if t := v.terminal; t != nil {
			a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "unterm", HostID: v.target.ID, Epoch: v.epoch, ID: t.wireID, RunID: t.run, Token: t.token}}, nil)
			v.stopTerminal()
		}
		return false
	}
	if v.chatID != "" {
		v.stopConversation(true)
		a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "close"}}, nil)
	}
	t := v.terminal
	if t == nil || t.id != e.ID || t.run != e.RunID || t.generation != v.generation || t.snapshot != (e.State == "stopped") {
		// Legacy messages carry no subscription token. Every subsequent live
		// subscription needs a new connection, including reopening the same ID.
		if v.legacyTerminalUsed && !slices.Contains(v.capabilities, remote.CapabilityTerminalStream) && e.State != "stopped" && e.Terminal != "" {
			a.selectDevice(v.target.ID)
			return true
		}
		v.stopTerminal()
		t = a.newDeviceTerminal(v, e)
		v.terminal = t
		if t.err == "" {
			r := remote.Request{T: "term", HostID: v.target.ID, Epoch: v.epoch, ID: t.wireID, RunID: t.run, Token: t.token}
			if t.snapshot && slices.Contains(v.capabilities, remote.CapabilityHistory) {
				r.T, r.ID = "history", t.id
			} else if t.legacy {
				v.legacyTerminalUsed = true
			}
			if t.err == "" && !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "visible", On: true}, r}, nil) {
				t.err = T("Disconnected")
			}
		}
	}
	if t.conn != nil {
		t.conn.enabled.Store(t.ready && !t.snapshot && t.err == "" && e.State == "running" && remote.CanOperate(v.role) && !t.previewMode)
	}
	t.frame()
	return true
}

func (t *deviceTerminal) frame() {
	if !t.dirty || t.mirror == nil || t.display == nil {
		return
	}
	data, due := t.mirror.Frame()
	t.dirty = due
	if len(data) > 8<<20 {
		t.err = "terminal_frame_too_large"
		t.conn.Close()
		return
	}
	if len(data) != 0 {
		t.display.Feed(data)
	}
}

func (a *App) deviceTerminalMessage(v *deviceView, data json.RawMessage) {
	t := v.terminal
	if t == nil || t.generation != v.generation || t.conn == nil || t.conn.ctx.Err() != nil {
		return
	}
	var m struct {
		T, ID, RunID, Token, Text, Error, Ended string
		Cols, Rows                              int
		Data                                    []byte
	}
	if json.Unmarshal(data, &m) != nil || (m.T == "history" && (m.ID != t.id || m.Token != t.token)) || (m.T != "history" && (m.ID != t.wireID || !t.legacy && (m.Token != t.token || m.RunID != t.run))) {
		return
	}
	if m.Error != "" {
		t.err = m.Error
		t.conn.enabled.Store(false)
		return
	}
	switch m.T {
	case "term", "size", "history":
		if t.source == nil || t.display == nil {
			return
		}
		if m.Ended != "" {
			t.ready = false
			t.conn.enabled.Store(false)
			return
		}
		if m.Cols < 2 || m.Cols > 500 || m.Rows < 1 || m.Rows > 200 {
			t.err = "invalid_terminal_size"
			return
		}
		t.source.Resize(m.Cols, m.Rows)
		t.display.Resize(m.Cols, m.Rows)
		t.ready = true
		if m.T == "history" {
			t.source.Feed(m.Data)
		}
	case "out":
		if !t.ready || t.source == nil || len(m.Data) > 4<<20 {
			return
		}
		t.source.Feed(m.Data)
	case "screen":
		t.preview = m.Text
		t.previewMode = true
	default:
		return
	}
	t.dirty = true
	t.frame()
}

func (a *App) deviceTerminalView(v *deviceView, e remote.DirectoryEntry) {
	t := v.terminal
	if t == nil {
		return
	}
	ui.Text(modelValue(func() string {
		entry := v.selectedEntry()
		return entry.Name + " · " + deviceSessionState(entry.State)
	})).Style(themeStyle(func() s.Attr {
		return s.FontSize(textHeading)
	}), s.SingleLine(true))
	modelShow(func() bool { return t.err != "" }, func() {
		ui.Text(modelValue(func() string { return t.err })).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), themeStyle(func() s.Attr {

			return s.TextColor(red)
		}))
	})

	modelDynamic(func() bool { return t.previewMode && !t.snapshot }, func(preview bool) {
		if preview {
			ui.Text(T("Text preview")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
			ui.ScrollView().Key("remote-preview").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Text(modelValue(func() string { return t.preview })).Style(s.Font(modelValue(a.monoFont)), themeStyle(func() s.Attr {
					return s.FontSize(textBody)
				})).Selectable()
			})
			modelShow(func() bool {
				return remote.CanOperate(v.role) && v.state == remote.ConnectionOnline
			}, func() {
				chat := v.chats[e.ID]
				if chat != nil {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.TextInput(bindField(&chat.draft)).Key("remote-terminal-input").Label(T("Terminal input")).Style(s.Grow(1))
						button("remote-terminal-paste", T("Paste")).Disabled(modelValue(func() bool { return chat.draft == "" })).OnClick(modelAction(func() {
							text := chat.draft
							if a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "paste", HostID: v.target.ID, Epoch: v.epoch, ID: t.wireID, RunID: t.run, Data: text}}, nil) {
								chat.draft = ""
							}
						}))
						button("remote-terminal-enter", T("Enter")).OnClick(modelAction(func() {
							a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "input", HostID: v.target.ID, Epoch: v.epoch, ID: t.wireID, RunID: t.run, Data: "\r"}}, nil)
						}))
					})
				}
			})
			return
		}
		modelShow(func() bool { return t.snapshot }, func() {
			ui.Text(T("Terminal history")).Style(themeStyle(func() s.Attr {
				return s.FontSize(textSmall)
			}), themeStyle(func() s.Attr {
				return s.TextColor(muted)
			}))
		})
		modelDynamic(func() *terminal.Terminal { return t.display }, func(*terminal.Terminal) {
			if t.display != nil {
				// Clear the default local-file drop handler: local paths are not valid on a
				// remote host, and clearing it prevents MyGo's drop.targets map from retaining
				// closed remote *terminal.Terminal instances across device switches.
				terminal.View(t.display).Key("remote-terminal").OnFileDrop(nil).Style(s.Grow(1)).Style(s.MinHeight(0)).Style(s.Width(s.Fill))
			}
		})
	})
}
