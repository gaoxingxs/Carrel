package agents

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

// ChatReceipt looks for a sent message in records appended after Offset.
// It is owned by the sending goroutine and reads only new bytes per call,
// independent of whether a conversation pane is indexing the transcript.
type ChatReceipt struct {
	Agent, Path string
	Offset      int64
	partial     []byte
	skip        bool
}

// Find reports whether the CLI recorded text as a user message, or for
// Claude Code as queued input that it will submit after the current turn.
// A missing transcript is not an error: a new session creates it on send.
func (r *ChatReceipt) Find(text string) (bool, error) {
	f, err := os.Open(r.Path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if info.Size() < r.Offset {
		// A rewritten file cannot prove what was appended after the send.
		r.Offset, r.partial, r.skip = info.Size(), nil, true
		return false, nil
	}
	if _, err = f.Seek(r.Offset, io.SeekStart); err != nil {
		return false, err
	}
	want := receiptText(text)
	br := bufio.NewReaderSize(io.LimitReader(f, info.Size()-r.Offset), 64<<10)
	for {
		part, e := br.ReadSlice('\n')
		r.Offset += int64(len(part))
		if !r.skip {
			if len(r.partial)+len(part) > chatRecordLimit {
				r.partial, r.skip = nil, true
			} else {
				r.partial = append(r.partial, part...)
			}
		}
		if errors.Is(e, bufio.ErrBufferFull) {
			continue
		}
		if e != nil {
			// An incomplete record stays buffered until the file grows.
			if errors.Is(e, io.EOF) {
				return false, nil
			}
			return false, e
		}
		line, skipped := r.partial, r.skip
		r.partial, r.skip = nil, false
		if !skipped && receiptLine(r.Agent, bytes.TrimSpace(line), want) {
			return true, nil
		}
	}
}

func receiptLine(agent string, line []byte, want string) bool {
	if !bytes.Contains(line, []byte(`"user"`)) && !bytes.Contains(line, []byte(`"queue-operation"`)) {
		return false
	}
	if agent == "Claude Code" && bytes.Contains(line, []byte(`"queue-operation"`)) {
		var q struct{ Type, Operation, Content string }
		return json.Unmarshal(line, &q) == nil && q.Type == "queue-operation" && q.Operation == "enqueue" && receiptText(q.Content) == want
	}
	for _, m := range ChatLine(agent, line) {
		if m.Kind == "user" && receiptText(m.Text) == want {
			return true
		}
	}
	return false
}

// receiptText is a message with its spacing folded: a CLI may store line
// breaks as CR or CRLF, or trim and re-wrap what it was given.
func receiptText(s string) string { return strings.Join(strings.Fields(s), " ") }
