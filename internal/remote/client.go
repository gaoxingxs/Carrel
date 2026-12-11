package remote

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

// Request and Welcome share the existing browser wire protocol. Adding a
// client must not introduce a second encryption or pairing implementation.
type Request = request
type Welcome = welcome

type ConnectionState string

const (
	ConnectionConnecting      ConnectionState = "connecting"
	ConnectionOnline          ConnectionState = "online"
	ConnectionOffline         ConnectionState = "offline"
	ConnectionUnpaired        ConnectionState = "unpaired"
	ConnectionRevoked         ConnectionState = "revoked"
	ConnectionIdentityChanged ConnectionState = "identity_changed"
	ConnectionRefused         ConnectionState = "refused"
)

var ErrDisconnected = errors.New("device is not connected")
var ErrStaleConnection = errors.New("connection has been replaced")
var ErrSlowConsumer = errors.New("device output consumer is too slow")
var ErrUnsupportedCapability = errors.New("the device does not support this operation")

const clientMessageMax = 8 << 20
const clientQueueBytes = 8 << 20

type ClientOptions struct {
	Target   Target
	Identity noise.DHKey
	Code     string // transient; cleared after the first successful handshake
	Label    string
	// timing is private; tests shorten waits without changing production
	// heartbeat and timeout guarantees.
	timing clientTiming
}

type clientTiming struct{ retryMin, retryMax, ping, read, handshake time.Duration }

func (t clientTiming) defaults() clientTiming {
	if t.retryMin <= 0 {
		t.retryMin = time.Second
	}
	if t.retryMax <= 0 {
		t.retryMax = 30 * time.Second
	}
	if t.ping <= 0 {
		t.ping = 20 * time.Second
	}
	if t.read <= 0 {
		t.read = idleFor
	}
	if t.handshake <= 0 {
		t.handshake = handshakeLimit
	}
	return t
}

type ClientEvent struct {
	HostID     string
	Generation uint64
	State      ConnectionState // set on a connection transition
	Welcome    *Welcome        // only on authenticated connection establishment
	Message    json.RawMessage
	Error      string
}

// Client owns one selected device. Saved but unselected targets require no
// Client, goroutine or network connection. It never replays application input.
type Client struct {
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	wake        chan struct{}
	hostID      string
	mu          sync.Mutex
	generation  uint64
	link        *clientLink
	events      []ClientEvent
	queuedBytes int
}

type clientLink struct {
	ws         *websocket.Conn
	send, recv *noise.CipherState
	writeMu    sync.Mutex
	welcome    Welcome
}

type connectionFailure struct {
	state  ConnectionState
	reason string
}

func (e *connectionFailure) Error() string { return e.reason }

func NewClient(ctx context.Context, options ClientOptions) (*Client, error) {
	endpoint, err := NormalizeEndpoint(options.Target.Endpoint)
	if err != nil {
		return nil, err
	}
	id := HostIdentity(options.Target.PublicKey)
	if id == "" || options.Target.ID != "" && options.Target.ID != id {
		return nil, ErrHostIdentityChanged
	}
	if len(options.Identity.Private) != 32 || len(options.Identity.Public) != 32 {
		return nil, errors.New("invalid client identity")
	}
	public, err := curve25519.X25519(options.Identity.Private, curve25519.Basepoint)
	if err != nil || !bytes.Equal(public, options.Identity.Public) {
		return nil, errors.New("invalid client identity")
	}
	options.Target.Endpoint, options.Target.ID = endpoint, id
	options.Target.PublicKey = slices.Clone(options.Target.PublicKey)
	options.Identity = noise.DHKey{Private: slices.Clone(options.Identity.Private), Public: slices.Clone(options.Identity.Public)}
	options.Label = cleanLabel(options.Label)
	options.timing = options.timing.defaults()
	ctx, cancel := context.WithCancel(ctx)
	c := &Client{ctx: ctx, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), hostID: id}
	go c.run(options)
	return c, nil
}

