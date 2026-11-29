package remote

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Push alerts are Web Push: the browser gives a subscription, an address at
// its push service (Google's, Apple's, Mozilla's) and a key; Carrel posts
// the alert there, encrypted to that key (RFC 8291) and signed with its own
// (VAPID, RFC 8292). The push service sees neither the agent nor what it
// asks. Browsers subscribe only on HTTPS: through a tunnel of the person's.

// PushSub is a browser's push subscription.
type PushSub struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"` // the browser's key, base64url
	Auth     string `json:"auth"`   // its secret, base64url
	// Subject is the address the page was opened at, which the VAPID
	// token names as who sends.
	Subject string `json:"subject"`
}

// Alert is what an agent needs, for the phones not looking.
type Alert struct {
	HostID    string  `json:"hostId,omitempty"`
	Epoch     string  `json:"serverEpoch,omitempty"`
	SessionID string  `json:"sessionId,omitempty"`
	RunID     string  `json:"runId,omitempty"`
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	Prompt    *Prompt `json:"prompt,omitempty"`
}

const vapidFile = "vapid.json"

func loadVAPID(dir string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(dir, vapidFile)
	data, err := os.ReadFile(path)
	if err == nil {
		var r keyRecord
		if json.Unmarshal(data, &r) == nil {
			if d, err := base64.RawURLEncoding.DecodeString(r.Private); err == nil && len(d) == 32 {
				return ecdsa.ParseRawPrivateKey(elliptic.P256(), d)
			}
		}
		return nil, errors.New("phone access: the push key file is damaged: " + path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	d, err := key.Bytes()
	if err != nil {
		return nil, err
	}
	data, _ = json.Marshal(keyRecord{Private: base64.RawURLEncoding.EncodeToString(d)})
	return key, writeFile(path, data)
}

// vapidPublic is the VAPID public key as browsers take it: uncompressed,
// base64url.
func (s *Server) vapidPublic() string {
	pub, err := s.vapid.PublicKey.Bytes()
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(pub)
}

// subscribe keeps where a device's alerts go, nil to stop them, and sends a
// first alert to say they arrive.
func (p *peer) subscribe(sub *PushSub, hello Alert) error {
	if sub != nil {
		u, err := url.Parse(sub.Endpoint)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("bad endpoint")
		}
		if k, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.P256dh, "=")); err != nil || len(k) != 65 {
			return errors.New("bad key")
		}
		if a, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Auth, "=")); err != nil || len(a) != 16 {
			return errors.New("bad secret")
		}
		if su, err := url.Parse(sub.Subject); err != nil || su.Scheme != "https" {
			sub.Subject = ""
		}
	}
	s := p.s
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == p.device })
	if i < 0 {
		s.mu.Unlock()
		return errors.New("not paired")
	}
	s.devices = slices.Clone(s.devices)
	s.devices[i].Push = sub
	delete(s.pushErrs, p.device)
	err := saveDevices(s.dir, s.devices)
	d := s.devices[i]
	s.mu.Unlock()
	go s.changed()
	if sub != nil {
		go s.push(d, hello)
	}
	return err
}

// Alert tells the devices that asked for push alerts what an agent needs,
// unless the page is in front on one of them: the person sees it there.
// Watch-only devices get no buttons to answer with.
func (s *Server) Alert(a Alert) {
	s.mu.Lock()
	for p := range s.peers {
		if p.visible.Load() {
			s.mu.Unlock()
			return
		}
	}
	var to []Device
	for _, d := range s.devices {
		if d.Push != nil {
			to = append(to, d)
		}
	}
	s.mu.Unlock()
	for _, d := range to {
		go s.push(d, a)
	}
}

// PushError is why the last alert to a device failed, "" when it did not.
func (s *Server) PushError(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pushErrs[id]
}

