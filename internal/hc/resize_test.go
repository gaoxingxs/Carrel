package hc

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

type discardCloser struct{ io.Writer }

func (discardCloser) Close() error { return nil }

func TestStreamResizeFollowsBufferedOutput(t *testing.T) {
	c := &Client{stdin: discardCloser{io.Discard}, routes: map[uint32]*route{}}
	r := newRoute()
	var size [4]byte
	binary.LittleEndian.PutUint16(size[:], 44)
	binary.LittleEndian.PutUint16(size[2:], 36)
	r.queue = []frame{{kindData, []byte("old-width-output")}, {kindResize, size[:]}, {kindData, []byte("new-width-output")}}
	r.ended = true
	c.routes[1] = r
	s := &Stream{c: c, channel: 1, rt: r}
	var old, next bytes.Buffer
	resized := false
	for {
		buf := make([]byte, 3) // exercise partial reads across the resize boundary
		n, err := s.ReadResized(buf, func(size Size) {
			if old.String() != "old-width-output" || size.Cols != 44 || size.Rows != 36 {
				t.Fatalf("early/wrong resize: %q %+v", old.String(), size)
			}
			resized = true
		})
		if resized {
			next.Write(buf[:n])
		} else {
			old.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if !resized || next.String() != "new-width-output" {
		t.Fatalf("missing output/resize: %q %v", next.String(), resized)
	}
}