// Done closes after the connection, heartbeat and retry loop have all ended.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close is safe on the UI thread. Workers can wait on Done when reclaiming
// resources; this call neither waits on network I/O nor stops a host process.
func (c *Client) Close() {
	c.cancel()
	c.mu.Lock()
	c.generation++
	l := c.link
	c.link = nil
	c.events = nil
	c.queuedBytes = 0
	c.mu.Unlock()
	if l != nil {
		_ = l.ws.CloseNow()
	}
}

// Current is checked again inside a posted UI callback, not just when the
// event is read. Disconnecting, switching and reconnecting invalidate it.
func (c *Client) Current(generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ctx.Err() == nil && generation == c.generation
}

func (c *Client) Next(ctx context.Context) (ClientEvent, error) {
	for {
		if ctx.Err() != nil {
			return ClientEvent{}, ctx.Err()
		}
		if c.ctx.Err() != nil {
			return ClientEvent{}, io.EOF
		}
		c.mu.Lock()
		if len(c.events) > 0 {
			e := c.events[0]
			c.events[0] = ClientEvent{}
			c.events = c.events[1:]
			c.queuedBytes -= len(e.Message)
			c.mu.Unlock()
			return e, nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ClientEvent{}, ctx.Err()
		case <-c.ctx.Done():
			return ClientEvent{}, io.EOF
		case <-c.done:
			// A permanent refusal queues its final state before run exits.
			// Done and wake can become ready together; drain that state first.
			c.mu.Lock()
			pending := len(c.events) > 0
			c.mu.Unlock()
			if !pending {
				return ClientEvent{}, io.EOF
			}
		case <-c.wake:
		}
	}
}

func (c *Client) transition(state ConnectionState, link *clientLink, err error) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	c.link = link
	e := ClientEvent{HostID: c.hostID, Generation: c.generation, State: state}
	if err != nil {
		e.Error = err.Error()
	}
	if link != nil {
		w := link.welcome
		w.Capabilities = slices.Clone(w.Capabilities)
		e.Welcome = &w
	}
	// A state transition supersedes queued content from the old connection.
	c.events = []ClientEvent{e}
	c.queuedBytes = 0
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return c.generation
}

func (c *Client) message(link *clientLink, generation uint64, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil || c.link != link || c.generation != generation {
		return ErrStaleConnection
	}
	if len(c.events) >= queueSize || c.queuedBytes+len(data) > clientQueueBytes {
		return ErrSlowConsumer
	}
	c.events = append(c.events, ClientEvent{HostID: c.hostID, Generation: generation, Message: data})
	c.queuedBytes += len(data)
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return nil
}

