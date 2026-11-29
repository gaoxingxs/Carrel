package agents

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

const chatRecordLimit = 16 << 20

// ChatRef is a small index entry. Bodies remain on disk until a visible row
// asks for them, so opening a large conversation does not retain its JSONL.
type ChatRef struct {
	ID, Kind, Preview, Tool, CallID string
	SourceKey                       string // opaque record key in a non-file transcript
	// Target is what a tool call works on (ToolTarget), read while indexing.
	Target       string
	At, Offset   int64
	Length, Part int
	Error        bool
}

// ChatIndex is owned by one reader goroutine, never by the UI thread.
type ChatIndex struct {
	Agent, Path   string
	Child         bool
	Native        *SubagentIndex
	Embedded      *Subagent
	embeddedRead  bool
	childStart    int64
	ordinal       int64
	Status        ChatStatus
	Offset        int64
	info          os.FileInfo
	boundary      [32]byte
	head          [32]byte
	headLen       int
	seenSize      int64
	seenMod       int64
	storeStamp    string
	storeRevision string
	storeRecords  []agentapi.TranscriptRecord
	storeCache    map[string]storedChat
	// BytesRead counts transcript bytes, useful for testing incremental work.
	BytesRead int64
	// Visit receives the full message during the existing decode. It must not
	// retain image payloads. Search uses it to avoid opening/decoding every row twice.
	Visit func(ChatRef, ChatMessage)
}

// ChatCheckpoint resumes a durable index after restart. Digests guard both
// the beginning and the append boundary; stat alone is insufficient.
type ChatCheckpoint struct {
	Offset, Size, Modified int64
	Head, Boundary         [32]byte
	HeadLen                int
	Source                 string
}

func (s *ChatIndex) Checkpoint() ChatCheckpoint {
	cp := ChatCheckpoint{Offset: s.Offset, Size: s.seenSize, Modified: s.seenMod, Head: s.head, Boundary: s.boundary, HeadLen: s.headLen, Source: s.storeRevision}
	if s.info != nil {
		cp.Size, cp.Modified = s.info.Size(), s.info.ModTime().UnixNano()
	}
	return cp
}

