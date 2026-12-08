package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"carrel/internal/agents"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestRemovedAntigravitySessionIgnoresStartupWrites(t *testing.T) {
	ui.TakeTurn(t)
	for _, mode := range []string{"indexed", "index-only", "unindexed"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
			a.state.Projects = []workspace.Project{p}
			a.state.ActiveProject, a.open[p.ID] = p.ID, true
			root := t.TempDir()
			at := time.Date(2026, 11, 27, 7, 19, 28, 0, time.UTC)
			later := at.Add(24 * time.Hour)
			write := func(path, content string, modified time.Time) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, modified, modified); err != nil {
					t.Fatal(err)
				}
			}
			index := filepath.Join(root, "cache", "conversation_metadata.json")
			writeIndex := func(updated, modified time.Time) {
				conversations := map[string]any{}
				if mode != "unindexed" {
					conversations["old"] = map[string]any{
						"summary": map[string]any{"ID": "old", "Preview": "旧会话", "NumSteps": 1, "UpdatedAt": updated,
							"WorkspaceURIs": []string{"file:///" + strings.TrimPrefix(filepath.ToSlash(p.Root), "/")}},
						"last_modified_time": modified,
					}
				}
				b, err := json.Marshal(map[string]any{"conversations": conversations})
				if err != nil {
					t.Fatal(err)
				}
				write(index, string(b), modified)
			}
			writeIndex(at, at)
			db := filepath.Join(root, "conversations", "old.db")
			write(db, "SQLite format 3", at)
			folders, err := json.Marshal(map[string]string{p.Root: "old"})
			if err != nil {
				t.Fatal(err)
			}
			write(filepath.Join(root, "cache", "last_conversations.json"), string(folders), at)
			transcript := filepath.Join(root, "brain", "old", ".system_generated", "logs", "transcript_full.jsonl")
			request := `{"step_index":0,"type":"USER_INPUT","content":"旧会话","created_at":"` + at.Format(time.RFC3339Nano) + `"}` + "\n"
			if mode != "index-only" {
				write(transcript, request, at)
			}
			scan := func() {
				t.Helper()
				// A fresh catalog also checks that the rule survives restarting Carrel.
				var err error
				a.catalogRecords, err = agents.New(agents.Roots{Antigravity: root}, "").Scan(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				a.catalogLoaded = true
				a.mergeCatalog()
			}
			scan()
			key := (agents.Record{Agent: "Antigravity CLI", ID: "old"}).Key()
			if a.state.Session(key) == nil {
				t.Fatal("conversation not discovered")
			}
			tt := newTester(t, a.view, 1300, 820)
			if err := tt.RightClick("会话 旧会话"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenuItem(tt, "从列表移除"); err != nil {
				t.Fatal(err)
			}
			publishFrame(tt)
			click(t, tt, "确认")
			tt.Advance(foldDuration)
			if err := a.store.Save(a.state); err != nil {
				t.Fatal(err)
			}
			_, a.state, err = workspace.OpenStore(a.store.Dir)
			if err != nil {
				t.Fatal(err)
			}
			checkRemoved := func(change string) {
				t.Helper()
				scan()
				publishFrame(tt)
				if a.state.Session(key) != nil || tt.HasText("旧会话") {
					t.Fatalf("%s resurrected the removed conversation", change)
				}
				if _, ok := a.state.Removed[key]; !ok {
					t.Fatalf("%s discarded the removal marker", change)
				}
			}
			checkRemoved("restart")
			write(db+"-wal", "", later)
			checkRemoved("empty WAL created at CLI startup")
			write(db+"-wal", "database bookkeeping", later)
			write(db, "SQLite format 3", later)
			writeIndex(at, later)
			checkRemoved("database and metadata refresh")
			if mode != "index-only" {
				write(transcript, request, later)
				checkRemoved("identical transcript rewritten")
				// The index can lag behind a real new turn in the transcript.
				write(transcript, request+`{"step_index":1,"type":"USER_INPUT","content":"继续","created_at":"`+later.Format(time.RFC3339Nano)+`"}`+"\n", at)
			} else {
				writeIndex(later, later)
			}
			scan()
			publishFrame(tt)
			if a.state.Session(key) == nil || !tt.HasText("旧会话") || len(a.state.Removed) != 0 {
				t.Fatal("new conversation activity did not restore the session")
			}
		})
	}
}