// Send captures exactly one connection. It never moves a waiting write to a
// replacement connection, and a failed write is never queued for replay.
func (c *Client) Send(ctx context.Context, generation uint64, r Request) error {
	c.mu.Lock()
	l := c.link
	valid := generation == c.generation
	c.mu.Unlock()
	if !valid {
		return ErrStaleConnection
	}
	if l == nil || c.ctx.Err() != nil {
		return ErrDisconnected
	}
	capability := ""
	switch r.T {
	case "directory":
		capability = CapabilityDirectory
	case "history":
		capability = CapabilityHistory
	case "operate", "receipt", "stop-preview":
		capability = CapabilityOperations
	case "question", "answer-question":
		capability = CapabilityQuestions
	case "files-list", "files-read":
		capability = CapabilityFiles
	case "git-status", "git-diff", "git-graph", "git-commit":
		capability = CapabilityGit
	}
	if capability != "" && !slices.Contains(l.welcome.Capabilities, capability) {
		return ErrUnsupportedCapability
	}
	// The owner stamps the authenticated identity; callers cannot redirect a
	// request by reusing an event belonging to a different device.
	if l.welcome.HostID != "" {
		if r.HostID != "" && r.HostID != l.welcome.HostID || r.Epoch != "" && r.Epoch != l.welcome.ServerEpoch {
			return ErrStaleConnection
		}
		r.HostID, r.Epoch = l.welcome.HostID, l.welcome.ServerEpoch
	}
	data, err := json.Marshal(r)
	if err != nil || len(data) > inMax {
		return errors.New("device request is too large")
	}
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	c.mu.Lock()
	valid = c.link == l && c.generation == generation
	c.mu.Unlock()
	if !valid || c.ctx.Err() != nil {
		return ErrStaleConnection
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	for first := true; first || len(data) > 0; first = false {
		n := min(len(data), chunkMax)
		plain := make([]byte, n+1)
		if n < len(data) {
			plain[0] = 1
		}
		copy(plain[1:], data[:n])
		data = data[n:]
		sealed, err := l.send.Encrypt(nil, nil, plain)
		if err != nil {
			_ = l.ws.CloseNow()
			return err
		}
		if err = l.ws.Write(writeCtx, websocket.MessageBinary, sealed); err != nil {
			_ = l.ws.CloseNow()
			return err
		}
	}
	return nil
}

func (c *Client) run(options ClientOptions) {
	defer close(c.done)
	wait := options.timing.retryMin
	for c.ctx.Err() == nil {
		c.transition(ConnectionConnecting, nil, nil)
		l, err := dialClient(c.ctx, options)
		if err == nil {
			options.Code = ""
			generation := c.transition(ConnectionOnline, l, nil)
			connectedAt := time.Now()
			err = c.read(l, generation, options.timing)
			if time.Since(connectedAt) >= options.timing.read {
				wait = options.timing.retryMin
			}
			_ = l.ws.CloseNow()
		}
		if c.ctx.Err() != nil {
			return
		}
		state, permanent := connectionError(err)
		c.transition(state, nil, err)
		if permanent {
			return
		}
		// Jitter prevents devices recovering from one network outage from
		// reconnecting together. Only connection establishment is retried.
		delay := time.Duration(float64(wait) * (0.8 + rand.Float64()*0.4))
		timer := time.NewTimer(delay)
		select {
		case <-c.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		wait = min(wait*2, options.timing.retryMax)
	}
}

func connectionError(err error) (ConnectionState, bool) {
	var failure *connectionFailure
	if errors.As(err, &failure) {
		return failure.state, true
	}
	var certificate x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &certificate) || errors.As(err, &hostname) || errors.As(err, &invalid) {
		return ConnectionRefused, true
	}
	switch websocket.CloseStatus(err) {
	case closeRemoved:
		return ConnectionRevoked, true
	case closeRefused:
		return ConnectionRefused, true
	case websocket.StatusPolicyViolation:
		return ConnectionIdentityChanged, true
	case websocket.StatusProtocolError, websocket.StatusUnsupportedData, websocket.StatusInvalidFramePayloadData:
		return ConnectionRefused, true
	}
	return ConnectionOffline, false
}

func dialClient(ctx context.Context, options ClientOptions) (*clientLink, error) {
	ctx, cancel := context.WithTimeout(ctx, options.timing.handshake)
	defer cancel()
	address := strings.Replace(options.Target.Endpoint, "http", "ws", 1) + "/ws"
	// Redirects are not saved address changes. Requiring an explicit address
	// also prevents an HTTP endpoint silently downgrading HTTPS via a redirect.
	httpClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ws, response, err := websocket.Dial(ctx, address, &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if response != nil && response.StatusCode >= 200 && response.StatusCode < 500 {
			return nil, &connectionFailure{ConnectionRefused, "device endpoint refused the protocol"}
		}
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = ws.CloseNow()
		}
	}()
	ws.SetReadLimit(noiseMax)
	hs, err := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeIK, Initiator: true, StaticKeypair: options.Identity, PeerStatic: options.Target.PublicKey, Prologue: []byte(Prologue)})
	if err != nil {
		return nil, err
	}
	caps := []string{CapabilityIdentity, CapabilityViews, CapabilityMessages, CapabilityTerminalSize, CapabilityDirectory, CapabilityHistory, CapabilityOperations, CapabilityChatStream, CapabilityQuestions, CapabilityTerminalStream, CapabilityFiles, CapabilityGit}
	data, _ := json.Marshal(hello{V: 1, Code: options.Code, Label: options.Label, Capabilities: caps})
	message, _, _, err := hs.WriteMessage(nil, data)
	if err != nil {
		return nil, err
	}
	if err = ws.Write(ctx, websocket.MessageBinary, message); err != nil {
		return nil, err
	}
	typ, answer, err := ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageBinary || len(answer) > 8192 {
		return nil, &connectionFailure{ConnectionRefused, "invalid device handshake"}
	}
	payload, send, recv, err := hs.ReadMessage(nil, answer)
	if err != nil {
		return nil, &connectionFailure{ConnectionIdentityChanged, "device identity could not be verified"}
	}
	var w Welcome
	if err = json.Unmarshal(payload, &w); err != nil || w.V != 1 || send == nil || recv == nil {
		return nil, &connectionFailure{ConnectionRefused, "unsupported device protocol"}
	}
	if w.Error != "" {
		state := ConnectionRefused
		if w.Error == errNotPaired {
			state = ConnectionUnpaired
		}
		return nil, &connectionFailure{state, w.Error}
	}
	for _, capability := range w.Capabilities {
		if !slices.Contains(caps, capability) {
			return nil, &connectionFailure{ConnectionRefused, "invalid capability negotiation"}
		}
	}
	if slices.Contains(w.Capabilities, CapabilityIdentity) {
		key, err := base64.RawURLEncoding.DecodeString(w.ServerKey)
		if err != nil || !bytes.Equal(key, options.Target.PublicKey) || w.HostID != options.Target.ID {
			return nil, &connectionFailure{ConnectionIdentityChanged, "device identity could not be verified"}
		}
		if w.ServerEpoch == "" {
			return nil, &connectionFailure{ConnectionRefused, "missing server epoch"}
		}
	} else if w.HostID != "" || w.ServerKey != "" || w.ServerEpoch != "" {
		return nil, &connectionFailure{ConnectionRefused, "unnegotiated device identity"}
	}
	keep = true
	return &clientLink{ws: ws, send: send, recv: recv, welcome: w}, nil
}

