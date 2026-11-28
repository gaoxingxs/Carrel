package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
)

func claude(id, at string, input, output int) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":"session","cwd":"/project","timestamp":%q,"requestId":"request-%s","message":{"id":%q,"model":"model-a","usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":70,"cache_creation_input_tokens":20,"output_tokens_details":{"thinking_tokens":3}}}}`+"\n", at, id, id, input, output)
}
func write(t testing.TB, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func appendLog(t testing.TB, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}
func fixture(t testing.TB) (*Index, string) {
	t.Helper()
	root := t.TempDir()
	return New(agents.Roots{Claude: root}, filepath.Join(t.TempDir(), "cache")), filepath.Join(root, "projects", "project", "session.jsonl")
}

func TestClaudeStreamingAndCacheNormalization(t *testing.T) {
	i, path := fixture(t)
	first := claude("m1", "2026-11-16T23:59:59Z", 10, 2)
	last := claude("m1", "2026-11-17T00:00:02Z", 10, 10)
	write(t, path, first+last+last)
	s := i.Scan(context.Background())
	if len(s.Diagnostics) != 0 {
		t.Fatal(s.Diagnostics)
	}
	if len(s.Events) != 1 || s.Events[0].Tokens.Total() != 110 || s.Events[0].Tokens.Reasoning != 3 {
		t.Fatalf("wrong counted usage: %+v", s.Events)
	}
	if s.Events[0].Time.Day() != 16 {
		t.Fatal("streaming completion moved the request across midnight")
	}
	if strings.Contains(fmt.Sprint(s.Events), "prompt") {
		t.Fatal("content leaked")
	}
}

func TestAppendCheckpointWarmRestartAndPartialLine(t *testing.T) {
	i, path := fixture(t)
	line := claude("m1", "2026-11-17T00:00:00Z", 10, 10)
	write(t, path, line+strings.Repeat(`{"type":"user","content":"discarded"}`+"\n", 10000))
	cold := i.Scan(context.Background())
	if len(cold.Events) != 1 {
		t.Fatal(cold)
	}
	i = New(i.Roots, i.CacheDir)
	warm := i.Scan(context.Background())
	if len(warm.Events) != 1 || warm.Stats.Bytes != 0 || warm.Stats.Changed != 0 {
		t.Fatalf("warm scan: %+v", warm.Stats)
	}
	next := claude("m2", "2026-11-17T01:00:00Z", 5, 5)
	appendLog(t, path, next[:len(next)-1])
	half := i.Scan(context.Background())
	if len(half.Events) != 1 {
		t.Fatal("uncommitted record counted")
	}
	if half.Stats.Bytes > 20000 {
		t.Fatalf("append reread history: %d", half.Stats.Bytes)
	}
	i = New(i.Roots, i.CacheDir)
	appendLog(t, path, "\n")
	done := i.Scan(context.Background())
	if len(done.Events) != 2 {
		t.Fatalf("completed tail lost: %+v", done)
	}
	if done.Stats.Bytes > 20000 {
		t.Fatalf("append reread history: %d", done.Stats.Bytes)
	}
}

func TestSubagentsArchivesAndCopies(t *testing.T) {
	i, path := fixture(t)
	write(t, path, claude("main", "2026-11-17T00:00:00Z", 10, 10))
	write(t, filepath.Join(filepath.Dir(path), "session", "subagents", "agent-one.jsonl"), claude("child", "2026-11-17T01:00:00Z", 20, 20))
	write(t, filepath.Join(filepath.Dir(path), "copied.jsonl"), claude("main", "2026-11-17T00:00:00Z", 10, 10))
	s := i.Scan(context.Background())
	if len(s.Events) != 2 {
		t.Fatalf("subagent or dedup wrong: %+v", s.Events)
	}
}

func TestRewriteRetainsObservedHistoryWithoutRecounting(t *testing.T) {
	i, path := fixture(t)
	a := claude("a", "2026-11-17T00:00:00Z", 10, 10)
	b := claude("b", "2026-11-17T01:00:00Z", 20, 20)
	write(t, path, a+b)
	i.Scan(context.Background())
	write(t, path, b)
	s := i.Scan(context.Background())
	if len(s.Events) != 2 || len(s.Diagnostics) == 0 {
		t.Fatalf("compaction lost observed history: %+v", s)
	}
}

func TestMalformedAndOversizedRecordsDoNotLoseFollowingUsage(t *testing.T) {
	i, path := fixture(t)
	write(t, path, `{"usage":broken}`+"\n"+strings.Repeat("x", maxLine+1)+"\n"+claude("a", "2026-11-17T00:00:00Z", 10, 10))
	s := i.Scan(context.Background())
	if len(s.Events) != 1 || len(s.Diagnostics) != 1 {
		t.Fatalf("bad record handling: %+v", s)
	}
}

func TestCodexResponseAndSnapshotAreCountedOnce(t *testing.T) {
	root := t.TempDir()
	i := New(agents.Roots{Codex: root}, "")
	path := filepath.Join(root, "archived_sessions", "rollout-one.jsonl")
	header := `{"type":"session_meta","payload":{"id":"s1","cwd":"/project"}}` + "\n" + `{"type":"turn_context","payload":{"model":"custom/gpt","turn_id":"turn1"}}` + "\n"
	record := `{"type":"token_usage_record","timestamp":"2026-11-17T00:00:00Z","payload":{"response_id":"response1","usage":{"input_tokens":100,"cached_input_tokens":70,"cache_write_input_tokens":10,"output_tokens":20,"reasoning_output_tokens":5}}}` + "\n"
	snapshot := `{"type":"event_msg","timestamp":"2026-11-17T00:00:01Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":70,"cache_write_input_tokens":10,"output_tokens":20,"reasoning_output_tokens":5},"last_token_usage":{"input_tokens":100,"cached_input_tokens":70,"cache_write_input_tokens":10,"output_tokens":20,"reasoning_output_tokens":5}}}}` + "\n"
	write(t, path, header+record+snapshot+snapshot)
	s := i.Scan(context.Background())
	if len(s.Events) != 1 {
		t.Fatalf("double counting: %+v", s.Events)
	}
	e := s.Events[0]
	if e.Tokens != (Tokens{Input: 20, Output: 20, CacheRead: 70, CacheWrite: 10, Reasoning: 5}) || e.Model != "custom/gpt" {
		t.Fatal(e)
	}
	// Compaction can have an explicit usage record followed by an unchanged
	// snapshot: the explicit response still counts exactly once.
	appendLog(t, path, strings.ReplaceAll(record, "response1", "response2")+snapshot)
	s = i.Scan(context.Background())
	if len(s.Events) != 2 {
		t.Fatalf("compaction request lost: %+v", s.Events)
	}
}

func TestCodexCumulativeDeltaAcrossRestartAndReset(t *testing.T) {
	root := t.TempDir()
	i := New(agents.Roots{Codex: root}, t.TempDir())
	path := filepath.Join(root, "sessions", "rollout-one.jsonl")
	line := func(at string, total, last int) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d},"last_token_usage":{"input_tokens":%d}}}}`+"\n", at, total, last)
	}
	write(t, path, `{"type":"session_meta","payload":{"id":"s1"}}`+"\n"+line("2026-11-17T01:00:00Z", 100, 100))
	i.Scan(context.Background())
	i = New(i.Roots, i.CacheDir)
	appendLog(t, path, line("2026-11-17T02:00:00Z", 180, 80)+line("2026-11-17T03:00:00Z", 180, 80)+line("2026-11-17T04:00:00Z", 20, 20))
	s := i.Scan(context.Background())
	r := Aggregate(s.Events, Filter{})
	if r.Total.Tokens.Total() != 200 || r.Total.Requests != 3 {
		t.Fatalf("delta/reset: %+v", r.Total)
	}
}

func TestPiUnknownCostAndExplicitFreeCost(t *testing.T) {
	p := parser{Agent: "Pi", Session: "s"}
	line := `{"type":"message","id":"m1","timestamp":"2026-11-17T00:00:00Z","message":{"role":"assistant","model":"custom/model","usage":{"input":10,"output":20,"cacheRead":100,"cacheWrite":5,"cost":{"total":0,"totalFromProvider":false}}}}`
	e, err := p.line([]byte(line), 0)
	if err != nil || e == nil {
		t.Fatal(e, err)
	}
	if e.HasCost || e.Tokens.Total() != 135 {
		t.Fatal(e)
	}
	e, err = p.line([]byte(strings.ReplaceAll(line, `"totalFromProvider":false`, `"totalFromProvider":true`)), 0)
	if err != nil || !e.HasCost {
		t.Fatal(e, err)
	}
}

func TestLocalCalendarFiltersCoverageAndReasoning(t *testing.T) {
	loc := time.FixedZone("test", 8*3600)
	at := time.Date(2026, 11, 16, 16, 0, 0, 0, time.UTC)
	events := []Event{{Key: "a", Agent: "Codex", Session: "s", Model: "m", Cwd: "/a", Time: at, Tokens: Tokens{Input: 10, Output: 5, CacheRead: 15, Reasoning: 3}}, {Key: "b", Agent: "Pi", Session: "p", Model: "unknown", Cwd: "/b", Time: at.Add(-time.Nanosecond), Tokens: Tokens{Input: 50}}}
	r := Aggregate(Price(events, Prices{"m": Rate{Input: 1, Output: 2, CacheRead: 0.1}}), Filter{Since: at, Until: at.AddDate(0, 0, 1), Location: loc})
	if len(r.Days) != 1 || r.Days[0].Date.Day() != 17 || r.Total.Tokens.Total() != 30 || r.Total.PricedTokens != 30 || r.Sessions != 1 {
		t.Fatalf("report: %+v", r)
	}
	if r.Total.Cost < 0.0000214 || r.Total.Cost > 0.0000216 {
		t.Fatal(r.Total.Cost)
	}
}

func BenchmarkWarmIndex(b *testing.B) {
	i, path := fixture(b)
	var lines strings.Builder
	for n := range 1000 {
		lines.WriteString(claude(fmt.Sprint(n), "2026-11-17T00:00:00Z", 10, 10))
	}
	write(b, path, lines.String())
	i.Scan(context.Background())
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		s := i.Scan(context.Background())
		if s.Stats.Bytes != 0 {
			b.Fatal("warm read")
		}
	}
}

// Explicit opt-in, read-only local validation. Only aggregate counts and
// timings are printed; no conversation text or per-session identities.
func TestLocalUsageProfile(t *testing.T) {
	if os.Getenv("CARREL_TEST_LOCAL_USAGE") != "1" {
		t.Skip("local log profile is opt-in")
	}
	i := New(agents.DefaultRoots(), t.TempDir())
	for _, mode := range []string{"cold", "warm", "restart"} {
		if mode == "restart" {
			i = New(i.Roots, i.CacheDir)
		}
		s := i.Scan(context.Background())
		r := Aggregate(s.Events, Filter{})
		b, _ := json.Marshal(map[string]any{"mode": mode, "stats": s.Stats, "requests": r.Total.Requests, "tokens": r.Total.Tokens, "diagnostics": len(s.Diagnostics)})
		t.Log(string(b))
		if mode != "cold" && s.Stats.Changed == 0 && s.Stats.Bytes != 0 {
			t.Fatal("unchanged logs reread")
		}
	}
}
