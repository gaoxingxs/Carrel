package remote

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

// phone is a test client: Noise IK's initiator over a WebSocket, as the
// page is.
type phone struct {
	ws         *websocket.Conn
	send, recv *noise.CipherState
	welcome    welcome
}

func newDeviceKey(t *testing.T) noise.DHKey {
	t.Helper()
	k, err := noise.DH25519.GenerateKeypair(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func dial(t *testing.T, s *Server, serverKey []byte, key noise.DHKey, h hello) (*phone, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://"+s.Addr()+"/ws", nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(1 << 22)
	hs, err := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeIK, Initiator: true, StaticKeypair: key, PeerStatic: serverKey, Prologue: []byte(Prologue)})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(h)
	msg, _, _, err := hs.WriteMessage(nil, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, msg); err != nil {
		return nil, err
	}
	_, answer, err := ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	payload, send, recv, err := hs.ReadMessage(nil, answer)
	if err != nil {
		return nil, err
	}
	p := &phone{ws: ws, send: send, recv: recv}
	if err := json.Unmarshal(payload, &p.welcome); err != nil {
		return nil, err
	}
	if p.welcome.Error != "" {
		return p, errors.New(p.welcome.Error)
	}
	return p, nil
}

func (p *phone) next(t *testing.T) (map[string]any, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var whole []byte
	for {
		_, sealed, err := p.ws.Read(ctx)
		if err != nil {
			return nil, err
		}
		plain, err := p.recv.Decrypt(nil, nil, sealed)
		if err != nil {
			t.Fatal(err)
		}
		whole = append(whole, plain[1:]...)
		if plain[0] == 0 {
			break
		}
	}
	var m map[string]any
	if err := json.Unmarshal(whole, &m); err != nil {
		t.Fatal(err)
	}
	return m, nil
}

func (p *phone) say(t *testing.T, m any) {
	t.Helper()
	data, _ := json.Marshal(m)
	sealed, err := p.send.Encrypt(nil, nil, append([]byte{0}, data...))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ws.Write(context.Background(), websocket.MessageBinary, sealed); err != nil {
		t.Fatal(err)
	}
}

func start(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s, dir
}

func TestPairThenBoard(t *testing.T) {
	s, dir := start(t)
	s.SetInfo(Info{Name: "desk", Lang: "zh"})
	s.SetBoard(Board{Agents: []Agent{{ID: "t1", Name: "fix tests", Agent: "Claude Code", Group: 1, State: "working"}}})
	code, _ := s.Code()
	key := newDeviceKey(t)
	p, err := dial(t, s, s.PublicKey(), key, hello{V: 1, Code: code, Label: "iPhone · Safari"})
	if err != nil {
		t.Fatal(err)
	}
	if p.welcome.Device == "" || p.welcome.Name != "desk" || p.welcome.Lang != "zh" {
		t.Fatalf("welcome %+v", p.welcome)
	}
	m, err := p.next(t)
	if err != nil || m["t"] != "board" || len(m["agents"].([]any)) != 1 {
		t.Fatalf("first message %v %v", m, err)
	}
	if d := s.Devices(); len(d) != 1 || d[0].Label != "iPhone · Safari" {
		t.Fatalf("devices %+v", d)
	}
	// With unchanged agents, a theme-only update must still reach an open
	// phone through the encrypted board stream.
	b := s.boardValue
	b.TerminalTheme = TerminalTheme{Background: "#101010", Foreground: "#eeeeee"}
	b.TerminalTheme.Palette[7] = "#cccccc"
	s.SetBoard(b)
	if m, err := p.next(t); err != nil {
		t.Fatal(err)
	} else if theme, ok := m["terminalTheme"].(map[string]any); !ok || theme["background"] != "#101010" || theme["palette"].([]any)[7] != "#cccccc" {
		t.Fatalf("theme was not sent: %v", m)
	}
	s.SetBoard(Board{})
	if m, _ := p.next(t); m["t"] != "board" || len(m["agents"].([]any)) != 0 {
		t.Fatalf("new board %v", m)
	}
	// The same board again sends nothing; a ping is answered.
	s.SetBoard(Board{})
	p.say(t, map[string]string{"t": "ping"})
	if m, _ := p.next(t); m["t"] != "pong" {
		t.Fatalf("after ping %v", m)
	}

	// The device comes back with its key alone; the code was spent.
	if _, err := dial(t, s, s.PublicKey(), key, hello{V: 1}); err != nil {
		t.Fatalf("paired device: %v", err)
	}
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code}); err == nil || err.Error() != errCodeOld {
		t.Fatalf("spent code: %v", err)
	}
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1}); err == nil || err.Error() != errNotPaired {
		t.Fatalf("stranger: %v", err)
	}

	// The key and the devices outlive the server.
	again, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.PublicKey()) != string(s.PublicKey()) || len(again.Devices()) != 1 {
		t.Fatal("key or devices not kept")
	}
}