func (c *Client) read(l *clientLink, generation uint64, timing clientTiming) error {
	ctx, cancel := context.WithCancel(c.ctx)
	heartbeat := make(chan struct{})
	defer func() { cancel(); <-heartbeat }()
	go func() {
		defer close(heartbeat)
		ticker := time.NewTicker(timing.ping)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if c.Send(ctx, generation, Request{T: "ping"}) != nil {
					_ = l.ws.CloseNow()
					return
				}
			}
		}
	}()
	var whole []byte
	for {
		readCtx, stop := context.WithTimeout(ctx, timing.read)
		typ, sealed, err := l.ws.Read(readCtx)
		stop()
		if err != nil {
			return err
		}
		if typ != websocket.MessageBinary || len(sealed) > noiseMax {
			return &connectionFailure{ConnectionRefused, "invalid encrypted frame"}
		}
		plain, err := l.recv.Decrypt(nil, nil, sealed)
		if err != nil || len(plain) == 0 || plain[0] > 1 {
			return &connectionFailure{ConnectionRefused, "invalid encrypted message"}
		}
		if len(whole)+len(plain)-1 > clientMessageMax {
			return &connectionFailure{ConnectionRefused, "device message exceeds the size limit"}
		}
		whole = append(whole, plain[1:]...)
		if plain[0] == 1 {
			continue
		}
		data := whole
		whole = nil
		var head struct {
			T string `json:"t"`
		}
		if json.Unmarshal(data, &head) != nil || head.T == "" {
			return &connectionFailure{ConnectionRefused, "invalid device message"}
		}
		if head.T == "pong" {
			continue
		}
		if err = c.message(l, generation, data); err != nil {
			return err
		}
	}
}
