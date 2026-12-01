package remote

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func unb64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestPushEncryptionExample is RFC 8291's example, section 5 and appendix A.
func TestPushEncryptionExample(t *testing.T) {
	sub := &PushSub{
		P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:   "BTBZMqHH6r4Tts7J_aSIgg",
	}
	sender, err := ecdh.P256().NewPrivateKey(unb64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encryptPush(sub, []byte("When I grow up, I want to be a watermelon"), unb64(t, "DGv6ra1nlYgDCS1FRnbzlw"), sender)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if g := base64.RawURLEncoding.EncodeToString(got); g != want {
		t.Fatalf("got  %s\nwant %s", g, want)
	}
}

// browser is a push subscriber: its keys, and decrypting as a browser does.
type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) *browser {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return &browser{k, auth}
}

func (b *browser) sub(endpoint string) *PushSub {
	return &PushSub{Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(b.key.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(b.auth), Subject: "https://pc.tailnet.ts.net"}
}

func (b *browser) decrypt(t *testing.T, body []byte) []byte {
	t.Helper()
	salt, idlen := body[:16], int(body[20])
	asPub := body[21 : 21+idlen]
	sender, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := b.key.ECDH(sender)
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, p := range parts {
			h.Write(p)
		}
		return h.Sum(nil)
	}
	ikm := mac(mac(b.auth, shared), []byte("WebPush: info\x00"), b.key.PublicKey().Bytes(), asPub, []byte{1})
	prk := mac(salt, ikm)
	block, _ := aes.NewCipher(mac(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))[:16])
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, mac(prk, []byte("Content-Encoding: nonce\x00\x01"))[:12], body[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatal("no delimiter")
	}
	return plain[:len(plain)-1]
}

// pushService records what is posted to it, and answers with status.
type pushService struct {
	mu     sync.Mutex
	got    [][]byte
	auth   []string
	status int
}

func (ps *pushService) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	ps.mu.Lock()
	ps.got = append(ps.got, body)
	ps.auth = append(ps.auth, r.Header.Get("Authorization"))
	status := ps.status
	ps.mu.Unlock()
	if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
		w.WriteHeader(400)
		return
	}
	w.WriteHeader(status)
}

func (ps *pushService) wait(t *testing.T, n int) {
	t.Helper()
	waitFor(t, func() bool { ps.mu.Lock(); defer ps.mu.Unlock(); return len(ps.got) >= n })
}

func TestPushAlerts(t *testing.T) {
	s, p, _ := pairedPhone(t)
	ps := &pushService{status: 201}
	srv := httptest.NewTLSServer(http.HandlerFunc(ps.handler))
	defer srv.Close()
	s.pushClient = srv.Client()
	b := newBrowser(t)
	if p.welcome.VAPID == "" || p.welcome.Push {
		t.Fatalf("welcome %+v", p.welcome)
	}

	// Subscribing sends the first alert, in the page's words.
	p.say(t, map[string]any{"t": "push", "sub": b.sub(srv.URL + "/push/abc"), "hello": Alert{Title: "Carrel", Body: "Alerts are on"}})
	ps.wait(t, 1)
	var a Alert
	_ = json.Unmarshal(b.decrypt(t, ps.got[0]), &a)
	if a.Body != "Alerts are on" {
		t.Fatalf("hello %+v", a)
	}
	checkVAPID(t, s, ps.auth[0], srv.URL)

	// An agent's alert, with its menu, while the page is not in front.
	prompt := ParsePrompt("Do you want to proceed?\n❯ 1. Yes\n  2. No\n")
	s.SetInfo(Info{Name: "Alpha"})
	s.Alert(Alert{ID: "a1", SessionID: "stable", RunID: "run", Title: "Fix the sign-in redirect", Body: "Waiting for your approval", Prompt: prompt})
	ps.wait(t, 2)
	_ = json.Unmarshal(b.decrypt(t, ps.got[1]), &a)
	if a.ID != "a1" || a.Prompt == nil || len(a.Prompt.Options) != 2 || a.Prompt.FP != prompt.FP {
		t.Fatalf("alert %+v", a)
	}
	if a.HostID != HostIdentity(s.PublicKey()) || a.Epoch != s.epoch || a.SessionID != "stable" || a.RunID != "run" || !strings.HasPrefix(a.Title, "Alpha · ") {
		t.Fatalf("notification lost device/run identity: %+v", a)
	}

	// A visible list alone does not suppress a session notification.
	p.say(t, map[string]any{"t": "visible", "on": true})
	time.Sleep(200 * time.Millisecond)
	s.Alert(Alert{ID: "a1", Title: "x", Body: "y"})
	time.Sleep(300 * time.Millisecond)
	ps.mu.Lock()
	if len(ps.got) != 3 {
		t.Fatalf("visible list suppressed session: %d", len(ps.got))
	}
	ps.mu.Unlock()
	p.say(t, map[string]any{"t": "visible", "on": false})
	time.Sleep(200 * time.Millisecond)

	// A watch-only device gets the alert without its menu.
	_ = s.SetRole(p.welcome.Device, RoleWatch)
	s.Alert(Alert{ID: "a1", Title: "x", Body: "y", Prompt: prompt})
	ps.wait(t, 4)
	a = Alert{}
	_ = json.Unmarshal(b.decrypt(t, ps.got[3]), &a)
	if a.Prompt != nil {
		t.Fatalf("watch-only alert has buttons %+v", a)
	}

	// The browser dropped the subscription: it is forgotten.
	ps.mu.Lock()
	ps.status = 410
	ps.mu.Unlock()
	s.Alert(Alert{ID: "a1", Title: "x", Body: "y"})
	waitFor(t, func() bool { return s.Devices()[0].Push == nil })
	if s.PushError(p.welcome.Device) == "" {
		t.Fatal("no error kept")
	}

	// A bad subscription is refused.
	p.say(t, map[string]any{"t": "push", "sub": &PushSub{Endpoint: "http://insecure.example/x", P256dh: "x", Auth: "y"}})
	if m := until(t, p, "error"); m["error"] != "bad endpoint" {
		t.Fatalf("bad sub %v", m)
	}
}

