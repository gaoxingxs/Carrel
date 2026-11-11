// A local test fixture, never a model client. Build as codex.exe for the native
// process-discovery smoke test. All files are written under --store.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func main() {
	store := flag.String("store", "", "temporary fixture catalog")
	flag.Parse()
	if *store == "" {
		os.Exit(2)
	}
	cwd, _ := os.Getwd()
	now := time.Now().UTC()
	id := fmt.Sprintf("fixture-%d", now.UnixNano())
	path := filepath.Join(*store, "sessions", now.Format("2006"), now.Format("01"), now.Format("02"), "rollout-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		panic(err)
	}
	b, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": id, "cwd": cwd, "timestamp": now, "source": "cli"}})
	if err := os.WriteFile(path, append(b, '\n'), 0600); err != nil {
		panic(err)
	}
	fmt.Println("AGENTDESK_FIXTURE_READY")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Println("AGENTDESK_FIXTURE_EXIT")
}
