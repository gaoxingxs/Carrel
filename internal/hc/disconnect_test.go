package hc

import (
	"bufio"
	"bytes"
	"io"
	"sync"
	"testing"
	"time"
)

func TestDisconnectConcurrentStreamCleanup(t *testing.T) {
	for range 20 {
		c := &Client{routes: map[uint32]*route{}, calls: map[uint64]chan reply{}, done: make(chan struct{})}
		var wg sync.WaitGroup
		for channel := uint32(1); channel <= 128; channel++ {
			s := &Stream{c: c, channel: channel, rt: c.route(channel)}
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.next(); err != io.EOF {
					t.Errorf("disconnect: %v", err)
				}
			}()
		}
		go c.read(bufio.NewReader(bytes.NewReader(nil)))
		finished := make(chan struct{})
		go func() { wg.Wait(); close(finished) }()
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Fatal("disconnected readers stuck")
		}
		<-c.Done()
		// A late attach acknowledgement after disconnect cannot introduce a
		// route which waits forever for bytes that can no longer arrive.
		s := &Stream{c: c, channel: 1000, rt: c.route(1000)}
		if _, err := s.next(); err != io.EOF {
			t.Fatal(err)
		}
		c.mu.Lock()
		left := len(c.routes)
		c.mu.Unlock()
		if left != 0 {
			t.Fatalf("retained %d dead routes", left)
		}
	}
}
