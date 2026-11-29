package conversationsearch

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"carrel/internal/agentadapters/opencode/testfixture"
)

func TestOpenCodeSearchWALRewriteDeletionAndRestart(t *testing.T) {
	db, _, path := testfixture.New(t)
	// Force several source batches and durable checkpoint restores.
	for i := 3; i < 265; i++ {
		testfixture.V2(t, db, fmt.Sprint(i), i, "user", map[string]string{"text": fmt.Sprintf("needle %d", i)})
	}
	indexPath := filepath.Join(t.TempDir(), "search.db")
	s := New(indexPath)
	defer func() { s.Close() }()
	src := Source{ID: "s", Agent: "OpenCode", Path: path}
	if err := s.syncSource(context.Background(), src, nil); err != nil {
		t.Fatal(err)
	}
	if hits := query(t, s, []Source{src}, "needle 264", 0, 60).Hits; len(hits) != 1 {
		t.Fatal(hits)
	}
	before := s.BytesRead.Load()
	s.Close()
	s = New(indexPath)
	if hits := query(t, s, []Source{src}, "needle 264", 0, 60).Hits; len(hits) != 1 || s.BytesRead.Load() != 0 {
		t.Fatalf("restart: %v %d before=%d", hits, s.BytesRead.Load(), before)
	}
	testfixture.Exec(t, db, `UPDATE session_message SET data='{"text":"replacement token"}',time_updated=900000 WHERE id='264'`)
	if hits := query(t, s, []Source{src}, "replacement token", 0, 60).Hits; len(hits) != 1 {
		t.Fatal(hits)
	}
	if hits := query(t, s, []Source{src}, "needle 264", 0, 60).Hits; len(hits) != 0 {
		t.Fatal(hits)
	}
	testfixture.Exec(t, db, "DELETE FROM session_message WHERE id='264'")
	if hits := query(t, s, []Source{src}, "replacement token", 0, 60).Hits; len(hits) != 0 {
		t.Fatal(hits)
	}
}