func (s *ChatIndex) Restore(cp ChatCheckpoint) {
	if store := transcriptStore(s.Agent); store != nil {
		if cp.Source != "" && cp.Offset >= 0 {
			s.storeRevision, s.Offset = cp.Source, cp.Offset
		}
		return
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || cp.Offset > info.Size() || cp.HeadLen < 0 || cp.HeadLen > 256 || cp.Offset < 0 {
		return
	}
	if info.Size() == cp.Size && info.ModTime().UnixNano() != cp.Modified {
		return
	}
	if chatDigest(f, 0, int64(cp.HeadLen)) != cp.Head || chatDigest(f, max(0, cp.Offset-256), cp.Offset) != cp.Boundary {
		return
	}
	s.info, s.Offset = info, cp.Offset
	s.seenSize, s.seenMod, s.head, s.boundary, s.headLen = cp.Size, cp.Modified, cp.Head, cp.Boundary, cp.HeadLen
	if cp.Offset < cp.Size {
		s.seenSize = -1
	}
}

// Scan reads bounded batches. An incomplete line remains unread until the
// file grows. A replacement, truncation or rewritten boundary resets the view.
func (s *ChatIndex) Scan(ctx context.Context) (refs []ChatRef, reset, more bool, err error) {
	if store := transcriptStore(s.Agent); store != nil {
		return s.scanStore(ctx, store)
	}
	if s.Embedded != nil {
		return s.scanEmbedded(ctx)
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, false, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, false, err
	}
	if s.info != nil && os.SameFile(s.info, info) && info.Size() == s.seenSize && info.ModTime().UnixNano() == s.seenMod {
		return nil, false, false, nil
	}
	reset = s.info == nil || !os.SameFile(s.info, info) || info.Size() < s.Offset
	if !reset && s.Offset > 0 {
		reset = chatDigest(f, max(0, s.Offset-256), s.Offset) != s.boundary || chatDigest(f, 0, int64(s.headLen)) != s.head
		if info.Size() == s.seenSize && info.ModTime().UnixNano() != s.seenMod {
			reset = true
		}
	}
	if reset {
		s.Offset, s.headLen = 0, 0
		s.ordinal, s.childStart = 0, 0
		s.Status = ChatStatus{}
		if s.Native != nil {
			s.Native.Reset()
		}
	}
	s.info = info
	if _, err = f.Seek(s.Offset, io.SeekStart); err != nil {
		return
	}
	r := bufio.NewReaderSize(io.LimitReader(f, info.Size()-s.Offset), 64<<10)
	start := s.Offset
	for count := 0; count < 512 && s.Offset-start < 2<<20; count++ {
		if err = ctx.Err(); err != nil {
			return
		}
		var line []byte
		n, oversized := 0, false
		for {
			if err = ctx.Err(); err != nil {
				return
			}
			part, e := r.ReadSlice('\n')
			n += len(part)
			if n <= chatRecordLimit {
				line = append(line, part...)
			} else {
				oversized = true
				line = nil
			}
			if errors.Is(e, bufio.ErrBufferFull) {
				continue
			}
			if e != nil {
				if !errors.Is(e, io.EOF) {
					err = e
					return
				}
				s.seenSize, s.seenMod = info.Size(), info.ModTime().UnixNano()
				s.remember(f)
				return refs, reset, false, nil
			}
			break
		}
		s.BytesRead += int64(n)
		if oversized {
			refs = append(refs, ChatRef{ID: fmt.Sprintf("large:%d", s.Offset), Kind: "large", Offset: s.Offset, Length: n})
		} else {
			if s.Child && s.Offset == 0 {
				if a := agentregistry.Get(s.Agent); a != nil && a.Children != nil && a.Children.HistoryStart != nil {
					s.childStart = a.Children.HistoryStart(line)
				}
			}
			ordinal := s.ordinal
			if s.Child && s.childStart > 0 {
				ordinal = subagentOrdinal(line, ordinal)
			}
			var messages []ChatMessage
			if ordinal >= s.childStart {
				messages = chatLineMode(s.Agent, bytes.TrimSpace(line), &s.Status, s.Child)
			}
			if s.Native != nil && ordinal >= s.childStart {
				s.Native.Observe(line, s.Offset, n, messages)
			}
			for i, m := range messages {
				id := m.ID
				if id == "" {
					id = fmt.Sprintf("%d:%d", s.Offset, i)
				}
				preview := m.Text
				if len(preview) > 320 {
					preview = cut(preview, 320)
				}
				preview = strings.Join(strings.Fields(preview), " ")
				target := ""
				if m.Kind == "tool" {
					target = ToolTarget(m.Text)
				}
				r := ChatRef{ID: id, Kind: m.Kind, Preview: preview, Tool: m.Tool, Target: target, CallID: m.CallID, At: m.At, Offset: s.Offset, Length: n, Part: i, Error: m.Error}
				refs = append(refs, r)
				if s.Visit != nil {
					s.Visit(r, m)
				}
			}
		}
		s.Offset += int64(n)
		s.ordinal++
	}
	s.remember(f)
	more = s.Offset < info.Size()
	if !more {
		s.seenSize, s.seenMod = info.Size(), info.ModTime().UnixNano()
	}
	return
}

func (s *ChatIndex) remember(f *os.File) {
	s.boundary = chatDigest(f, max(0, s.Offset-256), s.Offset)
	if s.headLen == 0 && s.Offset > 0 {
		s.headLen = int(min(256, s.Offset))
		s.head = chatDigest(f, 0, int64(s.headLen))
	}
}

func chatDigest(f *os.File, start, end int64) [32]byte {
	b := make([]byte, end-start)
	_, _ = f.ReadAt(b, start)
	return sha256.Sum256(b)
}

// Read resolves one immutable reference. A later file rewrite is detected by
// Scan; callers discard reads whose index generation no longer matches.
func (s *ChatIndex) Read(ref ChatRef) (ChatMessage, error) {
	if store := transcriptStore(s.Agent); store != nil {
		return s.readStore(store, ref)
	}
	if s.Embedded != nil {
		return readEmbeddedMessage(s.Agent, *s.Embedded, ref)
	}
	if ref.Length > chatRecordLimit || ref.Length <= 0 {
		return ChatMessage{}, errors.New("record exceeds the display limit")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return ChatMessage{}, err
	}
	defer f.Close()
	b := make([]byte, ref.Length)
	if _, err = f.ReadAt(b, ref.Offset); err != nil {
		return ChatMessage{}, err
	}
	messages := chatLineMode(s.Agent, bytes.TrimSpace(b), nil, s.Child)
	if ref.Part < 0 || ref.Part >= len(messages) {
		return ChatMessage{}, errors.New("conversation changed")
	}
	m := messages[ref.Part]
	if m.ID != "" && m.ID != ref.ID {
		return ChatMessage{}, errors.New("conversation changed")
	}
	return m, nil
}
