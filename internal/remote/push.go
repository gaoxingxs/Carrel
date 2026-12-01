package remote

import (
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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	EventID   string  `json:"eventId,omitempty"`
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
