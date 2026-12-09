package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// NormalizeURL validates and normalizes a custom relay base URL.
// Remote relays must use https:// so bearer tokens and the served phone web
// assets (including noise.js) are protected in transit; http:// is only
// permitted for loopback addresses during local development/testing.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: enter a relay URL", ErrInvalidRelay)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidRelay, raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: remove credentials, query, and fragment", ErrInvalidRelay)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
	case "http":
		if !isLoopbackHost(u.Host) {
			return "", fmt.Errorf("%w: use https:// for remote relays", ErrInvalidRelay)
		}
	default:
		return "", fmt.Errorf("%w: use https://", ErrInvalidRelay)
	}
	u.Scheme = scheme
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func connectEndpoint(baseURL string) (string, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + PathConnect
	return u.String(), nil
}

// Connect maintains an outbound WebSocket control connection to relayURL,
// forwarding incoming HTTP and WebSocket requests to 127.0.0.1:localPort.
// ready is called once on the first successful connection. Transient drops
// automatically reconnect with exponential backoff until ctx is cancelled.
func Connect(ctx context.Context, relayURL, token string, localPort int, ready func(string)) error {
	base, err := NormalizeURL(relayURL)
	if err != nil {
		return err
	}
	endpoint, err := connectEndpoint(base)
	if err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrUnauthorized
	}

	announced := false
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		connectedAt := time.Now()
		err := runOnce(ctx, endpoint, base, token, localPort, func() {
			if !announced && ready != nil {
				announced = true
				ready(base)
			}
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnauthorized) {
			return err
		}
		// Before the first successful connection, surface errors promptly so
		// the settings UI can display misconfiguration immediately.
		if !announced {
			return err
		}
		if time.Since(connectedAt) > 30*time.Second {
			backoff = time.Second
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff = min(backoff*2, 15*time.Second)
	}
}

type clientWSStream struct {
	conn    *websocket.Conn
	out     chan wsFrame
	closeCh chan struct{}
	closed  atomic.Bool
}

func (st *clientWSStream) closeStream() {
	if st.closed.Swap(true) {
		return
	}
	close(st.closeCh)
	_ = st.conn.Close(websocket.StatusNormalClosure, "")
}

type clientSession struct {
	conn       *websocket.Conn
	ctx        context.Context
	cancel     context.CancelFunc
	localPort  int
	httpClient *http.Client

	writeMu sync.Mutex
	mu      sync.Mutex
	wsConns map[uint32]*clientWSStream
}

func runOnce(ctx context.Context, endpoint, base, token string, localPort int, onReady func()) error {
	dialCtx, dialCancel := context.WithTimeout(ctx, 15*time.Second)
	conn, resp, err := websocket.Dial(dialCtx, endpoint, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + token},
		},
	})
	dialCancel()
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return ErrUnauthorized
		}
		return fmt.Errorf("connect relay %s: %w", base, err)
	}
	conn.SetReadLimit(maxControlFrameSize)

	sctx, scancel := context.WithCancel(ctx)
	cs := &clientSession{
		conn:      conn,
		ctx:       sctx,
		cancel:    scancel,
		localPort: localPort,
		httpClient: &http.Client{
			Timeout: 25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		wsConns: make(map[uint32]*clientWSStream),
	}
	defer func() {
		scancel()
		cs.closeAllWS()
		cs.httpClient.CloseIdleConnections()
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	// Confirm one ping/pong round-trip so the server has registered this host
	// session and entered its read loop before reporting ready.
	readyDone := make(chan struct{})
	go func() {
		defer close(readyDone)
		pctx, pcancel := context.WithTimeout(sctx, 5*time.Second)
		defer pcancel()
		if err := conn.Ping(pctx); err != nil {
			scancel()
			_ = conn.Close(websocket.StatusGoingAway, "ping failed")
			return
		}
		if sctx.Err() == nil {
			onReady()
		}
	}()
	go cs.pingLoop()
	err = cs.readLoop()
	scancel()
	<-readyDone
	return err
}

func (cs *clientSession) closeAllWS() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for id, st := range cs.wsConns {
		st.closeStream()
		delete(cs.wsConns, id)
	}
}

func (cs *clientSession) writeRawFrame(data []byte) error {
	cs.writeMu.Lock()
	defer cs.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(cs.ctx, 15*time.Second)
	defer cancel()
	return cs.conn.Write(ctx, websocket.MessageBinary, data)
}

func (cs *clientSession) writeFrame(kind byte, id uint32, payload []byte) error {
	return cs.writeRawFrame(encodeFrame(kind, id, payload))
}

func (cs *clientSession) pingLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-cs.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(cs.ctx, 10*time.Second)
			err := cs.conn.Ping(ctx)
			cancel()
			if err != nil {
				cs.cancel()
				_ = cs.conn.Close(websocket.StatusGoingAway, "ping timeout")
				return
			}
		}
	}
}

