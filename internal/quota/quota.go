// Package quota observes existing local caches. It has no network or RPC client,
// never launches an agent and never writes to another process.
package quota

import (
	"context"
	"time"
)

type Status string

const (
	Available   Status = "available"
	NotRunning  Status = "not-running"
	Unsupported Status = "unsupported"
	Denied      Status = "denied"
	NoCache     Status = "no-cache"
	Invalid     Status = "invalid"
)

type Bucket struct {
	ID, Name, Group, Window string
	Remaining               float64
	HasRemaining, Disabled  bool
	Reset                   time.Time
}
type Snapshot struct {
	// Scope identifies only a process generation, never an account. No email,
	// token or other authentication material is read or persisted.
	Scope                string
	PID                  uint32
	CachedAt, ObservedAt time.Time
	Buckets              []Bucket
}
type Result struct {
	Status    Status
	Snapshots []Snapshot
}

// Observer belongs to one background worker. Implementations must be passive.
type Observer interface{ Observe(context.Context) Result }

func (s Snapshot) Stale(now time.Time) bool {
	return s.CachedAt.IsZero() || now.Sub(s.CachedAt) > 5*time.Minute
}
