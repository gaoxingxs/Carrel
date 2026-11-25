package conversationsearch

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

func record(id, role, text string) string {
	b, _ := json.Marshal(map[string]any{"type": role, "uuid": id, "message": map[string]any{"content": text}})
	return string(b) + "\n"
}
func fixture(t testing.TB, text string) (*Index, Source) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "source.jsonl")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(filepath.Join(dir, "search.db"))
	t.Cleanup(func() { s.Close() })
	return s, Source{ID: "one", Agent: "Claude Code", Path: path}
}
func query(t testing.TB, s *Index, src []Source, q string, offset, limit int) Result {
	t.Helper()
	r, err := s.Search(context.Background(), src, q, offset, limit, nil)
	if err != nil || r.Skipped != 0 {
		t.Fatalf("query %q: %+v %v", q, r, err)
	}
	return r
}
func TestFullTextUnicodeToolsAndChunkBoundaries(t *testing.T) {
	long := strings.Repeat("x", 8189) + "跨界搜索😀 STRASSE İ Kelvin 结束"
	tool := `{"type":"assistant","uuid":"tool","message":{"content":[{"type":"tool_use","id":"call","name":"exec","input":{"cmd":"隐蔽命令"}}]}}` + "\n"
	result := `{"type":"user","uuid":"out","message":{"content":[{"type":"tool_result","tool_use_id":"call","content":"工具结果藏在这里"}]}}` + "\n"
	s, src := fixture(t, record("u", "user", strings.Repeat("前缀", 600)+"正文尾巴")+record("a", "assistant", long)+tool+result)
	for _, q := range []string{"正文尾巴", "跨界搜索", "搜索", "搜", "😀", "strasse", "隐蔽命令", "结果藏", "Kelvin", "结束"} {
		r := query(t, s, []Source{src}, q, 0, 60)
		if len(r.Hits) != 1 {
			t.Fatalf("%q hits=%+v", q, r)
		}
	}
	if r := query(t, s, []Source{src}, "不存在", 0, 60); len(r.Hits) != 0 {
		t.Fatal(r)
	}
}
func TestIncrementalRestartRewriteAndRemoval(t *testing.T) {
	initial := record("a", "assistant", "first needle")
	s, src := fixture(t, initial)
	if len(query(t, s, []Source{src}, "needle", 0, 60).Hits) != 1 {
		t.Fatal("missing")
	}
	bytes := s.BytesRead.Load()
	query(t, s, []Source{src}, "first", 0, 60)
	if s.BytesRead.Load() != bytes {
		t.Fatal("unchanged transcript reread")
	}
	f, err := os.OpenFile(src.Path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	added := record("b", "assistant", "second needle")
	f.WriteString(added)
	f.Close()
	if len(query(t, s, []Source{src}, "needle", 0, 60).Hits) != 2 {
		t.Fatal("append not indexed")
	}
	if s.BytesRead.Load()-bytes != int64(len(added)) {
		t.Fatal("append reread old bytes")
	}
	other := New(s.path)
	defer other.Close()
	query(t, other, []Source{src}, "needle", 0, 60)
	if other.BytesRead.Load() != 0 {
		t.Fatal("restart rebuilt index")
	}
	os.WriteFile(src.Path, []byte(record("a", "assistant", "replacement")), 0600)
	if len(query(t, s, []Source{src}, "needle", 0, 60).Hits) != 0 {
		t.Fatal("stale rewrite hit")
	}
	if len(query(t, s, []Source{src}, "replacement", 0, 60).Hits) != 1 {
		t.Fatal("rewrite missing")
	}
	if len(query(t, s, nil, "replacement", 0, 60).Hits) != 0 {
		t.Fatal("removed source surfaced")
	}
}
func TestPagingCancellationAndLiteralQueries(t *testing.T) {
	s, src := fixture(t, record("a", "assistant", strings.Repeat("搜索 ", 500)+`a.b [x] a*b "quote"`))
	for offset := 0; offset < 500; offset += 60 {
		r := query(t, s, []Source{src}, "搜索", offset, 60)
		if len(r.Hits) != min(60, 500-offset) || r.Hits[0].Ordinal != offset || r.More != (offset+60 < 500) {
			t.Fatalf("page %d: %+v", offset, r)
		}
	}
	for _, q := range []string{"a.b", "[x]", "a*b", `"quote"`} {
		if len(query(t, s, []Source{src}, q, 0, 60).Hits) != 1 {
			t.Fatal(q)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Search(ctx, []Source{src}, "搜索", 0, 60, nil); err == nil {
		t.Fatal("cancel ignored")
	}
}

func TestVersionNotificationsAndValidationExpiry(t *testing.T) {
	s, src := fixture(t, record("a", "assistant", "original needle"))
	src.Version = 1
	query(t, s, []Source{src}, "needle", 0, 60)
	f, err := os.OpenFile(src.Path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(record("b", "assistant", "new needle"))
	f.Close()
	src.Version++
	if len(query(t, s, []Source{src}, "needle", 0, 60).Hits) != 2 {
		t.Fatal("version did not invalidate validation cache")
	}
	f, err = os.OpenFile(src.Path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(record("c", "assistant", "external needle"))
	f.Close()
	s.checked[src.ID] = time.Now().Add(-3 * time.Second)
	if len(query(t, s, []Source{src}, "needle", 0, 60).Hits) != 3 {
		t.Fatal("expired validation ignored external append")
	}
}

func TestRepeatedMatchesAcrossOverlappingChunks(t *testing.T) {
	s, src := fixture(t, record("a", "assistant", strings.Repeat("a", 25000)))
	r := query(t, s, []Source{src}, "aaa", 2700, 200)
	if len(r.Hits) != 200 {
		t.Fatal(len(r.Hits))
	}
	for i, h := range r.Hits {
		if h.Start != (2700+i)*3 {
			t.Fatalf("overlap changed occurrence %d: %d", i, h.Start)
		}
	}
}

func TestCancelledBatchResumesWithoutRebuilding(t *testing.T) {
	var text strings.Builder
	for i := range 1200 {
		text.WriteString(record(fmt.Sprint(i), "assistant", "needle"))
	}
	s, src := fixture(t, text.String())
	src.Version = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := s.open(ctx); err != nil {
		t.Fatal(err)
	}
	err := s.syncSource(ctx, src, func() error { cancel(); return ctx.Err() })
	if err == nil {
		t.Fatal("cancelled batch succeeded")
	}
	read := s.BytesRead.Load()
	if read <= 0 || read >= int64(text.Len()) {
		t.Fatal("not cancelled between batches", read)
	}
	r := query(t, s, []Source{src}, "needle", 1190, 20)
	if len(r.Hits) != 10 || r.More {
		t.Fatal("resume lost hits", r)
	}
	if s.BytesRead.Load() != int64(text.Len()) {
		t.Fatal("cancelled index rebuilt committed batch", s.BytesRead.Load(), text.Len())
	}
}

func TestAllConversationProviders(t *testing.T) {
	for _, tc := range []struct{ agent, line string }{
		{"Codex", `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"正文深处的内容"}]}}`},
		{"Pi", `{"type":"message","id":"pi","message":{"role":"assistant","content":[{"type":"text","text":"正文深处的内容"}]}}`},
		{"CodeBuddy Code", `{"type":"message","id":"cb","role":"assistant","content":"正文深处的内容"}`},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			s, src := fixture(t, tc.line+"\n")
			src.Agent = tc.agent
			if len(query(t, s, []Source{src}, "深处", 0, 60).Hits) != 1 {
				t.Fatal("provider content missing")
			}
		})
	}
}

func BenchmarkSearch(b *testing.B) {
	var data strings.Builder
	for i := 0; i < 10000; i++ {
		data.WriteString(record(fmt.Sprint(i), "assistant", strings.Repeat("这是需要搜索的正文。The agent reads files and runs tests. ", 8)+fmt.Sprintf("unique%05d", i)))
	}
	s, src := fixture(b, data.String())
	start := time.Now()
	query(b, s, []Source{src}, "unique09999", 0, 60)
	b.Logf("cold index: %s, transcript %.1f MiB", time.Since(start), float64(data.Len())/(1<<20))
	var disk int64
	for _, p := range []string{s.path, s.path + "-wal", s.path + "-shm"} {
		if info, err := os.Stat(p); err == nil {
			disk += info.Size()
		}
	}
	b.Logf("index including WAL: %.1f MiB", float64(disk)/(1<<20))
	for _, q := range []string{"unique09999", "搜索", "搜", "absent-query"} {
		b.Run(q, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				query(b, s, []Source{src}, q, 0, 60)
			}
		})
	}
}

func BenchmarkSearchManySessions(b *testing.B) {
	dir := b.TempDir()
	s := New(filepath.Join(dir, "index.db"))
	defer s.Close()
	var sources []Source
	for i := range 1000 {
		path := filepath.Join(dir, fmt.Sprintf("%d.jsonl", i))
		var text strings.Builder
		for j := range 10 {
			text.WriteString(record(fmt.Sprint(j), "assistant", fmt.Sprintf("历史正文 中文性能检索 session%04d message%d", i, j)))
		}
		if err := os.WriteFile(path, []byte(text.String()), 0600); err != nil {
			b.Fatal(err)
		}
		sources = append(sources, Source{ID: fmt.Sprint(i), Agent: "Claude Code", Path: path, Version: 1})
	}
	start := time.Now()
	query(b, s, sources, "session0999", 0, 60)
	b.Logf("cold 1000 sessions: %s", time.Since(start))
	for _, q := range []string{"session0999", "中文", "missing-pattern"} {
		b.Run(q, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				query(b, s, sources, q, 0, 60)
			}
		})
	}
}
