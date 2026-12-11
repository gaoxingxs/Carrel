package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

// Each WebSocket message is one Noise message, at most 65535 bytes; its
// plaintext starts with a byte saying whether more of the same message
// follows, so a message of any size goes as several.
const (
	noiseMax  = 65535
	chunkMax  = noiseMax - 16 - 1
	inMax     = 1 << 20 // what a phone may send in one message
	queueSize = 32
	// A phone pings every 20 s; one quiet for longer than idleFor is gone.
	idleFor        = 60 * time.Second
	handshakeLimit = 10 * time.Second
)

// Close codes the phone reads.
const (
	closeRefused = 4401 // not let in; the welcome says why
	closeRemoved = 4403 // unpaired from the computer
	closeSlow    = 4408 // could not keep up
	closeStopped = 4410 // phone access was turned off
)

type peer struct {
	s            *Server
	device       string
	ws           *websocket.Conn
	send         *noise.CipherState
	recv         *noise.CipherState
	out          chan []byte
	ctx          context.Context
	cancel       context.CancelFunc
	once         sync.Once
	epoch        string
	capabilities []string // immutable after handshake
	// role is the device's, which Carrel may change while connected:
	// guarded by the server's mu. visible: the page is in front.
	role         string
	visible      atomic.Bool
	questionBusy atomic.Bool
	inspectorSem chan struct{}
	roleChanged  chan struct{}
	// views are what the phone looks at besides the board; the reader
	// goroutine alone changes them.
	views    views
	pushView pushView // guarded by Server.mu
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	if !s.sameSite(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // the Origin is checked above
	if err != nil {
		return
	}
	ws.SetReadLimit(inMax)
	ctx, cancel := context.WithCancel(context.Background())
	p := &peer{s: s, ws: ws, out: make(chan []byte, queueSize), ctx: ctx, cancel: cancel, inspectorSem: make(chan struct{}, 4), roleChanged: make(chan struct{}), views: views{typed: make(chan struct{}, 1)}}
	s.mu.Lock()
	p.epoch = s.epoch
	s.mu.Unlock()
	if !p.handshake() {
		cancel()
		return
	}
	s.mu.Lock()
	if s.srv == nil || s.epoch != p.epoch {
		s.mu.Unlock()
		p.close("stopped")
		return
	}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == p.device })
	if i < 0 {
		s.mu.Unlock()
		p.close("removed")
		return
	}
	// Permission may have changed while the handshake response was in flight.
	roleChanged := p.role != s.devices[i].Role
	p.role = s.devices[i].Role
	role := p.role
	s.peers[p] = struct{}{}
	board := s.board
	s.mu.Unlock()
	go s.changed()
	if roleChanged {
		data, _ := json.Marshal(map[string]string{"t": "role", "role": role})
		p.push(data)
	}
	if board != nil {
		p.push(board)
	}
	go p.write()
	p.read()
}

