package remote

import (
	"context"
	"testing"
	"time"
)

func TestSlowContentViewerDoesNotBlockOtherClients(t *testing.T) {
	_, normal, host := pairedPhone(t)
	defer normal.ws.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Freeze one viewer's transport consumer. Its own producer reaches the
	// bounded queue, without acquiring a shared host or server lock.
	slow := &peer{ctx: ctx, out: make(chan []byte, queueSize)}
	for range queueSize {
		if !slow.deliver(ctx, map[string]any{"t": "out", "data": make([]byte, 48<<10)}) {
			t.Fatal("early cancellation")
		}
	}
	done := make(chan bool, 1)
	go func() { done <- slow.deliver(ctx, map[string]any{"t": "out", "data": "blocked"}) }()
	for range 10 {
		normal.say(t, request{T: "input", ID: "a1", Data: "normal"})
		normal.say(t, request{T: "ping"})
		until(t, normal, "pong")
	}
	if err := host.Type("a1", []byte("local")); err != nil {
		t.Fatal(err)
	}
	if len(slow.out) != queueSize {
		t.Fatal("unbounded queue")
	}
	select {
	case <-done:
		t.Fatal("slow viewer did not apply backpressure")
	default:
	}
	cancel()
	select {
	case delivered := <-done:
		if delivered {
			t.Fatal("cancelled stream delivered")
		}
	case <-time.After(time.Second):
		t.Fatal("detach did not release producer")
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.typed) != 11 {
		t.Fatalf("normal or local input blocked: %v", host.typed)
	}
}
