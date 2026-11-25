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
	chat := flag.Bool("chat", false, "exercise bracketed paste and JSONL on a raw Windows console")
	questionnaire := flag.Bool("questionnaire", false, "exercise stateful questions without a model")
	picker := flag.Bool("picker", false, "exercise slash commands and model selection without a model")
	hold := flag.Bool("hold-rollout", false, "keep the rollout writer open; defer metadata until the first message")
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
	var writer *os.File
	if *hold {
		var err error
		writer, err = os.Create(path)
		if err != nil {
			panic(err)
		}
		defer writer.Close()
	} else {
		if err := os.WriteFile(path, append(b, '\n'), 0600); err != nil {
			panic(err)
		}
	}
	if *picker {
		runPicker(*store)
		return
	}
	if *chat {
		runChat(*store, path, *questionnaire, writer, append(b, '\n'))
		return
	}
	fmt.Println("CARREL_FIXTURE_READY")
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
		fmt.Print("\x1b]9;CARREL_FIXTURE_NEEDS_YOU\x07\x07")
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	fmt.Println("CARREL_FIXTURE_EXIT")
}

func runChat(store, path string, questionnaire bool, writer *os.File, header []byte) {
	restore, err := rawConsole()
	if err != nil {
		panic(err)
	}
	defer restore()
	fmt.Print("\x1b[?2004hCARREL_CHAT_READY\r\n")
	defer fmt.Print("\x1b[?2004l")
	var input []byte
	var pastedAt time.Time
	b := make([]byte, 4096)
	for len(input) < 128<<10 {
		n, err := os.Stdin.Read(b)
		if err != nil {
			return
		}
		input = append(input, b[:n]...)
		// Codex on Windows receives ordinary console keys and Alt+Enter
		// for a newline, rather than bracketed-paste frames.
		if !strings.HasPrefix(string(input), "\x1b[200~") && !(len(input) < 6 && strings.HasPrefix("\x1b[200~", string(input))) {
			if strings.HasSuffix(string(input), "\r") && !strings.HasSuffix(string(input), "\x1b\r") && !pastedAt.IsZero() {
				if time.Since(pastedAt) >= 200*time.Millisecond {
					break
				}
				input = input[:len(input)-1]
			}
			pastedAt = time.Now()
			fmt.Print("\x1b[2J\x1b[HCARREL_CHAT_READY\r\n› " + strings.ReplaceAll(string(input), "\x1b\r", "\r\n") + "\r\n")
			continue
		}
		if end := strings.Index(string(input), "\x1b[201~"); end >= 0 {
			if pastedAt.IsZero() {
				pastedAt = time.Now()
				// Emulate the observable editor echo and paste cooldown. An
				// immediate Enter must not pass this round-trip test.
				text := strings.TrimPrefix(string(input[:end]), "\x1b[200~")
				fmt.Print("\r\n› " + strings.ReplaceAll(text, "\n", "\r\n") + "\r\n")
			}
			if strings.HasSuffix(string(input), "\x1b[201~\r") {
				if time.Since(pastedAt) >= 200*time.Millisecond {
					break
				}
				input = input[:len(input)-1]
			}
		}
	}
	_ = os.WriteFile(filepath.Join(store, "chat-received.txt"), input, 0600)
	text := strings.TrimSuffix(strings.TrimPrefix(string(input), "\x1b[200~"), "\x1b[201~\r")
	if !strings.HasPrefix(string(input), "\x1b[200~") {
		text = strings.ReplaceAll(strings.TrimSuffix(string(input), "\r"), "\x1b\r", "\n")
	}
	f := writer
	if f == nil {
		var err error
		f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			panic(err)
		}
	} else {
		if _, err := f.Write(header); err != nil {
			panic(err)
		}
	}
	for _, item := range []struct{ role, text string }{{"user", text}, {"assistant", "CARREL_CHAT_REPLY"}} {
		b, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": item.role, "content": []map[string]string{{"type": "input_text", "text": item.text}}}})
		_, _ = f.Write(append(b, '\n'))
	}
	if writer == nil {
		f.Close()
	}
	fmt.Print("CARREL_CHAT_REPLY\r\n")
	fmt.Print("\x1b[2J\x1b[HWhich implementation should I use?\r\n\r\n› 1. Keep the existing CLI\r\n  2. Build a new transport\r\n\r\nEnter to select · Esc to cancel")
	var answer []byte
	for len(answer) < 128 {
		n, err := os.Stdin.Read(b)
		if err != nil {
			return
		}
		answer = append(answer, b[:n]...)
		if strings.HasSuffix(string(answer), "\r") {
			break
		}
	}
	_ = os.WriteFile(filepath.Join(store, "chat-answer.txt"), answer, 0600)
	var questionInput <-chan byte
	if questionnaire {
		questionInput = runQuestionnaire(store)
	}
	fmt.Print("\x1b[2J\x1b[HCARREL_CHAT_REPLY\r\nCARREL_CHAT_ANSWERED\r\n")
	if questionnaire {
		<-questionInput
	} else {
		_, _ = os.Stdin.Read(b)
	}
}