// checkVAPID verifies the Authorization header: a JWT for the push
// service's origin, signed with the server's key.
func checkVAPID(t *testing.T, s *Server, header, endpoint string) {
	t.Helper()
	rest, ok := strings.CutPrefix(header, "vapid t=")
	jwt, k, ok2 := strings.Cut(rest, ", k=")
	if !ok || !ok2 || k != s.vapidPublic() {
		t.Fatalf("header %q", header)
	}
	parts := strings.Split(jwt, ".")
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	_ = json.Unmarshal(unb64(t, parts[1]), &claims)
	if claims.Aud != endpoint || claims.Sub != "https://pc.tailnet.ts.net" || claims.Exp < time.Now().Unix() {
		t.Fatalf("claims %+v", claims)
	}
	sig := unb64(t, parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, sv := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&s.vapid.PublicKey, digest[:], r, sv) {
		t.Fatal("bad signature")
	}
}

func TestWatchOnlyAndAnswers(t *testing.T) {
	s, p, h := pairedPhone(t)
	h.screen = "Do you want to proceed?\n❯ 1. Yes\n  2. No\n"

	// The menu the agent shows, then an answer to it.
	p.say(t, map[string]string{"t": "prompt", "id": "local"})
	m := until(t, p, "prompt")
	pr := m["prompt"].(map[string]any)
	fp := pr["fp"].(string)
	if len(pr["options"].([]any)) != 2 {
		t.Fatalf("prompt %v", m)
	}
	p.say(t, map[string]string{"t": "answer", "id": "local", "key": "2", "fp": fp})
	if m := until(t, p, "answered"); m["key"] != "2" {
		t.Fatalf("answered %v", m)
	}
	// The screen moved on, to another question: an answer to the old menu
	// is not typed.
	h.mu.Lock()
	h.screen = "Run npm test?\n❯ 1. Yes\n  2. No\n"
	h.mu.Unlock()
	p.say(t, map[string]string{"t": "answer", "id": "local", "key": "1", "fp": fp})
	if m := until(t, p, "error"); m["code"] != "changed" {
		t.Fatalf("stale answer %v", m)
	}
	h.mu.Lock()
	if len(h.typed) != 1 || h.typed[0] != "local:2" {
		t.Fatalf("typed %v", h.typed)
	}
	h.mu.Unlock()

	// Made watch-only while connected: told at once, and nothing it sends
	// is typed.
	if err := s.SetRole(p.welcome.Device, RoleWatch); err != nil {
		t.Fatal(err)
	}
	if m := until(t, p, "role"); m["role"] != RoleWatch {
		t.Fatalf("role %v", m)
	}
	for _, req := range []map[string]string{
		{"t": "input", "id": "local", "data": "x"},
		{"t": "paste", "id": "local", "data": "x"},
		{"t": "answer", "id": "local", "key": "1", "fp": fp},
	} {
		p.say(t, req)
		if m := until(t, p, "error"); m["code"] != "watch_only" {
			t.Fatalf("%v: %v", req, m)
		}
	}
	h.mu.Lock()
	if len(h.typed) != 1 {
		t.Fatalf("a watcher typed %v", h.typed)
	}
	h.mu.Unlock()

	// A code made for watching pairs a watch-only device.
	s.SetPairRole(RoleWatch)
	code, _ := s.Code()
	q, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code})
	if err != nil || q.welcome.Role != RoleWatch {
		t.Fatalf("watch pairing %+v %v", q, err)
	}
	// Changing the role spends the code made for the other one.
	s.SetPairRole("")
	if fresh, _ := s.Code(); fresh == code {
		t.Fatal("code kept across roles")
	}
}
