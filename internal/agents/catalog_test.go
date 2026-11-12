package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFixture(t testing.TB, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func codexMeta(id, cwd, source string) string {
	b, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": id, "cwd": cwd, "timestamp": "2026-11-11T00:00:00Z", "source": source}})
	return string(b) + "\n"
}
func TestCatalogMetadataBoundsCacheAndProviders(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	path := filepath.Join(roots.Codex, "sessions", "2026", "11", "11", "rollout-main.jsonl")
	writeFixture(t, path, codexMeta("codex-main", cwd, "cli")+strings.Repeat("{\"type\":\"ignored\"}\n", 400000))
	writeFixture(t, filepath.Join(roots.Codex, "sessions", "rollout-child.jsonl"), codexMeta("child", cwd, "subagent"))
	writeFixture(t, filepath.Join(roots.Codex, "session_index.jsonl"), "{\"id\":\"codex-main\",\"thread_name\":\"索引名称\",\"updated_at\":\"2026-11-11T01:00:00Z\"}\n")
	line, _ := json.Marshal(map[string]any{"sessionId": "claude-main", "cwd": cwd, "type": "user", "timestamp": "2026-11-11T00:00:00Z", "message": map[string]any{"content": []map[string]string{{"type": "text", "text": "用户提问"}}}})
	claude := filepath.Join(roots.Claude, "projects", "project", "claude-main.jsonl")
	writeFixture(t, claude, string(line)+"\n{\"type\":\"custom-title\",\"sessionId\":\"claude-main\",\"customTitle\":\"自定义标题\"}\n{\"partial\":")
	writeFixture(t, filepath.Join(filepath.Dir(claude), "subagents", "child.jsonl"), string(line))
	cache := filepath.Join(root, "app", "cache.json")
	c := New(roots, cache)
	items, err := c.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("unexpected catalog: %+v", items)
	}
	for _, r := range items {
		if r.Cwd != cwd || r.ID == "child" {
			t.Fatalf("bad metadata: %+v", r)
		}
		if r.Agent == "Codex" && r.Title != "索引名称" {
			t.Fatal(r)
		}
		if r.Agent == "Claude Code" && r.Title != "自定义标题" {
			t.Fatal(r)
		}
	}
	if c.BytesRead > 3*metadataWindow {
		t.Fatalf("read too much: %d", c.BytesRead)
	}
	c = New(roots, cache)
	_, err = c.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Excluded subagent files are retried, but unchanged chat transcripts aren't.
	if c.BytesRead > 4096 {
		t.Fatalf("warm cache reread transcripts: %d", c.BytesRead)
	}
	writeFixture(t, claude, string(line)+"\n{\"customTitle\":\"修改后的标题\"}\n")
	items, _ = c.Scan(context.Background())
	found := false
	for _, r := range items {
		if r.Title == "修改后的标题" {
			found = true
		}
	}
	if !found {
		t.Fatal("changed file not indexed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	items, _ = c.Scan(context.Background())
	if len(items) != 1 {
		t.Fatalf("deleted file still indexed: %+v", items)
	}
}

func TestWatchFindsNewDirectoriesAndPartialWrites(t *testing.T) {
	root := t.TempDir()
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	c := New(roots, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates := make(chan []Record, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, make(chan struct{}), func(items []Record) {
			select {
			case updates <- items:
			case <-ctx.Done():
			}
		})
	}()
	select {
	case <-updates:
	case <-time.After(5 * time.Second):
		t.Fatal("initial scan blocked")
	}
	path := filepath.Join(roots.Codex, "sessions", "2026", "11", "11", "rollout-watch.jsonl")
	writeFixture(t, path, "{\"type\":")
	time.Sleep(600 * time.Millisecond)
	writeFixture(t, path, codexMeta("watched", root, "cli"))
	deadline := time.After(6 * time.Second)
	for {
		select {
		case items := <-updates:
			if len(items) == 1 && items[0].ID == "watched" {
				cancel()
				<-done
				return
			}
		case <-deadline:
			t.Fatal("new session never discovered")
		}
	}
}

func BenchmarkWarmCatalog1000(b *testing.B) {
	root := b.TempDir()
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	for i := 0; i < 1000; i++ {
		writeFixture(b, filepath.Join(roots.Codex, "sessions", fmt.Sprintf("rollout-%d.jsonl", i)), codexMeta(fmt.Sprint(i), root, "cli"))
	}
	c := New(roots, "")
	if _, err := c.Scan(context.Background()); err != nil {
		b.Fatal(err)
	}
	c.BytesRead = 0
	c.Parsed = 0
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Scan(context.Background()); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if c.BytesRead != 0 || c.Parsed != 0 {
		b.Fatal("warm catalog reread transcripts")
	}
	b.ReportMetric(float64(c.BytesRead), "transcript-B")
}

func TestGrowingTranscriptReadsOnlyAppendedLines(t *testing.T) {
	root := t.TempDir()
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	path := filepath.Join(roots.Claude, "projects", "p", "s.jsonl")
	first, _ := json.Marshal(map[string]any{"sessionId": "s", "cwd": root, "type": "user", "timestamp": "2026-11-11T00:00:00Z", "message": map[string]any{"content": "第一个问题"}})
	body := string(first) + "\n" + strings.Repeat("{\"type\":\"assistant\"}\n", 20000)
	writeFixture(t, path, body)
	c := New(roots, "")
	items, _ := c.Scan(context.Background())
	if len(items) != 1 || items[0].Title != "第一个问题" {
		t.Fatalf("first scan: %+v", items)
	}
	before := c.BytesRead

	appendTo := func(text string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(text)
		_ = f.Close()
	}
	// Half a line first: it must not be read as a record.
	appendTo(`{"type":"custom-title","sessionId":"s","customTi`)
	c.read(path, "Claude Code")
	appendTo(`tle":"新标题"}` + "\n")
	c.read(path, "Claude Code")
	items = c.records()
	if len(items) != 1 || items[0].Title != "新标题" || items[0].ID != "s" {
		t.Fatalf("appended title: %+v", items)
	}
	if read := c.BytesRead - before; read > 200 {
		t.Fatalf("reread %d bytes for a %d-byte append", read, 70)
	}
	// A rewritten, shorter file is read again in full.
	writeFixture(t, path, string(first)+"\n")
	c.read(path, "Claude Code")
	if items = c.records(); items[0].Title != "第一个问题" {
		t.Fatalf("rewrite not reread: %+v", items)
	}
}

func TestCatalogReadsPi(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude"), Pi: filepath.Join(root, "pi")}
	header, _ := json.Marshal(map[string]any{"type": "session", "version": 3, "id": "pi-main", "timestamp": "2026-11-12T00:33:19Z", "cwd": cwd})
	system, _ := json.Marshal(map[string]any{"type": "message", "id": "a1", "message": map[string]any{"role": "system", "content": ""}})
	user, _ := json.Marshal(map[string]any{"type": "message", "id": "a2", "message": map[string]any{"role": "user", "content": []map[string]string{{"type": "text", "text": "修好 pi 的会话"}}}})
	path := filepath.Join(roots.Pi, "sessions", "--project--", "2026-11-12T00-33-19-432Z_pi-main.jsonl")
	writeFixture(t, path, string(header)+"\n"+string(system)+"\n"+string(user)+"\n")
	c := New(roots, "")
	items, err := c.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Agent != "Pi" || items[0].ID != "pi-main" || items[0].Cwd != cwd || items[0].Title != "修好 pi 的会话" {
		t.Fatalf("unexpected catalog: %+v", items)
	}
	// /name renames the session after the fact.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"type":"session_info","id":"a3","name":"会话名"}` + "\n")
	f.Close()
	if items, _ = c.Scan(context.Background()); len(items) != 1 || items[0].Title != "会话名" {
		t.Fatalf("name not read: %+v", items)
	}
}

func TestClaudeTitlesByRank(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	roots := Roots{Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude")}
	user, _ := json.Marshal(map[string]any{"sessionId": "c1", "cwd": cwd, "type": "user", "timestamp": "2026-11-12T00:00:00Z", "message": map[string]any{"content": "帮我看看这个报错"}})
	path := filepath.Join(roots.Claude, "projects", "project", "c1.jsonl")
	writeFixture(t, path, string(user)+"\n")
	c := New(roots, filepath.Join(root, "cache.json"))
	title := func() string {
		t.Helper()
		items, err := c.Scan(context.Background())
		if err != nil || len(items) != 1 {
			t.Fatalf("catalog: %+v %v", items, err)
		}
		return items[0].Title
	}
	appendLine := func(line string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(line + "\n")
		f.Close()
	}
	if got := title(); got != "帮我看看这个报错" {
		t.Fatalf("first message: %q", got)
	}
	appendLine(`{"type":"ai-title","aiTitle":"排查报错","sessionId":"c1"}`)
	appendLine(string(user))
	if got := title(); got != "排查报错" {
		t.Fatalf("agent's title: %q", got)
	}
	appendLine(`{"type":"ai-title","aiTitle":"修复构建报错","sessionId":"c1"}`)
	if got := title(); got != "修复构建报错" {
		t.Fatalf("agent's later title: %q", got)
	}
	appendLine(`{"type":"custom-title","customTitle":"我的名字","sessionId":"c1"}`)
	appendLine(`{"type":"ai-title","aiTitle":"又一个标题","sessionId":"c1"}`)
	if got := title(); got != "我的名字" {
		t.Fatalf("the person's title lost: %q", got)
	}
	// An older cache is parsed again.
	b, _ := os.ReadFile(filepath.Join(root, "cache.json"))
	os.WriteFile(filepath.Join(root, "cache.json"), []byte(strings.ReplaceAll(string(b), `"V":2`, `"V":1`)), 0600)
	if c = New(roots, filepath.Join(root, "cache.json")); len(c.cache) != 0 {
		t.Fatal("old cache kept")
	}
}
