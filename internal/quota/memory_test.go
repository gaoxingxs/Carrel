package quota

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

type fakeMemory struct {
	blocks map[uint64][]byte
	mutate func(uint64)
}

func (m fakeMemory) Read(addr uint64, n int) ([]byte, error) {
	if m.mutate != nil {
		m.mutate(addr)
	}
	for p, b := range m.blocks {
		if addr >= p && addr+uint64(n) <= p+uint64(len(b)) {
			return append([]byte(nil), b[addr-p:addr-p+uint64(n)]...), nil
		}
	}
	return nil, errLayout
}
func put(b []byte, off int, n uint64) { binary.LittleEndian.PutUint64(b[off:], n) }
func memoryFixture() (fakeMemory, uint64, uint64, time.Time) {
	base, cache := uint64(0x140000000), uint64(0x10000)
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	m := fakeMemory{blocks: map[uint64][]byte{}}
	block := func(p uint64, n int) []byte { b := make([]byte, n); m.blocks[p] = b; return b }
	head := block(cache, 64)
	put(head, 0, base+cacheNameRVA)
	put(head, 8, 24)
	put(head, 16, 0x11000)
	put(head, 48, cacheTTL)
	e := block(0x11000, 32)
	put(e, 0, 0x12000)
	put(e, 16, uint64(now.Unix()+62135596800))
	r := block(0x12000, 56)
	put(r, 8, 0x13000)
	put(r, 16, 1)
	put(r, 24, 1)
	put(block(0x13000, 8), 0, 0x14000)
	b := block(0x14000, 104)
	for _, v := range []struct {
		off int
		p   uint64
		s   string
	}{{8, 0x15000, "bucket"}, {24, 0x16000, "Gemini"}, {56, 0x17000, "5h"}} {
		put(b, v.off, v.p)
		put(b, v.off+8, uint64(len(v.s)))
		m.blocks[v.p] = []byte(v.s)
	}
	put(b, 72, base+fractionItabRVA)
	put(b, 80, 0x18000)
	binary.LittleEndian.PutUint32(block(0x18000, 4), math.Float32bits(.75))
	put(b, 96, 0x19000)
	put(block(0x19000, 24), 8, uint64(now.Add(time.Hour).Unix()))
	return m, cache, base, now
}
func TestReadSnapshotValidation(t *testing.T) {
	m, cache, base, now := memoryFixture()
	s, err := readSnapshot(m, cache, base, now)
	if err != nil || len(s.Buckets) != 1 || s.Buckets[0].Remaining != .75 || !s.CachedAt.Equal(now) {
		t.Fatalf("%+v %v", s, err)
	}
	for _, test := range []struct {
		name    string
		corrupt func(fakeMemory)
	}{
		{"ttl", func(m fakeMemory) { put(m.blocks[cache], 48, 1) }},
		{"slice", func(m fakeMemory) { put(m.blocks[0x12000], 16, 100000) }},
		{"string", func(m fakeMemory) { put(m.blocks[0x14000], 16, 1000) }},
		{"oneof", func(m fakeMemory) { put(m.blocks[0x14000], 72, base+1) }},
		{"nan", func(m fakeMemory) {
			binary.LittleEndian.PutUint32(m.blocks[0x18000], math.Float32bits(float32(math.NaN())))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			m, c, b, n := memoryFixture()
			test.corrupt(m)
			if _, err := readSnapshot(m, c, b, n); err == nil {
				t.Fatal("corruption accepted")
			}
		})
	}
	reads := 0
	m.mutate = func(addr uint64) {
		if addr == cache+16 {
			reads++
			put(m.blocks[cache], 16, 0x22000)
		}
	}
	if _, err = readSnapshot(m, cache, base, now); err == nil || reads == 0 {
		t.Fatal("cache race accepted")
	}
}
