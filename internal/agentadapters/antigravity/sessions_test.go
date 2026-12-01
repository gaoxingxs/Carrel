package antigravity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTranscriptActivityUsesBoundedHeadAndTail(t *testing.T) {
	start := time.Date(2026, 11, 27, 7, 19, 28, 0, time.UTC)
	end := start.Add(time.Hour)
	request := `{"type":"USER_INPUT","content":"first request","created_at":"` + start.Format(time.RFC3339Nano) + `"}` + "\n"
	response := `{"type":"PLANNER_RESPONSE","content":"done","created_at":"` + end.Format(time.RFC3339Nano) + `"}` + "\n"
	for _, tc := range []struct {
		name, content string
	}{
		{"short", request + response},
		{"large", request + strings.Repeat("{}\n", metadataWindow) + response},
		{"oversized-step", request + `{"type":"GENERIC","content":"` + strings.Repeat("x", metadataWindow*3) + `"}` + "\n" + response},
		{"incomplete-last-step", request + response + `{"type":"USER_INPUT","created_at":"2099-01-01T00:00:00Z"`},
		{"invalid-line", request + "not JSON\n" + response},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "brain", "conversation", ".system_generated", "logs", "transcript_full.jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			created, updated, first := antigravityTranscript(root, "conversation")
			if !created.Equal(start) || !updated.Equal(end) || first != "first request" {
				t.Fatalf("metadata = %v, %v, %q; want %v, %v, first request", created, updated, first, start, end)
			}
		})
	}
}

func TestTranscriptWithoutTimestampsDoesNotUseFileTime(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain", "conversation", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"USER_INPUT","content":"first request"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	created, updated, first := antigravityTranscript(root, "conversation")
	if !created.IsZero() || !updated.IsZero() || first != "first request" {
		t.Fatalf("invented activity for undated transcript: %v, %v, %q", created, updated, first)
	}
}
