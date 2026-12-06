package relay

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Server accepts one authenticated outbound control WebSocket from Carrel
// desktop and forwards public HTTP and WebSocket requests to it.
type Server struct {
	token string

	mu     sync.RWMutex
	active *hostSession

	nextID atomic.Uint32
}

type hostSession struct {
	conn    *websocket.Conn
	ctx     context.Context
	cancel  context.CancelFunc
	writeMu sync.Mutex

	mu        sync.Mutex
	httpWaits map[uint32]chan httpRespMsg
	wsStreams map[uint32]*serverWSStream
}

type serverWSStream struct {
	ready   chan error
	out     chan wsFrame
	closed  atomic.Bool
	closeCh chan struct{}
}

type wsFrame struct {
	msgType websocket.MessageType
	data    []byte
	close   bool
	reason  string
}

// NewServer creates a relay HTTP handler protected by token.
func NewServer(token string) (*Server, error) {
	token = strings.TrimSpace(token)
	if len(token) < 8 {
		return nil, errors.New("relay token must be at least 8 characters")
	}
	return &Server{token: token}, nil
}

// Connected reports whether a Carrel desktop host is currently connected.
func (s *Server) Connected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active != nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case PathHealth:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"connected": s.Connected(),
		})
		return
	case PathConnect:
		s.handleHostConnect(w, r)
		return
	}

	s.mu.RLock()
	h := s.active
	s.mu.RUnlock()
	if h == nil {
		http.Error(w, ErrHostOffline.Error(), http.StatusServiceUnavailable)
		return
	}

	if isWebSocketUpgrade(r) {
		s.handleClientWS(w, r, h)
		return
	}
	s.handleClientHTTP(w, r, h)
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func (s *Server) authorized(r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return false
	}
	got := strings.TrimSpace(auth[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *Server) handleHostConnect(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(MaxPayloadSize + 64<<10)

	ctx, cancel := context.WithCancel(r.Context())
	h := &hostSession{
		conn:      conn,
		ctx:       ctx,
		cancel:    cancel,
		httpWaits: make(map[uint32]chan httpRespMsg),
		wsStreams: make(map[uint32]*serverWSStream),
	}

	s.mu.Lock()
	prev := s.active
	s.active = h
	s.mu.Unlock()
	if prev != nil {
		prev.close(websocket.StatusNormalClosure, "replaced by new host connection")
	}

	defer func() {
		s.mu.Lock()
		if s.active == h {
			s.active = nil
		}
		s.mu.Unlock()
		h.cleanup()
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	go h.pingLoop()
	h.readLoop()
}

func (h *hostSession) close(code websocket.StatusCode, reason string) {
	h.cancel()
	_ = h.conn.Close(code, reason)
}

func (h *hostSession) cleanup() {
	h.cancel()
	h.mu.Lock()
	for id, ch := range h.httpWaits {
		select {
		case ch <- httpRespMsg{Status: http.StatusBadGateway, Error: ErrHostOffline.Error()}:
		default:
		}
		delete(h.httpWaits, id)
	}
	for id, st := range h.wsStreams {
		st.closeStream("host disconnected")
		delete(h.wsStreams, id)
	}
	h.mu.Unlock()
}

func (h *hostSession) writeFrame(kind byte, id uint32, payload []byte) error {
	data := encodeFrame(kind, id, payload)
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(h.ctx, 15*time.Second)
	defer cancel()
	return h.conn.Write(ctx, websocket.MessageBinary, data)
}

func (h *hostSession) pingLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
			err := h.conn.Ping(ctx)
			cancel()
			if err != nil {
				h.cancel()
				return
			}
		}
	}
}

func (h *hostSession) readLoop() {
	for {
		_, data, err := h.conn.Read(h.ctx)
		if err != nil {
			return
		}
		kind, id, payload, err := decodeFrame(data)
		if err != nil {
			continue
		}
		switch kind {
		case frameHTTPResp:
			var resp httpRespMsg
			if json.Unmarshal(payload, &resp) != nil {
				resp = httpRespMsg{Status: http.StatusBadGateway, Error: "malformed relay response"}
			}
			h.mu.Lock()
			ch := h.httpWaits[id]
			delete(h.httpWaits, id)
			h.mu.Unlock()
			if ch != nil {
				select {
				case ch <- resp:
				default:
				}
			}
		case frameWSReady:
			h.mu.Lock()
			st := h.wsStreams[id]
			h.mu.Unlock()
			if st != nil {
				select {
				case st.ready <- nil:
				default:
				}
			}
		case frameWSBinary, frameWSText:
			h.mu.Lock()
			st := h.wsStreams[id]
			h.mu.Unlock()
			if st != nil {
				mt := websocket.MessageBinary
				if kind == frameWSText {
					mt = websocket.MessageText
				}
				cp := append([]byte(nil), payload...)
				select {
				case st.out <- wsFrame{msgType: mt, data: cp}:
				case <-st.closeCh:
				default:
					// Slow client: drop and close stream to prevent unbounded memory growth.
					st.closeStream("slow client")
				}
			}
		case frameWSClose:
			h.mu.Lock()
			st := h.wsStreams[id]
			delete(h.wsStreams, id)
			h.mu.Unlock()
			if st != nil {
				reason := string(payload)
				select {
				case st.ready <- errors.New(reason):
				default:
				}
				st.closeStream(reason)
			}
		}
	}
}

