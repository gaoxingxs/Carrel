// A local test fixture, never a model client. Build as codex.exe for the native
// process-discovery tests. All files are written under --store.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	store := flag.String("store", "", "temporary fixture catalog")
	status := flag.String("status", "", "report these OSC 7501 states in turn, comma-separated: state[/kind[/message]]")
	bell := flag.Bool("bell", false, "ring the bell and send an OSC 9 notification once ready")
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
	for _, s := range strings.Split(*status, ",") {
		if s == "" {
			continue
		}
		parts := strings.SplitN(s, "/", 3)
		seq := "state=" + parts[0] + ":app=agentfixture"
		if len(parts) > 1 && parts[1] != "" {
			seq += ":kind=" + parts[1]
		}
		if len(parts) > 2 {
			seq += ":msg=" + base64.StdEncoding.EncodeToString([]byte(parts[2]))
		}
		fmt.Print("\x1b]7501;" + seq + "\x1b\\")
		time.Sleep(300 * time.Millisecond)
	}
	if *bell {
		fmt.Print("\x1b]9;AGENTDESK_FIXTURE_NEEDS_YOU\x07\x07")
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Println("AGENTDESK_FIXTURE_EXIT")
}
