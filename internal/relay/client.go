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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// NormalizeURL validates and normalizes a custom relay base URL.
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
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("%w: use https:// or http://", ErrInvalidRelay)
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

type clientSession struct {
	conn       *websocket.Conn
	ctx        context.Context
	cancel     context.CancelFunc
	localPort  int
	httpClient *http.Client

	writeMu sync.Mutex
	mu      sync.Mutex
	wsConns map[uint32]*websocket.Conn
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
	conn.SetReadLimit(MaxPayloadSize + 64<<10)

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
		wsConns: make(map[uint32]*websocket.Conn),
	}
	defer func() {
		scancel()
		cs.closeAllWS()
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
	for id, c := range cs.wsConns {
		_ = c.Close(websocket.StatusNormalClosure, "")
		delete(cs.wsConns, id)
	}
}

func (cs *clientSession) writeFrame(kind byte, id uint32, payload []byte) error {
	data := encodeFrame(kind, id, payload)
	cs.writeMu.Lock()
	defer cs.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(cs.ctx, 15*time.Second)
	defer cancel()
	return cs.conn.Write(ctx, websocket.MessageBinary, data)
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
			var req httpReqMsg
			if err := json.Unmarshal(payload, &req); err != nil {
				cs.sendHTTPResp(id, httpRespMsg{Status: http.StatusBadRequest, Error: "malformed request"})
				continue
			}
			go cs.handleHTTP(id, req)
		case frameWSOpen:
			var open wsOpenMsg
			if err := json.Unmarshal(payload, &open); err != nil {
				_ = cs.writeFrame(frameWSClose, id, []byte("malformed ws open"))
				continue
			}
			go cs.handleWSOpen(id, open)
		case frameWSBinary, frameWSText:
			cs.mu.Lock()
			c := cs.wsConns[id]
			cs.mu.Unlock()
			if c != nil {
				mt := websocket.MessageBinary
				if kind == frameWSText {
					mt = websocket.MessageText
				}
				cp := append([]byte(nil), payload...)
				go func() {
					ctx, cancel := context.WithTimeout(cs.ctx, 15*time.Second)
					defer cancel()
					if err := c.Write(ctx, mt, cp); err != nil {
						cs.closeWS(id, err.Error())
					}
				}()
			}
		case frameWSClose:
			cs.closeWS(id, "")
		}
	}
}

func (cs *clientSession) sendHTTPResp(id uint32, resp httpRespMsg) {
	payload, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_ = cs.writeFrame(frameHTTPResp, id, payload)
}

func (cs *clientSession) handleHTTP(id uint32, msg httpReqMsg) {
	target := "http://127.0.0.1:" + strconv.Itoa(cs.localPort) + msg.Path
	req, err := http.NewRequestWithContext(cs.ctx, msg.Method, target, bytes.NewReader(msg.Body))
	if err != nil {
		cs.sendHTTPResp(id, httpRespMsg{Status: http.StatusBadRequest, Error: err.Error()})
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
		cs.sendHTTPResp(id, httpRespMsg{Status: http.StatusBadGateway, Error: err.Error()})
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPayloadSize+1))
	if err != nil {
		cs.sendHTTPResp(id, httpRespMsg{Status: http.StatusBadGateway, Error: err.Error()})
		return
	}
	if len(body) > MaxPayloadSize {
		cs.sendHTTPResp(id, httpRespMsg{Status: http.StatusBadGateway, Error: ErrPayloadTooBig.Error()})
		return
	}
	cs.sendHTTPResp(id, httpRespMsg{
		Status:  resp.StatusCode,
		Headers: copyHeaders(resp.Header),
		Body:    body,
	})
}

func (cs *clientSession) closeWS(id uint32, notifyReason string) {
	cs.mu.Lock()
	c := cs.wsConns[id]
	delete(cs.wsConns, id)
	cs.mu.Unlock()
	if c != nil {
		_ = c.Close(websocket.StatusNormalClosure, "")
	}
	if notifyReason != "" {
		_ = cs.writeFrame(frameWSClose, id, []byte(notifyReason))
	}
}

func (cs *clientSession) handleWSOpen(id uint32, msg wsOpenMsg) {
	target := "ws://127.0.0.1:" + strconv.Itoa(cs.localPort) + msg.Path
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

	cs.mu.Lock()
	cs.wsConns[id] = localConn
	cs.mu.Unlock()

	if err := cs.writeFrame(frameWSReady, id, nil); err != nil {
		cs.closeWS(id, "")
		return
	}

	defer func() {
		cs.closeWS(id, "")
		_ = cs.writeFrame(frameWSClose, id, nil)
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