func (cs *clientSession) readLoop() error {
	for {
		_, data, err := cs.conn.Read(cs.ctx)
		if err != nil {
			return err
		}
		kind, id, payload, err := decodeFrame(data)
		if err != nil {
			continue
		}
		switch kind {
		case frameHTTPReq:
			var meta httpReqMeta
			body, err := decodeHTTPPayload(payload, &meta)
			if err != nil {
				cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadRequest, Error: "malformed request"}, nil)
				continue
			}
			go cs.handleHTTP(id, meta, body)
		case frameWSOpen:
			var open wsOpenMsg
			if len(payload) > maxMetaSize || json.Unmarshal(payload, &open) != nil {
				_ = cs.writeFrame(frameWSClose, id, []byte("malformed ws open"))
				continue
			}
			go cs.handleWSOpen(id, open)
		case frameWSBinary, frameWSText:
			cs.mu.Lock()
			st := cs.wsConns[id]
			cs.mu.Unlock()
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
					// Briefly absorb healthy micro-bursts before closing a genuinely stalled local consumer.
					timer := time.NewTimer(500 * time.Millisecond)
					select {
					case st.out <- wsFrame{msgType: mt, data: cp}:
						timer.Stop()
					case <-st.closeCh:
						timer.Stop()
					case <-timer.C:
						cs.closeWS(id, "slow local stream")
					}
				}
			}
		case frameWSClose:
			cs.closeWS(id, "")
		}
	}
}

func (cs *clientSession) sendHTTPResp(id uint32, meta httpRespMeta, body []byte) {
	frame, err := encodeHTTPFrame(frameHTTPResp, id, meta, body)
	if err != nil {
		fallback, ferr := encodeHTTPFrame(frameHTTPResp, id, httpRespMeta{
			Status: http.StatusBadGateway,
			Error:  err.Error(),
		}, nil)
		if ferr != nil {
			return
		}
		_ = cs.writeRawFrame(fallback)
		return
	}
	_ = cs.writeRawFrame(frame)
}

func (cs *clientSession) handleHTTP(id uint32, msg httpReqMeta, body []byte) {
	target, err := localTargetURL("http", cs.localPort, msg.Path)
	if err != nil {
		cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadRequest, Error: err.Error()}, nil)
		return
	}
	req, err := http.NewRequestWithContext(cs.ctx, msg.Method, target, bytes.NewReader(body))
	if err != nil {
		cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadRequest, Error: err.Error()}, nil)
		return
	}
	for k, vals := range copyHeaders(msg.Headers) {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	if msg.Host != "" {
		req.Host = msg.Host
	}
	resp, err := cs.httpClient.Do(req)
	if err != nil {
		cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadGateway, Error: err.Error()}, nil)
		return
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, MaxPayloadSize+1))
	if err != nil {
		cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadGateway, Error: err.Error()}, nil)
		return
	}
	if len(respBody) > MaxPayloadSize {
		cs.sendHTTPResp(id, httpRespMeta{Status: http.StatusBadGateway, Error: ErrPayloadTooBig.Error()}, nil)
		return
	}
	cs.sendHTTPResp(id, httpRespMeta{
		Status:  resp.StatusCode,
		Headers: copyHeaders(resp.Header),
	}, respBody)
}

func (cs *clientSession) closeWS(id uint32, notifyReason string) {
	cs.mu.Lock()
	st := cs.wsConns[id]
	delete(cs.wsConns, id)
	cs.mu.Unlock()
	if st != nil {
		st.closeStream()
	}
	if notifyReason != "" {
		_ = cs.writeFrame(frameWSClose, id, []byte(notifyReason))
	}
}

func (cs *clientSession) handleWSOpen(id uint32, msg wsOpenMsg) {
	target, err := localTargetURL("ws", cs.localPort, msg.Path)
	if err != nil {
		_ = cs.writeFrame(frameWSClose, id, []byte(err.Error()))
		return
	}
	hdr := copyHeaders(msg.Headers)
	// Remove websocket handshake headers so coder/websocket sets them cleanly.
	for _, k := range []string{"Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Extensions", "Sec-Websocket-Protocol"} {
		hdr.Del(k)
	}
	if msg.Origin != "" {
		hdr.Set("Origin", msg.Origin)
	}
	opts := &websocket.DialOptions{
		HTTPHeader: hdr,
		Host:       msg.Host,
	}
	dialCtx, dialCancel := context.WithTimeout(cs.ctx, 10*time.Second)
	localConn, _, err := websocket.Dial(dialCtx, target, opts)
	dialCancel()
	if err != nil {
		_ = cs.writeFrame(frameWSClose, id, []byte(err.Error()))
		return
	}
	localConn.SetReadLimit(MaxPayloadSize)

	st := &clientWSStream{
		conn:    localConn,
		out:     make(chan wsFrame, 256),
		closeCh: make(chan struct{}),
	}
	cs.mu.Lock()
	cs.wsConns[id] = st
	cs.mu.Unlock()

	if err := cs.writeFrame(frameWSReady, id, nil); err != nil {
		cs.closeWS(id, "")
		return
	}

	defer func() {
		cs.closeWS(id, "")
		_ = cs.writeFrame(frameWSClose, id, nil)
	}()

	// Dedicated ordered writer: relay -> local backend. Strict FIFO order is
	// required so Noise IK transport nonces never arrive out of sequence.
	go func() {
		for {
			select {
			case <-cs.ctx.Done():
				return
			case <-st.closeCh:
				return
			case f := <-st.out:
				wctx, wcancel := context.WithTimeout(cs.ctx, 15*time.Second)
				err := localConn.Write(wctx, f.msgType, f.data)
				wcancel()
				if err != nil {
					cs.closeWS(id, err.Error())
					return
				}
			}
		}
	}()

	for {
		mt, data, err := localConn.Read(cs.ctx)
		if err != nil {
			return
		}
		kind := frameWSBinary
		if mt == websocket.MessageText {
			kind = frameWSText
		}
		if err := cs.writeFrame(kind, id, data); err != nil {
			return
		}
	}
}
