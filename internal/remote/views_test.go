package remote

import (
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeHost struct {
	mu       sync.Mutex
	path     string
	typed    []string
	screen   string
	watcher  *fakeWatcher
	launched []string
}

func (h *fakeHost) Transcript(id string) (string, string) {
	if id != "a1" {
		return "", ""
	}
	return "Pi", h.path
}

func (h *fakeHost) Type(id string, data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id == "gone" {
		return errors.New("that terminal ended")
	}
	h.typed = append(h.typed, id+":"+string(data))
	if id == "local" {
		h.screen += "\n> " + string(data)
	}
	return nil
}

func (h *fakeHost) Paste(id, text string) error {
	return h.Type(id, []byte("[paste]"+text))
}

func (h *fakeHost) Watch(id string) (Watcher, error) {
	if id == "local" {
		return nil, nil
	}
	return h.watcher, nil
}

func (h *fakeHost) Screen(string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.screen, nil
}

func (h *fakeHost) Launch(project, agent string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if project != "p1" {
		return "", errors.New("no such project")
	}
	h.launched = append(h.launched, project+"|"+agent)
	return "new-terminal", nil
}

type fakeWatcher struct {
	events chan fakeEvent
	closed chan struct{}
	once   sync.Once
}

type fakeEvent struct {
	data       string
	cols, rows int
}

func (w *fakeWatcher) Size() (int, int) { return 120, 30 }
func (w *fakeWatcher) Next() ([]byte, int, int, error) {
	select {
	case e, ok := <-w.events:
		if !ok {
			return nil, 0, 0, io.EOF
		}
		return []byte(e.data), e.cols, e.rows, nil
	case <-w.closed:
		return nil, 0, 0, io.EOF
	}
}
func (w *fakeWatcher) Close() error { w.once.Do(func() { close(w.closed) }); return nil }

const piLines = `{"type":"session","id":"p1","timestamp":"2026-11-13T01:46:34Z","cwd":"E:\\x"}
{"type":"message","timestamp":"2026-11-13T01:47:05Z","message":{"role":"user","content":[{"type":"text","text":"Fix the sign-in redirect"}]}}
{"type":"message","timestamp":"2026-11-13T01:47:13Z","message":{"role":"assistant","content":[{"type":"toolCall","name":"bash","arguments":{"command":"go test ./..."}}]}}
`

func pairedPhone(t *testing.T) (*Server, *phone, *fakeHost) {
	t.Helper()
	s, _ := start(t)
	h := &fakeHost{path: filepath.Join(t.TempDir(), "t.jsonl"), screen: "PS C:\\> claude\nDo you want to proceed?\n❯ 1. Yes\n  2. No\n\n\n", watcher: &fakeWatcher{events: make(chan fakeEvent, 8), closed: make(chan struct{})}}
	if err := os.WriteFile(h.path, []byte(piLines), 0o600); err != nil {
		t.Fatal(err)
	}
	s.SetHost(h)
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), newDeviceKey(t), hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	return s, p, h
}

// until reads messages until one of type typ comes.
func until(t *testing.T, p *phone, typ string) map[string]any {
	t.Helper()
	for range 50 {
		m, err := p.next(t)
		if err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		if m["t"] == typ {
			return m
		}
	}
	t.Fatalf("no %s", typ)
	return nil
}

func TestConversationFollows(t *testing.T) {
	_, p, h := pairedPhone(t)
	p.say(t, map[string]string{"t": "open", "id": "a1"})
	m := until(t, p, "chat")
	if m["reset"] != true || m["agent"] != "Pi" || len(m["entries"].([]any)) != 2 {
		t.Fatalf("opened %v", m)
	}
	f, _ := os.OpenFile(h.path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"type":"message","timestamp":"2026-11-13T01:49:11Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed."}]}}` + "\n")
	f.Close()
	m = until(t, p, "chat")
	entries := m["entries"].([]any)
	if m["reset"] != false || len(entries) != 1 || entries[0].(map[string]any)["text"] != "Fixed." {
		t.Fatalf("added %v", m)
	}
	f, _ = os.OpenFile(h.path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"type":"message","timestamp":"2026-11-13T01:50:11Z","message":{"role":"assistant","content":[{"type":"text","text":"Partial reply"}],"stopReason":"error","errorMessage":"Model is at capacity"}}` + "\n")
	f.Close()
	m = until(t, p, "chat")
	entries = m["entries"].([]any)
	if m["reset"] != false || len(entries) != 2 || entries[0].(map[string]any)["text"] != "Partial reply" || entries[1].(map[string]any)["kind"] != "error" || entries[1].(map[string]any)["text"] != "Model is at capacity" {
		t.Fatalf("failure after partial reply %v", m)
	}

	p.say(t, map[string]string{"t": "open", "id": "unknown"})
	if m := until(t, p, "chat"); m["none"] != true || m["id"] != "unknown" {
		t.Fatalf("no transcript %v", m)
	}
}

