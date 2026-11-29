package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type directoryTestHost struct {
	fakeHost
	entries []DirectoryEntry
}

type conversationTestHost struct{ directoryTestHost }

func (h *conversationTestHost) Conversation(_ context.Context, id string) (ConversationSource, error) {
	if id == "gone" {
		return ConversationSource{}, errors.New("session_gone")
	}
	if id == "unsupported" {
		return ConversationSource{Agent: "Shell"}, nil
	}
	return ConversationSource{Agent: "Pi", Path: h.path}, nil
}

func TestDirectoryStoppedConversationAndUnavailable(t *testing.T) {
	s, _ := start(t)
	h := &conversationTestHost{}
	h.path = filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(h.path, []byte(piLines), 0600); err != nil {
		t.Fatal(err)
	}
	s.SetHost(h)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityHistory}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.ws.CloseNow()
	p.say(t, request{T: "open", ID: "stopped-record"})
	chat := until(t, p, "chat")
	if chat["snapshot"] != true || len(chat["entries"].([]any)) != 2 {
		t.Fatal(chat)
	}
	p.say(t, request{T: "open", ID: "unsupported"})
	if chat = until(t, p, "chat"); chat["none"] != true {
		t.Fatal(chat)
	}
	p.say(t, request{T: "open", ID: "gone"})
	if chat = until(t, p, "chat"); chat["error"] != "session_gone" {
		t.Fatal(chat)
	}
	// A record pointing at a missing file reports unavailable, not an empty
	// fabricated conversation. Use a separate host to avoid racing readers.
	h2 := &conversationTestHost{}
	h2.path = filepath.Join(t.TempDir(), "missing.jsonl")
	s.SetHost(h2)
	p.say(t, request{T: "open", ID: "unreadable"})
	if chat = until(t, p, "chat"); chat["error"] != "transcript_unavailable" {
		t.Fatal(chat)
	}
}

func (h *directoryTestHost) Directory(context.Context) ([]DirectoryEntry, error) {
	return slices.Clone(h.entries), nil
}
func (h *directoryTestHost) History(context.Context, string) ([]byte, int, int, error) {
	return []byte("saved terminal"), 80, 24, nil
}

func TestDirectoryPaginationDeltaAndBindings(t *testing.T) {
	var d directoryIndex
	entries := make([]DirectoryEntry, 1000)
	for i := range entries {
		entries[i] = DirectoryEntry{Kind: "session", ID: fmt.Sprintf("s%04d", i), Name: "same name", State: "stopped"}
	}
	d.update(entries)
	first := d.page(0, 0, "", 0)
	if len(first.Entries) != 100 || first.Next != "100" || !first.Reset {
		t.Fatalf("first = %+v", first)
	}
	second := d.page(0, first.Revision, first.Next, 9000)
	if len(second.Entries) != 500 || second.Next != "600" {
		t.Fatalf("page limit = %d %s", len(second.Entries), second.Next)
	}
	entries[0].State, entries[0].RunID, entries[0].TerminalID = "running", "run1", "term1"
	d.update(entries)
	delta := d.page(first.Revision, 0, "", 0)
	if delta.Reset || len(delta.Entries) != 1 || delta.Entries[0].RunID != "run1" {
		t.Fatalf("delta = %+v", delta)
	}
	entries[0].ID = "provider-record"
	d.update(entries)
	bound := d.page(delta.Revision, 0, "", 0)
	if len(bound.Bindings) != 1 || bound.Bindings[0] != (SessionBinding{"s0000", "provider-record", "run1"}) || len(bound.Removed) != 1 {
		t.Fatalf("binding = %+v", bound)
	}
	if got := d.page(0, first.Revision, "100", 100); got.Error != "directory_changed" {
		t.Fatal("mixed snapshot revisions")
	}
	if got := d.page(0, d.revision, "-1", 100); got.Error != "invalid_cursor" {
		t.Fatal("negative cursor accepted")
	}
	entries = entries[1:]
	d.update(entries)
	removed := d.page(bound.Revision, 0, "", 100)
	if len(removed.Removed) != 1 || removed.Removed[0].ID != "provider-record" {
		t.Fatalf("removal = %+v", removed)
	}
	for i := range 100 {
		entries[0].Name = fmt.Sprint(i)
		d.update(entries)
	}
	if got := d.page(first.Revision, 0, "", 100); !got.Reset || len(got.Entries) != 100 {
		t.Fatal("old delta must reset")
	}
	if len(d.changes) > 64 || d.changeSize() > 4096 {
		t.Fatal("unbounded journal")
	}
}

func TestDirectoryIdentityAndLegacyBoard(t *testing.T) {
	var keys []SessionKey
	for range 2 {
		s, _ := start(t)
		h := &directoryTestHost{entries: []DirectoryEntry{{Kind: "session", ID: "same", State: "stopped"}}}
		s.SetHost(h)
		s.SetBoard(Board{Agents: []Agent{{ID: "legacy-terminal"}}})
		code, _ := s.Code()
		p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code, Capabilities: []string{CapabilityIdentity, CapabilityDirectory, CapabilityHistory}})
		if err != nil {
			t.Fatal(err)
		}
		defer p.ws.CloseNow()
		board := until(t, p, "board")
		if board["revision"] != nil {
			t.Fatal("legacy board format changed")
		}
		p.say(t, request{T: "directory"})
		page := until(t, p, "directory")
		if page["hostId"] != p.welcome.HostID || page["serverEpoch"] != p.welcome.ServerEpoch {
			t.Fatal("unscoped directory")
		}
		keys = append(keys, SessionKey{page["hostId"].(string), "same"})
		p.say(t, request{T: "history", ID: "same"})
		if got := until(t, p, "history"); got["snapshot"] != true || got["data"] == nil {
			t.Fatal(got)
		}
		// Reconnecting always starts with a fresh snapshot on since=0.
		p.say(t, request{T: "directory"})
		if got := until(t, p, "directory"); got["reset"] != true {
			t.Fatal("snapshot was not reset")
		}
	}
	if keys[0] == keys[1] {
		t.Fatal("same record on two hosts collided")
	}
}