// handshake runs Noise IK as the responder: the phone knows Carrel's key
// from the QR code, and brings its own, which admit checks.
func (p *peer) handshake() bool {
	ctx, cancel := context.WithTimeout(p.ctx, handshakeLimit)
	defer cancel()
	typ, msg, err := p.ws.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || len(msg) > 4096 {
		_ = p.ws.Close(websocket.StatusPolicyViolation, "")
		return false
	}
	hs, err := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeIK, StaticKeypair: p.s.key, Prologue: []byte(Prologue)})
	if err != nil {
		_ = p.ws.Close(websocket.StatusInternalError, "")
		return false
	}
	payload, _, _, err := hs.ReadMessage(nil, msg)
	if err != nil {
		// Not this computer's key, or not Noise at all.
		_ = p.ws.Close(websocket.StatusPolicyViolation, "handshake")
		return false
	}
	var h hello
	reply := welcome{V: 1}
	if json.Unmarshal(payload, &h) != nil || h.V != 1 {
		reply.Error = errBadHello
	} else {
		var d Device
		d, reply.Error = p.s.admit(hs.PeerStatic(), h, p.epoch)
		p.device, reply.Device = d.ID, d.ID
		p.role, reply.Role, reply.Push = d.Role, d.Role, d.Push != nil
		if reply.Error == "" && h.Code != "" {
			go p.s.changed()
		}
	}
	p.s.mu.Lock()
	reply.Info = p.s.info
	reply.VAPID = p.s.vapidPublic()
	if reply.Error == "" {
		p.capabilities = negotiateCapabilities(h.Capabilities, p.s.host)
		reply.Capabilities = p.capabilities
		if p.supports(CapabilityIdentity) {
			reply.HostID = HostIdentity(p.s.key.Public)
			reply.ServerKey = base64.RawURLEncoding.EncodeToString(p.s.key.Public)
			reply.ServerEpoch = p.epoch
		}
	}
	p.s.mu.Unlock()
	data, _ := json.Marshal(reply)
	msg, toPhone, fromPhone, err := hs.WriteMessage(nil, data)
	if err != nil {
		_ = p.ws.Close(websocket.StatusInternalError, "")
		return false
	}
	if err := p.ws.Write(ctx, websocket.MessageBinary, msg); err != nil {
		return false
	}
	if reply.Error != "" {
		_ = p.ws.Close(closeRefused, reply.Error)
		return false
	}
	// flynn/noise returns the initiator's sending state first.
	p.recv, p.send = toPhone, fromPhone
	return true
}

// push queues a message for the phone; one that cannot keep up is let go.
func (p *peer) push(msg []byte) {
	select {
	case p.out <- msg:
	case <-p.ctx.Done():
	default:
		p.closeCode(closeSlow, "slow")
	}
}

func (p *peer) write() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case msg := <-p.out:
			for first := true; first || len(msg) > 0; first = false {
				n := min(len(msg), chunkMax)
				plain := make([]byte, 1, n+1)
				if n < len(msg) {
					plain[0] = 1
				}
				plain = append(plain, msg[:n]...)
				msg = msg[n:]
				sealed, err := p.send.Encrypt(nil, nil, plain)
				if err != nil {
					p.close("")
					return
				}
				ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
				err = p.ws.Write(ctx, websocket.MessageBinary, sealed)
				cancel()
				if err != nil {
					p.close("")
					return
				}
			}
		}
	}
}

func (p *peer) read() {
	defer p.close("")
	var whole []byte
	for {
		// Not p.ctx: cancelled, it would drop the connection before the
		// close frame that tells the phone why goes out. Close ends reads.
		ctx, cancel := context.WithTimeout(context.Background(), idleFor)
		typ, sealed, err := p.ws.Read(ctx)
		cancel()
		if err != nil || typ != websocket.MessageBinary || len(sealed) > noiseMax {
			return
		}
		plain, err := p.recv.Decrypt(nil, nil, sealed)
		if err != nil || len(plain) == 0 {
			return
		}
		whole = append(whole, plain[1:]...)
		if len(whole) > inMax {
			return
		}
		if plain[0] == 1 {
			continue
		}
		msg := whole
		whole = nil
		var m request
		if json.Unmarshal(msg, &m) != nil {
			return
		}
		if m.T == "ping" {
			p.updatePushView(m)
			p.push([]byte(`{"t":"pong"}`))
			continue
		}
		p.handle(m)
	}
}

func (p *peer) close(reason string) {
	code := websocket.StatusNormalClosure
	switch reason {
	case "removed":
		code = closeRemoved
	case "stopped":
		code = closeStopped
	}
	p.closeCode(code, reason)
}

func (p *peer) closeCode(code websocket.StatusCode, reason string) {
	p.once.Do(func() {
		p.cancel()
		// Closing waits on the phone's answer: never on the caller, which
		// may be the window's thread.
		go func() { _ = p.ws.Close(code, reason) }()
		p.s.mu.Lock()
		_, was := p.s.peers[p]
		delete(p.s.peers, p)
		p.s.mu.Unlock()
		if was {
			go p.s.changed()
		}
	})
}