func TestTypingAndTheTerminal(t *testing.T) {
	_, p, h := pairedPhone(t)
	p.say(t, map[string]string{"t": "input", "id": "a1", "data": "1\r"})
	p.say(t, map[string]string{"t": "paste", "id": "a1", "data": "two\nlines"})
	p.say(t, map[string]string{"t": "input", "id": "gone", "data": "x"})
	if m := until(t, p, "error"); m["id"] != "gone" {
		t.Fatalf("error %v", m)
	}
	h.mu.Lock()
	if len(h.typed) != 2 || h.typed[0] != "a1:1\r" || h.typed[1] != "a1:[paste]two\nlines" {
		t.Fatalf("typed %v", h.typed)
	}
	h.mu.Unlock()

	// A herdr-core terminal: its size, then its output in batches, a new
	// size after the output written before it, and its end.
	p.say(t, map[string]string{"t": "term", "id": "a1"})
	if m := until(t, p, "term"); m["cols"] != float64(120) || m["rows"] != float64(30) {
		t.Fatalf("term %v", m)
	}
	h.watcher.events <- fakeEvent{data: "hello "}
	h.watcher.events <- fakeEvent{data: "world"}
	h.watcher.events <- fakeEvent{cols: 80, rows: 24}
	m := until(t, p, "out")
	if data, _ := base64.StdEncoding.DecodeString(m["data"].(string)); string(data) != "hello world" {
		t.Fatalf("out %q", data)
	}
	if m := until(t, p, "size"); m["cols"] != float64(80) {
		t.Fatalf("size %v", m)
	}
	close(h.watcher.events)
	if m := until(t, p, "term"); m["ended"] != "1" {
		t.Fatalf("end %v", m)
	}

	// A local terminal: the end of its text, again after typing.
	p.say(t, map[string]string{"t": "term", "id": "local"})
	m = until(t, p, "screen")
	if text := m["text"].(string); !strings.HasSuffix(text, "  2. No") || !strings.Contains(text, "proceed?") {
		t.Fatalf("screen %q", text)
	}
	p.say(t, map[string]string{"t": "input", "id": "local", "data": "1"})
	if m := until(t, p, "screen"); !strings.HasSuffix(m["text"].(string), "> 1") {
		t.Fatalf("after typing %v", m)
	}
}

func TestTailLines(t *testing.T) {
	if got := tailLines("a\nb\nc\nd\n\n  \n", 2); got != "c\nd" {
		t.Fatalf("%q", got)
	}
	if got := tailLines("only", 5); got != "only" {
		t.Fatalf("%q", got)
	}
}

func TestLaunch(t *testing.T) {
	s, p, h := pairedPhone(t)
	s.SetBoard(Board{Projects: []Project{{ID: "p1", Name: "Carrel", Path: `D:\dev\carrel`}}, Launch: []string{"Codex"}})
	if m := until(t, p, "board"); len(m["projects"].([]any)) != 1 || m["launch"].([]any)[0] != "Codex" {
		t.Fatalf("board %v", m)
	}
	p.say(t, map[string]string{"t": "launch", "project": "p1", "agent": "Codex"})
	if m := until(t, p, "launched"); m["id"] != "new-terminal" || m["agent"] != "Codex" {
		t.Fatalf("launched %v", m)
	}
	p.say(t, map[string]string{"t": "launch", "project": "gone"})
	if m := until(t, p, "error"); m["error"] != "no such project" {
		t.Fatalf("error %v", m)
	}
	h.mu.Lock()
	if len(h.launched) != 1 || h.launched[0] != "p1|Codex" {
		t.Fatalf("launched %v", h.launched)
	}
	h.mu.Unlock()
	// A device that only watches starts nothing.
	devices := s.Devices()
	if err := s.SetRole(devices[0].ID, RoleWatch); err != nil {
		t.Fatal(err)
	}
	until(t, p, "role")
	p.say(t, map[string]string{"t": "launch", "project": "p1"})
	if m := until(t, p, "error"); m["code"] != "watch_only" {
		t.Fatalf("watcher launched %v", m)
	}
}
