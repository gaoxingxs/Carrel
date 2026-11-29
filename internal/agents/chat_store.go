package agents

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

func transcriptStore(agent string) *agentapi.Transcript {
	if a := agentregistry.Get(agent); a != nil {
		return a.Transcript
	}
	return nil
}

// ConversationFingerprint also covers a database's WAL. A source locator is
// intentionally opaque outside its adapter (it need not name an OS file).
func ConversationFingerprint(agent, path string) (string, error) {
	if store := transcriptStore(agent); store != nil {
		return store.Fingerprint(path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano()), nil
}

type storedChat struct {
	record agentapi.TranscriptRecord
	refs   []ChatRef
	status ChatStatus
}

func storeRevision(records []agentapi.TranscriptRecord) string {
	h := sha256.New()
	for _, r := range records {
		fmt.Fprintf(h, "%d:%s%d:%s;", len(r.Key), r.Key, len(r.Version), r.Version)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func mergeStatus(dst *ChatStatus, src ChatStatus) {
	if src.Model != "" {
		dst.Model = src.Model
		dst.Provider = src.Provider
		dst.Effort = src.Effort
	}
	if src.HasUsage {
		dst.Used, dst.Capacity, dst.HasUsage = src.Used, src.Capacity, true
	}
}
func messageRef(m ChatMessage, key string, part, length int) ChatRef {
	preview := m.Text
	if len(preview) > 320 {
		preview = cut(preview, 320)
	}
	target := ""
	if m.Kind == "tool" {
		target = ToolTarget(m.Text)
	}
	return ChatRef{ID: m.ID, Kind: m.Kind, Preview: strings.Join(strings.Fields(preview), " "), Tool: m.Tool, CallID: m.CallID, Target: target, At: m.At, Length: length, Part: part, Error: m.Error, SourceKey: key}
}
func (s *ChatIndex) scanStore(ctx context.Context, store *agentapi.Transcript) (refs []ChatRef, reset, more bool, err error) {
	stamp, err := store.Fingerprint(s.Path)
	if err != nil {
		return nil, false, false, err
	}
	if s.storeRecords == nil || stamp != s.storeStamp {
		records, e := store.Index(ctx, s.Path)
		if e != nil {
			return nil, false, false, e
		}
		if s.storeRecords != nil && slices.Equal(records, s.storeRecords) {
			s.storeStamp = stamp
		} else {
			// A restored checkpoint is valid only for precisely this revision.
			revision := storeRevision(records)
			resume := s.storeRecords == nil && s.storeRevision == revision && s.Offset >= 0 && s.Offset <= int64(len(records))
			appended := s.storeRecords != nil && len(records) >= len(s.storeRecords) && slices.Equal(records[:len(s.storeRecords)], s.storeRecords)
			s.storeRecords = append([]agentapi.TranscriptRecord{}, records...)
			s.storeStamp = stamp
			s.storeRevision = revision
			if !resume && !appended {
				s.Offset = 0
				s.Status = ChatStatus{}
				reset = true
			}
			if s.storeCache == nil {
				s.storeCache = map[string]storedChat{}
			}
			valid := make(map[string]bool, len(records))
			for _, r := range records {
				valid[r.Key] = true
			}
			for k := range s.storeCache {
				if !valid[k] {
					delete(s.storeCache, k)
				}
			}
		}
	}
	start := s.BytesRead
	for count := 0; s.Offset < int64(len(s.storeRecords)) && count < 128 && s.BytesRead-start < 2<<20; count++ {
		if err = ctx.Err(); err != nil {
			return
		}
		r := s.storeRecords[s.Offset]
		cached, ok := s.storeCache[r.Key]
		if !ok || cached.record != r || s.Visit != nil {
			b, e := store.Read(ctx, s.Path, r.Key)
			if errors.Is(e, agentapi.ErrTranscriptTooLarge) {
				s.BytesRead += chatRecordLimit + 1
				cached = storedChat{record: r, refs: []ChatRef{{ID: r.Key + ":large", Kind: "large", SourceKey: r.Key, Length: chatRecordLimit + 1}}}
				s.storeCache[r.Key] = cached
				refs = append(refs, cached.refs...)
				s.Offset++
				continue
			}
			if e != nil {
				return refs, reset, false, e
			}
			s.BytesRead += int64(len(b))
			cached = storedChat{record: r}
			messages := chatLineMode(s.Agent, b, &cached.status, s.Child)
			for i, m := range messages {
				ref := messageRef(m, r.Key, i, len(b))
				cached.refs = append(cached.refs, ref)
				if s.Visit != nil {
					s.Visit(ref, m)
				}
			}
			s.storeCache[r.Key] = cached
		}
		mergeStatus(&s.Status, cached.status)
		refs = append(refs, cached.refs...)
		s.Offset++
	}
	return refs, reset, s.Offset < int64(len(s.storeRecords)), nil
}
func (s *ChatIndex) readStore(store *agentapi.Transcript, ref ChatRef) (ChatMessage, error) {
	b, err := store.Read(context.Background(), s.Path, ref.SourceKey)
	if err != nil {
		return ChatMessage{}, err
	}
	messages := chatLineMode(s.Agent, b, nil, s.Child)
	if ref.Part < 0 || ref.Part >= len(messages) || messages[ref.Part].ID != ref.ID {
		return ChatMessage{}, errors.New("conversation changed")
	}
	return messages[ref.Part], nil
}

// readStoreTail retains only a bounded recent window; no exported JSONL copy
// or live database handle is kept. Used by the phone and activity board.
func readStoreTail(ctx context.Context, agent, path string, tail int64, visit func([]byte)) ([]Entry, int64, error) {
	store := transcriptStore(agent)
	records, err := store.Index(ctx, path)
	if err != nil {
		return nil, 0, err
	}
	return readStoreRecords(ctx, agent, path, tail, records, visit)
}

func readStoreRecords(ctx context.Context, agent, path string, tail int64, records []agentapi.TranscriptRecord, visit func([]byte)) ([]Entry, int64, error) {
	store := transcriptStore(agent)
	var lines [][]byte
	var size int64
	for i := len(records) - 1; i >= max(0, len(records)-128) && size < tail; i-- {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		b, e := store.Read(ctx, path, records[i].Key)
		if errors.Is(e, agentapi.ErrTranscriptTooLarge) {
			continue
		}
		if e != nil {
			return nil, 0, e
		}
		size += int64(len(b))
		lines = append(lines, b)
	}
	var entries []Entry
	for i := len(lines) - 1; i >= 0; i-- {
		if visit != nil {
			visit(lines[i])
		} else {
			entries = append(entries, ConversationLine(agent, lines[i])...)
		}
	}
	return entries, size, nil
}
