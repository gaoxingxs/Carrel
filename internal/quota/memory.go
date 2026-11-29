package quota

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"time"
	"unicode/utf8"
)

var errLayout = errors.New("quota cache is unavailable or changed")

// Addresses and layouts apply only to the hash-validated Windows amd64 1.5.18
// executable. A different build must have its own independently verified profile.
const cacheNameRVA = 0x4866109
const fractionItabRVA = 0xc3cdc58
const cacheTTL = 300000000000

type memory interface {
	Read(uint64, int) ([]byte, error)
}

func u64(b []byte) uint64   { return binary.LittleEndian.Uint64(b) }
func pointer(p uint64) bool { return p >= 65536 && p < 0x0000800000000000 }

func readString(m memory, b []byte) (string, error) {
	p, n := u64(b), u64(b[8:])
	if n == 0 {
		return "", nil
	}
	if n > 512 || !pointer(p) {
		return "", errLayout
	}
	v, err := m.Read(p, int(n))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(v) {
		return "", errLayout
	}
	return string(v), nil
}
func readPointers(m memory, b []byte) ([]uint64, error) {
	p, n, capacity := u64(b), u64(b[8:]), u64(b[16:])
	if n > 32 || capacity < n || capacity > 256 {
		return nil, errLayout
	}
	if n == 0 {
		return nil, nil
	}
	if !pointer(p) {
		return nil, errLayout
	}
	v, err := m.Read(p, int(n)*8)
	if err != nil {
		return nil, err
	}
	out := make([]uint64, n)
	for i := range out {
		out[i] = u64(v[i*8:])
		if !pointer(out[i]) {
			return nil, errLayout
		}
	}
	return out, nil
}

func cacheTime(b []byte, now time.Time) (time.Time, error) {
	wall, ext := u64(b), int64(u64(b[8:]))
	nano := wall & ((1 << 30) - 1)
	if nano >= 1e9 {
		return time.Time{}, errLayout
	}
	var sec int64
	if wall>>63 != 0 {
		sec = time.Date(1885, 1, 1, 0, 0, 0, 0, time.UTC).Unix() + int64((wall>>30)&((1<<33)-1))
	} else {
		sec = ext - 62135596800
	}
	at := time.Unix(sec, int64(nano))
	if sec < 1483228800 || at.After(now.Add(time.Minute)) {
		return time.Time{}, errLayout
	}
	return at, nil
}

func readBucket(m memory, addr, base uint64, group string) (Bucket, error) {
	b, err := m.Read(addr, 104)
	if err != nil {
		return Bucket{}, err
	}
	out := Bucket{Group: group}
	if out.ID, err = readString(m, b[8:]); err != nil {
		return out, err
	}
	if out.Name, err = readString(m, b[24:]); err != nil {
		return out, err
	}
	if out.Window, err = readString(m, b[56:]); err != nil {
		return out, err
	}
	if out.ID == "" || out.Window != "5h" && out.Window != "weekly" || b[88] > 1 {
		return out, errLayout
	}
	out.Disabled = b[88] != 0
	typ, p := u64(b[72:]), u64(b[80:])
	if typ != 0 {
		if typ != base+fractionItabRVA || !pointer(p) {
			return out, errLayout
		}
		v, e := m.Read(p, 4)
		if e != nil {
			return out, e
		}
		out.Remaining = float64(math.Float32frombits(binary.LittleEndian.Uint32(v)))
		if math.IsNaN(out.Remaining) || math.IsInf(out.Remaining, 0) || out.Remaining < 0 || out.Remaining > 1 {
			return out, errLayout
		}
		out.HasRemaining = true
	}
	if p = u64(b[96:]); p != 0 {
		if !pointer(p) {
			return out, errLayout
		}
		v, e := m.Read(p+8, 12)
		if e != nil {
			return out, e
		}
		sec, nano := int64(u64(v)), binary.LittleEndian.Uint32(v[8:])
		if sec < 1483228800 || sec > 4102444800 || nano >= 1e9 {
			return out, errLayout
		}
		out.Reset = time.Unix(sec, int64(nano))
	}
	return out, nil
}

func readSnapshot(m memory, cache, base uint64, now time.Time) (Snapshot, error) {
	out := Snapshot{ObservedAt: now}
	head, err := m.Read(cache, 64)
	if err != nil {
		return out, err
	}
	if u64(head) != base+cacheNameRVA || u64(head[8:]) != 24 || u64(head[48:]) != cacheTTL {
		return out, errLayout
	}
	entry := u64(head[16:])
	if !pointer(entry) {
		return out, errLayout
	}
	v, err := m.Read(entry, 32)
	if err != nil {
		return out, err
	}
	out.CachedAt, err = cacheTime(v[8:], now)
	if err != nil {
		return out, err
	}
	response := u64(v)
	if !pointer(response) {
		return out, errLayout
	}
	r, err := m.Read(response, 56)
	if err != nil {
		return out, err
	}
	groups, err := readPointers(m, r[32:])
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	appendBuckets := func(ptrs []uint64, group string) error {
		for _, p := range ptrs {
			b, e := readBucket(m, p, base, group)
			if e != nil {
				return e
			}
			key := b.ID + "\x00" + b.Window
			if !seen[key] {
				seen[key] = true
				out.Buckets = append(out.Buckets, b)
			}
		}
		return nil
	}
	for _, p := range groups {
		g, e := m.Read(p, 64)
		if e != nil {
			return out, e
		}
		name, e := readString(m, g[8:])
		if e != nil {
			return out, e
		}
		buckets, e := readPointers(m, g[40:])
		if e != nil {
			return out, e
		}
		if e = appendBuckets(buckets, name); e != nil {
			return out, e
		}
	}
	flat, err := readPointers(m, r[8:])
	if err != nil {
		return out, err
	}
	if err = appendBuckets(flat, ""); err != nil {
		return out, err
	}
	if len(out.Buckets) == 0 {
		return out, errLayout
	}
	end, err := m.Read(cache+16, 8)
	if err != nil {
		return out, err
	}
	check, err := m.Read(entry, 32)
	if err != nil {
		return out, err
	}
	if u64(end) != entry || !bytes.Equal(check, v) {
		return out, errLayout
	}
	return out, nil
}
