package hc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"sync"
)

type Foreground struct {
	PID  int      `json:"pid"`
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}

// Status is a program's own report through OSC 7501.
type Status struct {
	State    string `json:"state"` // idle, working, done, blocked or error
	Kind     string `json:"kind"`  // permission, question or auth, when blocked
	App      string `json:"app"`
	Msg      string `json:"msg"`
	Title    string `json:"title"`
	Progress *int   `json:"progress"`
}

type Terminal struct {
	Address    string            `json:"address"`
	State      string            `json:"state"`
	Cwd        string            `json:"cwd"`
	CreatedMs  int64             `json:"created_ms"`
	Cols       int               `json:"cols"`
	Rows       int               `json:"rows"`
	PID        *int              `json:"pid"`
	ExitCode   *int              `json:"exit_code"`
	Reason     *string           `json:"reason"`
	Labels     map[string]string `json:"labels"`
	Foreground *Foreground       `json:"foreground"`
	Status     *Status           `json:"status"`
}

type RunOptions struct {
	Argv   []string          `json:"argv,omitempty"`
	Cwd    string            `json:"cwd,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
	Size   *Size             `json:"size,omitempty"`
	// Display answers the program's queries of the terminal's colors
	// from its start, before a viewer attaches.
	Display *Display `json:"display,omitempty"`
}

// Display is what the viewer's terminal looks like, which the core tells
// programs that ask (OSC 10, 11 and 12): its colors as #rrggbb.
type Display struct {
	Fg     string `json:"fg,omitempty"`
	Bg     string `json:"bg,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

type Size struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

func (c *Client) Run(ctx context.Context, o RunOptions) (Terminal, error) {
	if o.Env == nil {
		o.Env = map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "AgentDesk"}
	}
	var t Terminal
	err := c.Call(ctx, "terminal.run", o, &t)
	return t, err
}

func (c *Client) Get(ctx context.Context, address string) (Terminal, error) {
	var t Terminal
	err := c.Call(ctx, "terminal.get", map[string]any{"terminal": address}, &t)
	return t, err
}

func (c *Client) List(ctx context.Context, labels map[string]string, all bool) ([]Terminal, error) {
	var r struct {
		Terminals []Terminal `json:"terminals"`
	}
	err := c.Call(ctx, "terminal.list", map[string]any{"labels": labels, "all": all}, &r)
	return r.Terminals, err
}

func (c *Client) Kill(ctx context.Context, address string) error {
	return c.Call(ctx, "terminal.kill", map[string]any{"terminal": address}, nil)
}

// Label sets labels; an empty value removes one.
func (c *Client) Label(ctx context.Context, address string, labels map[string]string) error {
	return c.Call(ctx, "terminal.label", map[string]any{"terminal": address, "labels": labels}, nil)
}

func (c *Client) Remove(ctx context.Context, address string) error {
	return c.Call(ctx, "terminal.rm", map[string]any{"terminal": address}, nil)
}

// Stream is one attached terminal. It is the Conn of a MyGo terminal: reads
// are the program's output, writes are typing, and Resize sets the size.
// Close detaches; the program keeps running in the core.
type Stream struct {
	c       *Client
	channel uint32
	rt      *route
	pending []byte
	once    sync.Once
}

// Attach replays the screen and up to history lines of scrollback first.
// display, if given, is what the core tells programs that ask from now on.
func (c *Client) Attach(ctx context.Context, address string, cols, rows, history int, display *Display) (*Stream, error) {
	var r struct {
		Channel uint32 `json:"channel"`
	}
	params := map[string]any{"terminal": address, "cols": cols, "rows": rows, "history": history}
	if display != nil {
		params["display"] = display
	}
	if err := c.Call(ctx, "terminal.attach", params, &r); err != nil {
		return nil, err
	}
	return &Stream{c: c, channel: r.Channel, rt: c.route(r.Channel)}, nil
}

func (s *Stream) Read(p []byte) (int, error) {
	if len(s.pending) == 0 {
		s.rt.mu.Lock()
		for len(s.rt.queue) == 0 && !s.rt.ended {
			s.rt.cond.Wait()
		}
		if len(s.rt.queue) == 0 {
			s.rt.mu.Unlock()
			s.c.forget(s.channel, s.rt)
			return 0, io.EOF
		}
		s.pending = s.rt.queue[0]
		s.rt.queue = s.rt.queue[1:]
		s.rt.mu.Unlock()
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	var credit [4]byte
	binary.LittleEndian.PutUint32(credit[:], uint32(n))
	_ = s.c.send(s.channel, kindCredit, credit[:])
	return n, nil
}

func (s *Stream) Write(p []byte) (int, error) {
	if err := s.c.send(s.channel, kindData, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *Stream) Resize(cols, rows int) error {
	var b [4]byte
	binary.LittleEndian.PutUint16(b[:], uint16(cols))
	binary.LittleEndian.PutUint16(b[2:], uint16(rows))
	return s.c.send(s.channel, kindResize, b[:])
}

func (s *Stream) Close() error {
	s.once.Do(func() { _ = s.c.send(s.channel, kindClose, nil) })
	return nil
}

// End is why the core closed the stream, e.g. {"reason":"exited","exit_code":7}.
func (s *Stream) End() (reason string, code *int) {
	s.rt.mu.Lock()
	defer s.rt.mu.Unlock()
	var r struct {
		Reason   string `json:"reason"`
		ExitCode *int   `json:"exit_code"`
	}
	_ = json.Unmarshal(s.rt.reason, &r)
	return r.Reason, r.ExitCode
}

// Event is one notification from events.subscribe.
type Event struct {
	Method string `json:"method"`
	Params struct {
		Seq      uint64          `json:"seq"`
		Type     string          `json:"type"`
		Terminal string          `json:"terminal"`
		Data     json.RawMessage `json:"data"`
	} `json:"params"`
}

// Subscribe streams events for terminals with these labels, one per line.
func (c *Client) Subscribe(ctx context.Context, labels map[string]string, emit func(Event)) error {
	var r struct {
		Channel uint32 `json:"channel"`
	}
	if err := c.Call(ctx, "events.subscribe", map[string]any{"labels": labels}, &r); err != nil {
		return err
	}
	s := &Stream{c: c, channel: r.Channel, rt: c.route(r.Channel)}
	go func() {
		<-ctx.Done()
		_ = s.Close()
	}()
	go func() {
		dec := json.NewDecoder(s)
		for {
			var e Event
			if dec.Decode(&e) != nil {
				return
			}
			emit(e)
		}
	}()
	return nil
}
