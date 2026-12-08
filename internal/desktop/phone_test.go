package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/coder/websocket"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/flynn/noise"
)

// testPhone pairs with Carrel as the page does, and reads what it sends.
func togglePhoneAccess(t *testing.T, tt *ui.Tester) {
	t.Helper()
	switchEl, ok := tt.AccessByRole(ui.RoleSwitch, T("Allow device access"))
	if !ok {
		t.Fatal("device access switch missing")
	}
	tt.ClickAt(ui.Point{X: switchEl.Bounds.X + switchEl.Bounds.W/2, Y: switchEl.Bounds.Y + switchEl.Bounds.H/2})
}

type testPhone struct {
	ws      *websocket.Conn
	send    *noise.CipherState
	recv    *noise.CipherState
	welcome map[string]any
}

func pairPhone(t *testing.T, addr string, serverKey []byte, code string) *testPhone {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://"+addr+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := noise.DH25519.GenerateKeypair(rand.Reader)
	suite := noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)
	hs, _ := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeIK, Initiator: true, StaticKeypair: key, PeerStatic: serverKey, Prologue: []byte(remote.Prologue)})
	msg, _, _, _ := hs.WriteMessage(nil, []byte(`{"v":1,"code":"`+code+`","label":"Test phone"}`))
	if err := ws.Write(ctx, websocket.MessageBinary, msg); err != nil {
		t.Fatal(err)
	}
	_, answer, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	payload, send, recv, err := hs.ReadMessage(nil, answer)
	if err != nil {
		t.Fatal(err)
	}
	p := &testPhone{ws: ws, send: send, recv: recv}
	_ = json.Unmarshal(payload, &p.welcome)
	if p.welcome["error"] != nil {
		t.Fatalf("refused: %v", p.welcome)
	}
	return p
}

func (p *testPhone) next(t *testing.T) (remote.Board, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, sealed, err := p.ws.Read(ctx)
	if err != nil {
		return remote.Board{}, err
	}
	plain, err := p.recv.Decrypt(nil, nil, sealed)
	if err != nil {
		t.Fatal(err)
	}
	var b remote.Board
	if err := json.Unmarshal(plain[1:], &b); err != nil {
		t.Fatal(err)
	}
	return b, nil
}

