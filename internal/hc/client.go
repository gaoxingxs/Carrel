// Package hc is a client of herdr-core through `hc connect`: JSON-RPC on
// channel 0 and terminal byte streams on their own channels (framed mode).
package hc

import (
	"bufio"
	"bytes"
	"carrel/internal/i18n"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// Session is the hc session the hc run here reaches, as HC_SESSION says: a
// core of its own. "" is hc's default, the core other apps share, which
// starts their kept terminals again as it starts.
var Session string

// inSession has cmd reach Session.
func inSession(cmd *exec.Cmd) {
	if Session != "" {
		cmd.Env = append(os.Environ(), "HC_SESSION="+Session)
	}
}

const (
	kindData   = 0
	kindCredit = 1
	kindClose  = 2
	kindResize = 3
	maxPayload = 16 << 20
)

type frame struct {
	kind    byte
	payload []byte
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

// Error is a JSON-RPC error with herdr-core's stable kind and hint.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Kind string `json:"kind"`
		Hint string `json:"hint"`
	} `json:"data"`
}

func (e *Error) Error() string { return e.Message }

type Hello struct {
	Version    string   `json:"version"`
	Generation int      `json:"generation"`
	Features   []string `json:"features"`
	Methods    []string `json:"methods"`
	Core       struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"core"`
}

type Client struct {
	Hello  Hello
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	wmu    sync.Mutex
	mu     sync.Mutex
	nextID atomic.Uint64
	calls  map[uint64]chan reply
	routes map[uint32]*route
	closed bool
	done   chan struct{}
}

// A route receives one channel's frames. Frames can arrive before the reply
// that names the channel has been handled, so they wait in a route anyway.
type route struct {
	mu     sync.Mutex
	cond   *sync.Cond
	queue  []frame
	reason json.RawMessage
	ended  bool
}

func newRoute() *route {
	r := &route{}
	r.cond = sync.NewCond(&r.mu)
	return r
}

// Connect starts `hc connect` (which starts the core if needed) and
// switches the connection to framed mode.
func Connect(ctx context.Context, program string) (*Client, error) {
	if program == "" {
		program = "hc"
	}
	cmd := exec.Command(program, "connect")
	hideWindow(cmd)
	inSession(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf(i18n.T("couldn't run hc connect: %w"), err)
	}
	c := &Client{cmd: cmd, stdin: stdin, calls: map[uint64]chan reply{}, routes: map[uint32]*route{}, done: make(chan struct{})}
	r := bufio.NewReaderSize(stdout, 64<<10)
	// ctx bounds the handshake only; the connection outlives it.
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	if _, err = io.WriteString(stdin, `{"jsonrpc":"2.0","id":0,"method":"hello","params":{"framed":true,"generation":1}}`+"\n"); err == nil {
		var line []byte
		if line, err = r.ReadBytes('\n'); err == nil {
			var rep reply
			if err = json.Unmarshal(line, &rep); err == nil {
				if rep.Error != nil {
					err = rep.Error
				} else {
					err = json.Unmarshal(rep.Result, &c.Hello)
				}
			}
		}
	}
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf(i18n.T("herdr-core handshake failed: %w %s"), err, stderr.String())
	}
	go c.read(r)
	return c, nil
}

func (c *Client) Has(feature string) bool {
	for _, f := range c.Hello.Features {
		if f == feature {
			return true
		}
	}
	return false
}

func (c *Client) read(r *bufio.Reader) {
	var header [9]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			break
		}
		channel := binary.LittleEndian.Uint32(header[:4])
		n := binary.LittleEndian.Uint32(header[5:])
		if n > maxPayload {
			break
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			break
		}
		if channel == 0 {
			var msg struct {
				ID *uint64 `json:"id"`
				reply
			}
			if json.Unmarshal(payload, &msg) != nil || msg.ID == nil {
				continue
			}
			c.mu.Lock()
			ch := c.calls[*msg.ID]
			delete(c.calls, *msg.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- msg.reply
			}
			continue
		}
		rt := c.route(channel)
		rt.mu.Lock()
		switch header[4] {
		case kindData, kindResize:
			rt.queue = append(rt.queue, frame{header[4], payload})
		case kindClose:
			rt.ended = true
			rt.reason = payload
		}
		rt.cond.Broadcast()
		rt.mu.Unlock()
	}
	c.mu.Lock()
	c.closed = true
	for id, ch := range c.calls {
		ch <- reply{Error: &Error{Message: i18n.T("The connection to herdr-core was lost")}}
		delete(c.calls, id)
	}
	routes := make([]*route, 0, len(c.routes))
	for _, rt := range c.routes {
		routes = append(routes, rt)
	}
	c.mu.Unlock()
	for _, rt := range routes {
		rt.mu.Lock()
		rt.ended = true
		rt.cond.Broadcast()
		rt.mu.Unlock()
	}
	close(c.done)
}

// Done is closed when the connection to the core is lost or closed.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) forget(channel uint32, rt *route) {
	c.mu.Lock()
	if c.routes[channel] == rt {
		delete(c.routes, channel)
	}
	c.mu.Unlock()
}

func (c *Client) route(channel uint32) *route {
	c.mu.Lock()
	defer c.mu.Unlock()
	rt := c.routes[channel]
	if rt == nil {
		rt = newRoute()
		rt.ended = c.closed
		c.routes[channel] = rt
	}
	return rt
}

func (c *Client) send(channel uint32, kind byte, payload []byte) error {
	b := make([]byte, 9+len(payload))
	binary.LittleEndian.PutUint32(b, channel)
	b[4] = kind
	binary.LittleEndian.PutUint32(b[5:], uint32(len(payload)))
	copy(b[9:], payload)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.stdin.Write(b)
	return err
}

// Call sends one request on channel 0 and decodes its result into out.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	id := c.nextID.Add(1)
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New(i18n.T("The connection to herdr-core was lost"))
	}
	c.calls[id] = ch
	c.mu.Unlock()
	if err = c.send(0, kindData, b); err != nil {
		return err
	}
	select {
	case rep := <-ch:
		if rep.Error != nil {
			return fmt.Errorf("%s: %w", method, rep.Error)
		}
		if out != nil {
			return json.Unmarshal(rep.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// Close ends the connection. Terminals keep running in the core.
// `hc connect` may outlive the end of its input while streams are open, so it
// gets a moment to leave and is then ended; the core and its terminals stay.
func (c *Client) Close() error {
	_ = c.stdin.Close()
	select {
	case <-c.done:
	case <-time.After(time.Second):
		_ = c.cmd.Process.Kill()
		<-c.done
	}
	return c.cmd.Wait()
}

// Command is hc run with args in Session, without a console window,
// outside Carrel's job, as a server it starts outlives Carrel.
func Command(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	hideWindow(cmd)
	inSession(cmd)
	return cmd
}

// ServerStatus is what `hc server status` says of the core server.
type ServerStatus struct {
	Version  string `json:"version"`
	PID      int    `json:"pid"`
	UptimeMs int64  `json:"uptime_ms"`
	Live     int    `json:"live"`
}

// ReadServerStatus asks program, an hc, how its core server is.
func ReadServerStatus(ctx context.Context, program string) (ServerStatus, error) {
	var s ServerStatus
	out, err := Command(ctx, program, "server", "status").Output()
	if err == nil {
		err = json.Unmarshal(bytes.TrimSpace(out), &s)
	}
	return s, err
}