func TestWrongCodes(t *testing.T) {
	s, _ := start(t)
	code, _ := s.Code()
	wrong := fmt.Sprintf("%06d", (atoi(code)+1)%1_000_000)
	for i := 0; i < codeTries; i++ {
		if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: wrong}); err == nil || err.Error() != errCodeWrong {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	// Five misses spend the code.
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code}); err == nil || err.Error() != errCodeOld {
		t.Fatalf("after five misses: %v", err)
	}
	// Twenty failures in ten minutes pause pairing, even with a good code.
	for i := codeTries + 1; i < failLimit; i++ {
		c, _ := s.Code()
		_, _ = dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: fmt.Sprintf("%06d", (atoi(c)+1)%1_000_000)})
	}
	code, _ = s.Code()
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code}); err == nil || err.Error() != errPaused {
		t.Fatalf("paused: %v", err)
	}
	s.mu.Lock()
	s.now = func() time.Time { return time.Now().Add(pauseFor + time.Second) }
	s.mu.Unlock()
	code, _ = s.Code()
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code}); err != nil {
		t.Fatalf("after the pause: %v", err)
	}
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

func TestCodeRunsOut(t *testing.T) {
	s, _ := start(t)
	code, until := s.Code()
	if d := time.Until(until); d < codeLife-time.Minute || d > codeLife {
		t.Fatalf("lives %v", d)
	}
	s.mu.Lock()
	s.now = func() time.Time { return time.Now().Add(codeLife + time.Second) }
	s.mu.Unlock()
	if _, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code}); err == nil || err.Error() != errCodeOld {
		t.Fatalf("old code: %v", err)
	}
	if fresh, _ := s.Code(); fresh == "" {
		t.Fatal("no new code")
	}
}

func TestRemoveAndStopClose(t *testing.T) {
	s, _ := start(t)
	var mu sync.Mutex
	changes := 0
	s.changed = func() { mu.Lock(); changes++; mu.Unlock() }
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.Connected()[p.welcome.Device] == 1 })
	if err := s.Remove(p.welcome.Device); err != nil {
		t.Fatal(err)
	}
	if _, err := p.next(t); websocket.CloseStatus(err) != closeRemoved {
		t.Fatalf("removed: %v", err)
	}
	if len(s.Devices()) != 0 {
		t.Fatal("still paired")
	}

	code, _ = s.Code()
	q, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	s.Stop()
	if _, err := q.next(t); websocket.CloseStatus(err) != closeStopped {
		t.Fatalf("stopped: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if changes == 0 {
		t.Fatal("no change told")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}

func TestAnotherComputersKey(t *testing.T) {
	s, _ := start(t)
	code, _ := s.Code()
	other := newDeviceKey(t) // a key that is not this server's
	_, err := dial(t, s, other.Public, newDeviceKey(t), hello{V: 1, Code: code})
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("got %v", err)
	}
	if len(s.Devices()) != 0 {
		t.Fatal("paired through a wrong key")
	}
}

