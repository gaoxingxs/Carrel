// Package relay implements a lightweight, zero-trust reverse HTTP and
// WebSocket relay over a single outbound WebSocket connection from Carrel
// desktop. All phone session traffic inside /ws remains end-to-end encrypted
// with Noise IK; the relay only forwards opaque frames.
package relay

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	// headerSize is 1 byte frame type + 4 bytes big-endian stream ID.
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
	// maxMetaSize caps JSON metadata (headers/path/status) in HTTP/WS control frames.
	maxMetaSize = 64 << 10 // 64 KiB
	// maxControlFrameSize bounds a single control WebSocket frame:
	// 5B header + 4B metaLen + maxMetaSize + MaxPayloadSize.
	maxControlFrameSize = headerSize + 4 + maxMetaSize + MaxPayloadSize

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

// httpReqMeta is the JSON metadata prefix of frameHTTPReq; the raw body bytes
// follow directly after it (avoiding Base64 inflation and extra copies).
type httpReqMeta struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Host    string      `json:"host"`
	Headers http.Header `json:"headers,omitempty"`
}

// httpRespMeta is the JSON metadata prefix of frameHTTPResp; the raw body bytes
// follow directly after it.
type httpRespMeta struct {
	Status  int         `json:"status"`
	Headers http.Header `json:"headers,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type httpRespMsg struct {
	Meta httpRespMeta
	Body []byte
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

// encodeHTTPFrame packs [headerSize][4B metaLen][JSON meta][raw body] in a
// single allocation so HTTP bodies are never Base64-encoded.
func encodeHTTPFrame(kind byte, id uint32, meta any, body []byte) ([]byte, error) {
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if len(metaBytes) > maxMetaSize {
		return nil, ErrPayloadTooBig
	}
	if len(body) > MaxPayloadSize {
		return nil, ErrPayloadTooBig
	}
	buf := make([]byte, headerSize+4+len(metaBytes)+len(body))
	buf[0] = kind
	binary.BigEndian.PutUint32(buf[1:5], id)
	binary.BigEndian.PutUint32(buf[5:9], uint32(len(metaBytes)))
	copy(buf[9:], metaBytes)
	copy(buf[9+len(metaBytes):], body)
	return buf, nil
}

// decodeHTTPPayload splits [4B metaLen][JSON meta][raw body] and unmarshals
// meta into out, returning a copy of the raw body bytes.
func decodeHTTPPayload(payload []byte, out any) ([]byte, error) {
	if len(payload) < 4 {
		return nil, fmt.Errorf("short http relay payload (%d bytes)", len(payload))
	}
	metaLen := int(binary.BigEndian.Uint32(payload[:4]))
	if metaLen <= 0 || metaLen > maxMetaSize || 4+metaLen > len(payload) {
		return nil, fmt.Errorf("invalid http relay metadata length (%d)", metaLen)
	}
	if err := json.Unmarshal(payload[4:4+metaLen], out); err != nil {
		return nil, err
	}
	rawBody := payload[4+metaLen:]
	if len(rawBody) > MaxPayloadSize {
		return nil, ErrPayloadTooBig
	}
	if len(rawBody) == 0 {
		return nil, nil
	}
	return append([]byte(nil), rawBody...), nil
}

// localTargetURL builds a strictly loopback target URL for scheme ("http" or
// "ws") and rejects any path that could redirect requests away from
// 127.0.0.1:localPort (such as "@evil.com/x" or scheme-relative forms).
func localTargetURL(scheme string, localPort int, rawPath string) (string, error) {
	if !strings.HasPrefix(rawPath, "/") || strings.ContainsAny(rawPath, "\r\n\x00") {
		return "", fmt.Errorf("invalid relay request path %q", rawPath)
	}
	wantHost := "127.0.0.1:" + strconv.Itoa(localPort)
	target := scheme + "://" + wantHost + rawPath
	u, err := url.Parse(target)
	if err != nil || u.Scheme != scheme || u.Host != wantHost || u.User != nil {
		return "", fmt.Errorf("invalid relay target %q", rawPath)
	}
	return target, nil
}

func isLoopbackHost(host string) bool {
	h := host
	if splitHost, _, err := net.SplitHostPort(host); err == nil {
		h = splitHost
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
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