func TestPhoneAccess(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	a.alertDelay = 0
	a.alertFn = func(string, string, string) {}
	p := workspace.Project{ID: workspace.ID(), Name: "alpha", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Claude Code", Name: "修复登录"})
	term, err := terminal.New(terminal.Options{Conn: &historyConn{done: make(chan struct{})}, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	a.live[id] = &liveSession{Running: true, Created: time.Now(), Term: term}
	t.Cleanup(func() {
		clear(a.live)
		_ = term.Close()
	})

	tt := newTester(t, a.view, 1300, 1000)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Advance(time.Second)
	click(t, tt, T("Device access"))
	togglePhoneAccess(t, tt)
	if !a.state.Phone.On || !a.phoneRunning() {
		t.Fatalf("phone access did not start: %q", a.phone.err)
	}
	click(t, tt, "配对手机")
	srv := a.phone.srv
	code, _ := srv.Code()
	if !tt.HasText(code[:3]+" "+code[3:]) || a.phone.qr == nil {
		t.Fatal("no code or QR code shown")
	}
	if link := srv.Link(a.phoneBase()); !strings.Contains(link, "#c="+code) && !strings.Contains(link, "&c="+code) {
		t.Fatalf("link %s", link)
	}

	// Watch only: a new code, which pairs a phone that only watches.
	settle(tt, "仅查看")
	click(t, tt, "仅查看")
	if srv.PairRole() != remote.RoleWatch {
		t.Fatal("pairing role not set")
	}
	publishFrame(tt)
	if again, _ := srv.Code(); again == code {
		t.Fatal("the code made to answer still pairs")
	} else {
		code = again
	}
	phone := pairPhone(t, srv.Addr(), srv.PublicKey(), code)
	if phone.welcome["device"] == "" || phone.welcome["role"] != remote.RoleWatch || phone.welcome["vapid"] == "" {
		t.Fatalf("welcome %v", phone.welcome)
	}
	if b, err := phone.next(t); err != nil || len(b.Agents) != 1 || b.Agents[0].Group != groupIdle {
		t.Fatalf("first board %+v %v", b, err)
	}
	// The agent asks for approval: the phone hears of it.
	a.setStatus(id, a.live[id], agentStatus{State: "blocked", Kind: "permission"})
	publishFrame(tt)
	b, err := phone.next(t)
	if err != nil || len(b.Agents) != 1 || b.Agents[0].Group != groupNeedsYou || b.Agents[0].Status != "等待你的确认" || b.Agents[0].Project != "alpha" {
		t.Fatalf("board %+v %v", b, err)
	}

	// The device is listed as connected; removing it closes its connection.
	for end := time.Now().Add(3 * time.Second); !tt.HasText("已连接") && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		publishFrame(tt)
	}
	if !tt.HasText("Test phone") || !tt.HasText("已连接") {
		t.Fatal("device not listed")
	}
	if dir := os.Getenv("CARREL_SHOTS"); dir != "" {
		tt.Advance(time.Second)
		shot(t, tt, filepath.Join(dir, "phone-settings.png"))
	}
	// herdr-core's status, read as Settings opened, may still come and
	// move the dialog: click once it rests.
	settle(tt, "移除")
	click(t, tt, "移除")
	if _, err := phone.next(t); websocket.CloseStatus(err) != 4403 {
		t.Fatalf("removed phone: %v", err)
	}
	if len(srv.Devices()) != 0 {
		t.Fatal("device kept")
	}

	togglePhoneAccess(t, tt)
	if a.state.Phone.On || a.phoneRunning() {
		t.Fatal("phone access did not stop")
	}
}

// BenchmarkSyncPhone is what phone access adds to a frame while on: the
// board of 100 running agents, made and compared with the last sent.
func BenchmarkSyncPhone(b *testing.B) {
	store, state, err := workspace.OpenStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	a := newApp(store, state)
	defer a.shutdown()
	a.phone.listen = "127.0.0.1:0"
	p := workspace.Project{ID: workspace.ID(), Name: "alpha", Root: b.TempDir()}
	a.state.Projects = []workspace.Project{p}
	for i := range 100 {
		id := workspace.ID()
		a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Claude Code", Name: "task " + strconv.Itoa(i)})
		a.live[id] = &liveSession{Running: true, Created: time.Now(), Status: agentStatus{State: "working", Since: time.Now()}}
	}
	defer clear(a.live)
	a.startPhone()
	if !a.phoneRunning() {
		b.Fatal(a.phone.err)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for range b.N {
		a.syncPhone()
	}
}

func (p *testPhone) say(t *testing.T, m any) {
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

// listen reads what Carrel sends the phone, on a goroutine of its own.
func (p *testPhone) listen() <-chan map[string]any {
	ch := make(chan map[string]any, 64)
	go func() {
		defer close(ch)
		for {
			_, sealed, err := p.ws.Read(context.Background())
			if err != nil {
				return
			}
			plain, err := p.recv.Decrypt(nil, nil, sealed)
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(plain[1:], &m) == nil {
				ch <- m
			}
		}
	}()
	return ch
}

// awaitPhone runs the window while it waits for a message of type typ: the
// app answers the phone on the window's thread.
func awaitPhone(t *testing.T, tt *ui.Tester, msgs <-chan map[string]any, typ string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		select {
		case m, ok := <-msgs:
			if !ok {
				t.Fatalf("connection closed waiting for %s", typ)
			}
			if m["t"] == typ {
				return m
			}
		case <-time.After(15 * time.Millisecond):
		}
	}
	t.Fatalf("no %s", typ)
	return nil
}

// echoConn is a terminal's program that shows what is typed.
type echoConn struct {
	onWrite func([]byte)
	mu      sync.Mutex
	typed   strings.Builder
	out     chan []byte
	done    chan struct{}
}

func (c *echoConn) Read(p []byte) (int, error) {
	select {
	case b := <-c.out:
		return copy(p, b), nil
	case <-c.done:
		return 0, io.EOF
	}
}

func (c *echoConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.typed.Write(p)
	c.mu.Unlock()
	if c.onWrite != nil {
		c.onWrite(p)
	}
	select {
	case c.out <- bytes.ReplaceAll(p, []byte("\r"), []byte("\r\n")):
	case <-c.done:
	}
	return len(p), nil
}

func (c *echoConn) Close() error {
	select {
	case <-c.done:
	default:
		close(c.done)
	}
	return nil
}

// TestPhoneReadsAndAnswersAnAgent: the phone opens an agent's conversation
// from its transcript, types into its terminal, and reads its screen.
func TestPhoneReadsAndAnswersAnAgent(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.phone.listen = "127.0.0.1:0"
	p := workspace.Project{ID: workspace.ID(), Name: "alpha", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	path := filepath.Join(t.TempDir(), "pi.jsonl")
	_ = os.WriteFile(path, []byte(`{"type":"session","id":"p1","timestamp":"2026-11-13T01:46:34Z","cwd":"E:\x"}
{"type":"message","timestamp":"2026-11-13T01:47:05Z","message":{"role":"user","content":[{"type":"text","text":"整理文档"}]}}
`), 0o600)
	sid := workspace.ID()
	a.state.Sessions = append(a.state.Sessions, workspace.Session{ID: sid, ProjectID: p.ID, Agent: "Pi", SourcePath: path})
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Pi", Name: "整理文档"})
	conn := &echoConn{out: make(chan []byte, 16), done: make(chan struct{})}
	term, err := terminal.New(terminal.Options{Conn: conn, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	conn.out <- []byte("Do you want to proceed?\r\n❯ 1. Yes\r\n  2. No\r\n")
	a.live[id] = &liveSession{Running: true, Created: time.Now(), Term: term, SessionID: sid}
	t.Cleanup(func() {
		clear(a.live)
		_ = term.Close()
	})
	tt := newTester(t, a.view, 1200, 800)
	a.state.Phone.On = true
	a.startPhone()
	if !a.phoneRunning() {
		t.Fatal(a.phone.err)
	}
	code, _ := a.phone.srv.Code()
	phone := pairPhone(t, a.phone.srv.Addr(), a.phone.srv.PublicKey(), code)
	msgs := phone.listen()

	phone.say(t, map[string]string{"t": "open", "id": id})
	m := awaitPhone(t, tt, msgs, "chat")
	if entries, _ := m["entries"].([]any); m["agent"] != "Pi" || len(entries) != 1 || entries[0].(map[string]any)["text"] != "整理文档" {
		t.Fatalf("conversation %v", m)
	}

	phone.say(t, map[string]string{"t": "term", "id": id})
	m = awaitPhone(t, tt, msgs, "screen")
	if !strings.Contains(m["text"].(string), "2. No") {
		t.Fatalf("screen %q", m["text"])
	}
	phone.say(t, map[string]string{"t": "input", "id": id, "data": "1\r"})
	m = awaitPhone(t, tt, msgs, "screen")
	conn.mu.Lock()
	typed := conn.typed.String()
	conn.mu.Unlock()
	if typed != "1\r" || !strings.HasSuffix(m["text"].(string), "1") {
		t.Fatalf("typed %q, screen %q", typed, m["text"])
	}

	// A terminal that ended answers with an error.
	phone.say(t, map[string]string{"t": "input", "id": "nobody", "data": "x"})
	if m := awaitPhone(t, tt, msgs, "error"); m["error"] != "这个终端已结束" {
		t.Fatalf("error %v", m)
	}
}

// settle runs the window until what shows label stays put for a while.
func settle(tt *ui.Tester, label string) {
	last, _ := tt.Find(label)
	still := 0
	for end := time.Now().Add(5 * time.Second); still < 10 && time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		tt.Frame()
		r, _ := tt.Find(label)
		if r == last {
			still++
		} else {
			last, still = r, 0
		}
	}
}