func (st *serverWSStream) closeStream(reason string) {
	if st.closed.Swap(true) {
		return
	}
	select {
	case st.out <- wsFrame{close: true, reason: reason}:
	default:
	}
	close(st.closeCh)
}

func (s *Server) handleClientHTTP(w http.ResponseWriter, r *http.Request, h *hostSession) {
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxPayloadSize+1))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	if len(body) > MaxPayloadSize {
		http.Error(w, ErrPayloadTooBig.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	id := s.nextID.Add(1)
	ch := make(chan httpRespMsg, 1)
	h.mu.Lock()
	h.httpWaits[id] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.httpWaits, id)
		h.mu.Unlock()
	}()

	reqPayload, err := json.Marshal(httpReqMsg{
		Method:  r.Method,
		Path:    r.URL.RequestURI(),
		Host:    r.Host,
		Headers: copyHeaders(r.Header),
		Body:    body,
	})
	if err != nil {
		http.Error(w, "failed to encode request", http.StatusInternalServerError)
		return
	}
	if err := h.writeFrame(frameHTTPReq, id, reqPayload); err != nil {
		http.Error(w, ErrHostOffline.Error(), http.StatusBadGateway)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	select {
	case resp := <-ch:
		if resp.Error != "" && resp.Status == 0 {
			http.Error(w, resp.Error, http.StatusBadGateway)
			return
		}
		for k, vals := range copyHeaders(resp.Headers) {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		status := resp.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = w.Write(resp.Body)
	case <-ctx.Done():
		http.Error(w, "relay request timed out", http.StatusGatewayTimeout)
	}
}

func (s *Server) handleClientWS(w http.ResponseWriter, r *http.Request, h *hostSession) {
	id := s.nextID.Add(1)
	st := &serverWSStream{
		ready:   make(chan error, 1),
		out:     make(chan wsFrame, 64),
		closeCh: make(chan struct{}),
	}
	h.mu.Lock()
	h.wsStreams[id] = st
	h.mu.Unlock()

	cleanupStream := func(notifyHost bool) {
		h.mu.Lock()
		delete(h.wsStreams, id)
		h.mu.Unlock()
		st.closeStream("")
		if notifyHost {
			_ = h.writeFrame(frameWSClose, id, nil)
		}
	}

	openPayload, err := json.Marshal(wsOpenMsg{
		Path:    r.URL.RequestURI(),
		Host:    r.Host,
		Origin:  r.Header.Get("Origin"),
		Headers: copyHeaders(r.Header),
	})
	if err != nil {
		cleanupStream(false)
		http.Error(w, "failed to encode ws open", http.StatusInternalServerError)
		return
	}
	if err := h.writeFrame(frameWSOpen, id, openPayload); err != nil {
		cleanupStream(false)
		http.Error(w, ErrHostOffline.Error(), http.StatusBadGateway)
		return
	}

	openCtx, openCancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer openCancel()
	select {
	case err := <-st.ready:
		if err != nil {
			cleanupStream(false)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	case <-openCtx.Done():
		cleanupStream(true)
		http.Error(w, "upstream websocket open timed out", http.StatusGatewayTimeout)
		return
	}

	clientConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		cleanupStream(true)
		return
	}
	clientConn.SetReadLimit(MaxPayloadSize)
	defer func() {
		cleanupStream(true)
		_ = clientConn.Close(websocket.StatusNormalClosure, "")
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Pump host -> phone browser.
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case f := <-st.out:
				if f.close {
					_ = clientConn.Close(websocket.StatusNormalClosure, f.reason)
					return
				}
				wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
				err := clientConn.Write(wctx, f.msgType, f.data)
				wcancel()
				if err != nil {
					return
				}
			case <-st.closeCh:
				_ = clientConn.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}()

	// Pump phone browser -> host.
	for {
		mt, data, err := clientConn.Read(ctx)
		if err != nil {
			return
		}
		kind := frameWSBinary
		if mt == websocket.MessageText {
			kind = frameWSText
		}
		if err := h.writeFrame(kind, id, data); err != nil {
			return
		}
	}
}
