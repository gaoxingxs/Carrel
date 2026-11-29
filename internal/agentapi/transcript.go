package agentapi

import (
	"context"
	"errors"
)

var ErrTranscriptTooLarge = errors.New("record exceeds the display limit")

// Transcript exposes mutable, non-file conversation stores. Paths are opaque
// provider locators, not exported copies. Index contains metadata only; Read
// returns one decoder record. Callers own polling, caching and cancellation.
type Transcript struct {
	Fingerprint func(path string) (string, error)
	Index       func(context.Context, string) ([]TranscriptRecord, error)
	Read        func(context.Context, string, string) ([]byte, error)
	// Mark/Receipt prove a newly inserted user message, never a historic match.
	Mark    func(context.Context, string) (int64, error)
	Receipt func(context.Context, string, int64, string) (bool, error)
}

type TranscriptRecord struct {
	Key, Version string
}
