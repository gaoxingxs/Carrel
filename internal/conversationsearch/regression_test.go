package conversationsearch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSearchYieldsToConversationDuringGlobalBuild(t *testing.T) {
	var text strings.Builder
	for i := range 6000 {
		text.WriteString(record(fmt.Sprint(i), "assistant", strings.Repeat("indexed body ", 50)))
	}
	s, large := fixture(t, text.String())
	small := Source{ID: "small", Agent: large.Agent, Path: filepath.Join(t.TempDir(), "small.jsonl")}
	if err := os.WriteFile(small.Path, []byte(record("small", "assistant", "needle")), 0600); err != nil {
		t.Fatal(err)
	}
	query(t, s, []Source{small}, "needle", 0, 10)
	checked := false
	_, err := s.Search(context.Background(), []Source{large, small}, "body", 0, 10, func(r Result) {
		if checked {
			return
		}
		checked = true
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		nested, err := s.Search(ctx, []Source{small}, "needle", 0, 10, nil)
		if err != nil || len(nested.Hits) != 1 {
			t.Fatalf("conversation blocked by global indexing: %+v %v", nested, err)
		}
	})
	if err != nil || !checked {
		t.Fatalf("no partial progress: checked=%v err=%v", checked, err)
	}
}

func TestRetainPrunesBodiesAndDoesNotReindexRemovedSources(t *testing.T) {
	secret := "removed-sensitive-transcript-marker"
	s, src := fixture(t, record("one", "assistant", strings.Repeat(secret+" ", 2000)))
	query(t, s, []Source{src}, secret, 0, 5)
	if _, err := s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(s.path)
	s.Retain(nil)
	if err := s.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	if hits := query(t, s, []Source{src}, secret, 0, 5).Hits; len(hits) != 0 {
		t.Fatal("stale search resurrected removed text")
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM sources").Scan(&count); err != nil || count != 0 {
		t.Fatalf("sources=%d %v", count, err)
	}
	for _, path := range []string{s.path, s.path + "-wal"} {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("deleted plaintext retained in", path)
		}
	}
	after, _ := os.Stat(s.path)
	if after.Size() >= before.Size() {
		t.Fatalf("database did not shrink: %d >= %d", after.Size(), before.Size())
	}
	// A newly discovered source can be indexed after the complete catalog changes.
	s.Retain([]string{src.ID})
	if len(query(t, s, []Source{src}, secret, 0, 5).Hits) == 0 {
		t.Fatal("retained source cannot be indexed")
	}
}
