package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConversationReaderRewrites(t *testing.T) {
	line := func(s string) string {
		return fmt.Sprintf("{\"type\":\"message\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n", s)
	}
	for _, kind := range []string{"shorter", "same-size", "larger", "replacement", "empty"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "chat.jsonl")
			initial := line("old message") + line("old reply")
			if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
				t.Fatal(err)
			}
			r := ConversationReader{Agent: "Pi", Path: path}
			if e, reset, err := r.Scan(2 << 20); err != nil || !reset || len(e) != 2 {
				t.Fatal(e, reset, err)
			}
			if e, reset, err := r.Scan(2 << 20); err != nil || reset || len(e) != 0 {
				t.Fatal(e, reset, err)
			}
			next := line("replacement")
			switch kind {
			case "same-size":
				next = line("new message") + line("new reply")
			case "larger":
				next = line("a different and much longer message") + line("with a second message too")
			case "replacement":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
			case "empty":
				next = ""
			}
			if err := os.WriteFile(path, []byte(next), 0600); err != nil {
				t.Fatal(err)
			}
			stamp := time.Now().Add(time.Second)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			e, reset, err := r.Scan(2 << 20)
			if err != nil || !reset {
				t.Fatal(e, reset, err)
			}
			if kind == "empty" && len(e) != 0 {
				t.Fatal(e)
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(line("appended"))
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			e, reset, err = r.Scan(2 << 20)
			if err != nil || reset || len(e) != 1 || e[0].Text != "appended" {
				t.Fatal(e, reset, err)
			}
		})
	}
}
