// Package relay implements a lightweight, zero-trust reverse HTTP and
// WebSocket relay over a single outbound WebSocket connection from Carrel
// desktop. All phone session traffic inside /ws remains end-to-end encrypted
// with Noise IK; the relay only forwards opaque frames.
package relay

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
)

const (
	// HeaderSize is 1 byte frame type + 4 bytes big-endian stream ID.
	headerSize = 5

	frameHTTPReq  byte = 1
	frameHTTPResp byte = 2
	frameWSOpen   byte = 3
	frameWSReady  byte = 4
	frameWSBinary byte = 5
	frameWSText   byte = 6
	frameWSClose  byte = 7

	// MaxPayloadSize caps individual HTTP bodies and WebSocket frames.
	MaxPayloadSize = 4 << 20 // 4 MiB

	// PathConnect is the control WebSocket endpoint dialed by Carrel desktop.
	PathConnect = "/_relay/connect"
	// PathHealth is the lightweight health-check endpoint.
	PathHealth = "/_relay/health"
)

var (
	ErrUnauthorized  = errors.New("relay rejected the token")
	ErrHostOffline   = errors.New("Carrel desktop is not connected to this relay")
	ErrInvalidRelay  = errors.New("invalid relay URL")
	ErrPayloadTooBig = errors.New("relay payload exceeds limit")
	ErrStreamClosed  = errors.New("relay stream closed")
)

type httpReqMsg struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Host    string      `json:"host"`
	Headers http.Header `json:"headers,omitempty"`
	Body    []byte      `json:"body,omitempty"`
}

type httpRespMsg struct {
	Status  int         `json:"status"`
	Headers http.Header `json:"headers,omitempty"`
	Body    []byte      `json:"body,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type wsOpenMsg struct {
	Path    string      `json:"path"`
	Host    string      `json:"host"`
	Origin  string      `json:"origin,omitempty"`
	Headers http.Header `json:"headers,omitempty"`
}

func encodeFrame(kind byte, id uint32, payload []byte) []byte {
	buf := make([]byte, headerSize+len(payload))
	buf[0] = kind
	binary.BigEndian.PutUint32(buf[1:5], id)
	copy(buf[5:], payload)
	return buf
}

func decodeFrame(data []byte) (kind byte, id uint32, payload []byte, err error) {
	if len(data) < headerSize {
		return 0, 0, nil, fmt.Errorf("short relay frame (%d bytes)", len(data))
	}
	return data[0], binary.BigEndian.Uint32(data[1:5]), data[5:], nil
}

// copyHeaders filters hop-by-hop headers before forwarding across the relay.
func copyHeaders(src http.Header) http.Header {
	dst := make(http.Header, len(src))
	for k, vals := range src {
		switch http.CanonicalHeaderKey(k) {
		case "Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
			"Te", "Trailer", "Transfer-Encoding", "Upgrade":
			continue
		}
		dst[k] = append([]string(nil), vals...)
	}
	return dst
}
