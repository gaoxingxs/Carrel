package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/flynn/noise"
)

func TestClientFinalStateBeforeEOF(t *testing.T) {
	for range 100 {
		ctx, cancel := context.WithCancel(context.Background())
		c := &Client{ctx: ctx, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
		result := make(chan error, 1)
		go func() {
			e, err := c.Next(ctx)
			if err == nil && e.State != ConnectionRevoked {
				err = errors.New("final connection state was lost")
			}
			result <- err
		}()
		c.transition(ConnectionRevoked, nil, nil)
		close(c.done)
		if err := <-result; err != nil {
			cancel()
			t.Fatal(err)
		}
		if _, err := c.Next(ctx); !errors.Is(err, io.EOF) {
			t.Fatalf("after final state: %v", err)
		}
		cancel()
	}
}

func clientForTest(t *testing.T, s *Server, code string) *Client {
	t.Helper()
	c, err := NewClient(context.Background(), ClientOptions{Target: Target{Endpoint: "http://" + s.Addr(), PublicKey: s.PublicKey()}, Identity: newDeviceKey(t), Code: code, Label: "native test", timing: clientTiming{retryMin: 10 * time.Millisecond, retryMax: 30 * time.Millisecond, ping: 30 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		select {
		case <-c.Done():
		case <-time.After(2 * time.Second):
			t.Error("client did not stop")
		}
	})
	return c
}

func clientState(t *testing.T, c *Client, state ConnectionState) ClientEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		e, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", state, err)
		}
		if e.State == state {
			return e
		}
	}
}

func clientMessage(t *testing.T, c *Client, typ string) ClientEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		e, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		var head struct {
			T string `json:"t"`
		}
		if json.Unmarshal(e.Message, &head) == nil && head.T == typ {
			return e
		}
	}
}

func TestClientPairingCapabilitiesAndFragmentedMessages(t *testing.T) {
	s, _ := start(t)
	h := &directoryTestHost{entries: []DirectoryEntry{{Kind: "session", ID: "a1", State: "running"}}}
	s.SetHost(h)
	code, _ := s.Code()
	c := clientForTest(t, s, code)
	online := clientState(t, c, ConnectionOnline)
	if online.Welcome.HostID != HostIdentity(s.PublicKey()) || online.HostID != online.Welcome.HostID || len(online.Welcome.Capabilities) == 0 {
		t.Fatal("missing authenticated identity")
	}
	if err := c.Send(context.Background(), online.Generation, Request{T: "directory"}); err != nil {
		t.Fatal(err)
	}
	page := clientMessage(t, c, "directory")
	if page.Generation != online.Generation || !c.Current(page.Generation) {
		t.Fatal("unscoped event")
	}
	// Escaped JSON crosses the Noise frame limit although the actual input
	// stays within the terminal's 64 KiB bound.
	input := strings.Repeat("\n", 40000)
	if err := c.Send(context.Background(), online.Generation, Request{T: "input", ID: "a1", Data: input}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return len(h.typed) == 1 })
	h.mu.Lock()
	got := h.typed[0]
	h.mu.Unlock()
	if got != "a1:"+input {
		t.Fatal("fragmented input corrupted")
	}
	data, _ := json.Marshal(map[string]string{"t": "large", "data": strings.Repeat("中文", 40000)})
	s.mu.Lock()
	var peers []*peer
	for p := range s.peers {
		peers = append(peers, p)
	}
	s.mu.Unlock()
	for _, p := range peers {
		p.push(data)
	}
	e := clientMessage(t, c, "large")
	if string(e.Message) != string(data) {
		t.Fatal("fragmented output corrupted")
	}
}

func TestClientReconnectInvalidatesEventsAndNeverReplaysInput(t *testing.T) {
	s, _ := start(t)
	h := &fakeHost{}
	s.SetHost(h)
	code, _ := s.Code()
	c := clientForTest(t, s, code)
	first := clientState(t, c, ConnectionOnline)
	address := s.Addr()
	s.Stop()
	clientState(t, c, ConnectionOffline)
	if c.Current(first.Generation) {
		t.Fatal("queued callback from old connection is still current")
	}
	if err := c.Send(context.Background(), first.Generation, Request{T: "input", ID: "a1", Data: "stale"}); !errors.Is(err, ErrStaleConnection) {
		t.Fatalf("stale input: %v", err)
	}
	if err := s.Start(address, nil); err != nil {
		t.Fatal(err)
	}
	next := clientState(t, c, ConnectionOnline)
	if next.Generation == first.Generation || next.Welcome.ServerEpoch == first.Welcome.ServerEpoch || next.Welcome.Device != first.Welcome.Device {
		t.Fatal("reconnect did not preserve authorization and replace runtime")
	}
	if err := c.Send(context.Background(), first.Generation, Request{T: "input", ID: "a1", Data: "stale"}); !errors.Is(err, ErrStaleConnection) {
		t.Fatal("old event sent through new link")
	}
	if err := c.Send(context.Background(), next.Generation, Request{T: "input", ID: "a1", Data: "current"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return len(h.typed) == 1 })
	h.mu.Lock()
	got := append([]string(nil), h.typed...)
	h.mu.Unlock()
	if len(got) != 1 || got[0] != "a1:current" {
		t.Fatalf("replayed input: %v", got)
	}
	c.Close()
	select {
	case <-c.Done():
	case <-time.After(time.Second):
		t.Fatal("retry/read loop leaked")
	}
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.peers) == 0 })
	if c.Current(next.Generation) {
		t.Fatal("closed client accepted callback")
	}
}