// push sends one alert to one device.
func (s *Server) push(d Device, a Alert) {
	s.mu.Lock()
	a.HostID, a.Epoch = HostIdentity(s.key.Public), s.epoch
	if s.info.Name != "" && a.ID != "" {
		a.Title = s.info.Name + " · " + a.Title
	}
	s.mu.Unlock()
	if !CanOperate(d.Role) {
		a.Prompt = nil
	}
	payload, _ := json.Marshal(a)
	if len(payload) > 3000 {
		// Push services take about 4 KB: the words are cut, not the alert.
		a.Body = cutLabel(a.Body)
		payload, _ = json.Marshal(a)
	}
	err := s.post(d.Push, payload)
	s.mu.Lock()
	if err != nil {
		s.pushErrs[d.ID] = err.Error()
	} else {
		delete(s.pushErrs, d.ID)
	}
	gone := errors.Is(err, errSubscriptionGone)
	if gone {
		// The browser dropped the subscription: stop sending to it.
		if i := slices.IndexFunc(s.devices, func(x Device) bool { return x.ID == d.ID }); i >= 0 && s.devices[i].Push != nil && s.devices[i].Push.Endpoint == d.Push.Endpoint {
			s.devices = slices.Clone(s.devices)
			s.devices[i].Push = nil
			_ = saveDevices(s.dir, s.devices)
		}
	}
	s.mu.Unlock()
	if err != nil || gone {
		go s.changed()
	}
}

var errSubscriptionGone = errors.New("the browser no longer takes alerts: turn them on again on the phone")

func (s *Server) post(sub *PushSub, payload []byte) error {
	body, err := encryptPush(sub, payload, nil, nil)
	if err != nil {
		return err
	}
	auth, err := s.vapidAuth(sub)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "3600")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", auth)
	resp, err := s.pushClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return errSubscriptionGone
	case resp.StatusCode >= 300:
		return fmt.Errorf("push service: %s %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

// vapidAuth is the Authorization header that signs a push (RFC 8292): a
// JWT for the push service's origin, signed ES256, with Carrel's key.
func (s *Server) vapidAuth(sub *PushSub) (string, error) {
	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return "", err
	}
	subject := sub.Subject
	if subject == "" {
		subject = "https://localhost"
	}
	header := b64(`{"typ":"JWT","alg":"ES256"}`)
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": s.now().Add(12 * time.Hour).Unix(), "sub": subject})
	signing := header + "." + b64(string(claims))
	digest := sha256.Sum256([]byte(signing))
	r, sg, err := ecdsa.Sign(rand.Reader, s.vapid, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sg.FillBytes(sig[32:])
	return "vapid t=" + signing + "." + base64.RawURLEncoding.EncodeToString(sig) + ", k=" + s.vapidPublic(), nil
}

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

// encryptPush encrypts payload for a subscription as RFC 8291 says, in one
// aes128gcm record. salt and sender are random unless given, as tests do.
func encryptPush(sub *PushSub, payload, salt []byte, sender *ecdh.PrivateKey) ([]byte, error) {
	uaRaw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.P256dh, "="))
	if err != nil {
		return nil, err
	}
	authSecret, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(sub.Auth, "="))
	if err != nil {
		return nil, err
	}
	ua, err := ecdh.P256().NewPublicKey(uaRaw)
	if err != nil {
		return nil, err
	}
	if sender == nil {
		if sender, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
	}
	shared, err := sender.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := sender.PublicKey().Bytes()
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, p := range parts {
			h.Write(p)
		}
		return h.Sum(nil)
	}
	prkKey := mac(authSecret, shared)
	ikm := mac(prkKey, []byte("WebPush: info\x00"), uaRaw, asPublic, []byte{1})
	prk := mac(salt, ikm)
	cek := mac(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))[:16]
	nonce := mac(prk, []byte("Content-Encoding: nonce\x00\x01"))[:12]
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record, the last: the payload and its delimiter, no padding.
	sealed := gcm.Seal(nil, nonce, append(slices.Clone(payload), 2), nil)
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(sealed))
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, byte(len(asPublic)))
	out = append(out, asPublic...)
	return append(out, sealed...), nil
}