func TestLargeMessage(t *testing.T) {
	s, _ := start(t)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	var b Board
	for i := range 2000 {
		b.Agents = append(b.Agents, Agent{ID: fmt.Sprint(i), Name: strings.Repeat("x", 60)})
	}
	s.SetBoard(b)
	m, err := p.next(t)
	if err != nil || len(m["agents"].([]any)) != 2000 {
		t.Fatalf("large board: %v", err)
	}
}

func TestWhoGetsIn(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:5": true, "[::1]:5": true, "192.168.1.9:5": true, "10.0.0.2:5": true, "172.20.1.1:5": true,
		"100.101.102.103:5": true, "[fe80::1]:5": true, "[fd7a:115c:a1e0::1]:5": true,
		"8.8.8.8:5": false, "[2001:db8::1]:5": false, "100.128.0.1:5": false,
	} {
		if allowedPeer(addr) != want {
			t.Errorf("peer %s: want %v", addr, want)
		}
	}
	s, _ := start(t)
	s.SetHosts([]string{"carrel.example.com"})
	for host, want := range map[string]bool{
		"192.168.1.9:7391": true, "[fe80::1]:7391": true, "localhost:7391": true, "pc.tailnet-abc.ts.net": true,
		"carrel.example.com": true, "CARREL.example.com.": true,
		"evil.example": false, "": false, "192.168.1.9.evil.example": false,
	} {
		if s.allowedHost(host) != want {
			t.Errorf("host %q: want %v", host, want)
		}
	}
}

func TestHTTP(t *testing.T) {
	s, _ := start(t)
	get := func(path, host, origin string) *http.Response {
		req, _ := http.NewRequest("GET", "http://"+s.Addr()+path, nil)
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := get("/", "", ""); r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Security-Policy"), "script-src 'self'") || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("page: %d %v", r.StatusCode, r.Header)
	}
	for _, script := range []string{"/client.js", "/status.js"} {
		if r := get(script, "", ""); r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/javascript") {
			t.Fatalf("script %s: %d %v", script, r.StatusCode, r.Header.Get("Content-Type"))
		}
	}
	if r := get("/", "evil.example", ""); r.StatusCode != 403 {
		t.Fatalf("other host: %d", r.StatusCode)
	}
	if r := get("/../remote.go", "", ""); r.StatusCode != 404 {
		t.Fatalf("outside the page: %d", r.StatusCode)
	}
	if r := get("/ws", "", "http://evil.example"); r.StatusCode != 403 {
		t.Fatalf("other site's socket: %d", r.StatusCode)
	}
}

// TestPage runs the page's own client, under Node, against the server: the
// handshake, pairing, the board, and the device coming back by its key.
func TestPage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	s, _ := start(t)
	s.SetInfo(Info{Name: "desk"})
	s.SetBoard(Board{Agents: []Agent{{ID: "t1", Name: "review", Agent: "Codex", Group: 0, State: "blocked", Kind: "permission"}}})
	link := s.Link("http://" + s.Addr())
	u, _ := url.Parse(link)
	frag, _ := url.ParseQuery(u.Fragment)
	if k, _ := base64.RawURLEncoding.DecodeString(frag.Get("k")); string(k) != string(s.PublicKey()) {
		t.Fatalf("link %s", link)
	}
	cmd := exec.Command(node, "testdata/phone.mjs", "ws://"+s.Addr()+"/ws", frag.Get("k"), frag.Get("c"))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderr.String())
	}
	var got struct {
		Welcome, Again welcome
		Board          Board
		Pong           bool
		Wrong          string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Welcome.Name != "desk" || got.Welcome.Device == "" || got.Again.Device != got.Welcome.Device {
		t.Fatalf("welcomes %+v %+v", got.Welcome, got.Again)
	}
	if len(got.Board.Agents) != 1 || got.Board.Agents[0].Kind != "permission" || !got.Pong {
		t.Fatalf("board %+v pong %v", got.Board, got.Pong)
	}
	if got.Wrong != "handshake" {
		t.Fatalf("another key: %q", got.Wrong)
	}
	if d := s.Devices(); len(d) != 1 || d[0].Label != "node" {
		t.Fatalf("devices %+v", d)
	}
}