func TestClientStopsOnIdentityChangeAndRevocation(t *testing.T) {
	for _, change := range []string{"identity", "revocation", "unpaired"} {
		t.Run(change, func(t *testing.T) {
			s, _ := start(t)
			code, _ := s.Code()
			if change == "unpaired" {
				code = ""
			}
			c := clientForTest(t, s, code)
			if change == "unpaired" {
				clientState(t, c, ConnectionUnpaired)
			} else {
				first := clientState(t, c, ConnectionOnline)
				if change == "revocation" {
					if err := s.Remove(first.Welcome.Device); err != nil {
						t.Fatal(err)
					}
					clientState(t, c, ConnectionRevoked)
				} else {
					address := s.Addr()
					s.Stop()
					other, err := Open(t.TempDir(), nil)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(other.Stop)
					if err := other.Start(address, nil); err != nil {
						t.Fatal(err)
					}
					clientState(t, c, ConnectionIdentityChanged)
				}
				if c.Current(first.Generation) {
					t.Fatal("previous identity callback accepted")
				}
			}
			select {
			case <-c.Done():
			case <-time.After(time.Second):
				t.Fatal("permanent rejection kept retrying")
			}
		})
	}
}

func TestClientConcurrentSendsAndCancellation(t *testing.T) {
	s, _ := start(t)
	h := &fakeHost{}
	s.SetHost(h)
	code, _ := s.Code()
	c := clientForTest(t, s, code)
	e := clientState(t, c, ConnectionOnline)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if err := c.Send(context.Background(), e.Generation, Request{T: "input", ID: "a1", Data: "one"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	waitFor(t, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return len(h.typed) == 12 })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Send(ctx, e.Generation, Request{T: "input", ID: "a1", Data: "cancelled"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := c.Send(context.Background(), e.Generation, Request{T: "input", HostID: "another-device", ID: "a1", Data: "wrong target"}); !errors.Is(err, ErrStaleConnection) {
		t.Fatal(err)
	}
}

func TestClientBoundsQueueAndInvalidatesSlowOutput(t *testing.T) {
	s, _ := start(t)
	code, _ := s.Code()
	c := clientForTest(t, s, code)
	e := clientState(t, c, ConnectionOnline)
	c.mu.Lock()
	l := c.link
	c.mu.Unlock()
	data := make([]byte, 1<<20)
	for range 8 {
		if err := c.message(l, e.Generation, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.message(l, e.Generation, []byte("overflow")); !errors.Is(err, ErrSlowConsumer) {
		t.Fatal(err)
	}
	c.transition(ConnectionOffline, nil, ErrSlowConsumer)
	if c.Current(e.Generation) {
		t.Fatal("slow output is still current")
	}
	c.mu.Lock()
	n, bytes := len(c.events), c.queuedBytes
	c.mu.Unlock()
	if n != 1 || bytes != 0 {
		t.Fatal("old output retained after disconnect")
	}
}

// legacyResponder intentionally omits every extension and does not use the
// new Server. It verifies the production client against the old wire shape.
func legacyResponder(t *testing.T) (string, noise.DHKey) {
	t.Helper()
	key := newDeviceKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		_, msg, err := ws.Read(ctx)
		if err != nil {
			return
		}
		hs, _ := noise.NewHandshakeState(noise.Config{CipherSuite: suite, Pattern: noise.HandshakeIK, StaticKeypair: key, Prologue: []byte(Prologue)})
		if _, _, _, err = hs.ReadMessage(nil, msg); err != nil {
			return
		}
		answer, fromClient, toClient, err := hs.WriteMessage(nil, []byte(`{"v":1,"device":"legacy","name":"Old Carrel"}`))
		if err != nil {
			return
		}
		if err = ws.Write(ctx, websocket.MessageBinary, answer); err != nil {
			return
		}
		for {
			_, sealed, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if _, err = fromClient.Decrypt(nil, nil, sealed); err != nil {
				return
			}
			pong, _ := toClient.Encrypt(nil, nil, append([]byte{0}, []byte(`{"t":"pong"}`)...))
			if ws.Write(ctx, websocket.MessageBinary, pong) != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, key
}

func TestClientLegacyTargetAndRedirectRejection(t *testing.T) {
	address, key := legacyResponder(t)
	c, err := NewClient(context.Background(), ClientOptions{Target: Target{Endpoint: address, PublicKey: key.Public}, Identity: newDeviceKey(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	e := clientState(t, c, ConnectionOnline)
	if len(e.Welcome.Capabilities) != 0 || e.Welcome.ServerEpoch != "" || e.HostID != HostIdentity(key.Public) {
		t.Fatal("invented capabilities for old target")
	}
	if err := c.Send(context.Background(), e.Generation, Request{T: "operate", Operation: &Operation{Action: "stop"}}); !errors.Is(err, ErrUnsupportedCapability) {
		t.Fatal("sent an unsupported operation to an old target")
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, address+"/ws", http.StatusFound) }))
	t.Cleanup(redirect.Close)
	other, err := NewClient(context.Background(), ClientOptions{Target: Target{Endpoint: redirect.URL, PublicKey: key.Public}, Identity: newDeviceKey(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	clientState(t, other, ConnectionRefused)
	select {
	case <-other.Done():
	case <-time.After(time.Second):
		t.Fatal("redirect retried")
	}
}
