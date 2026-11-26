package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func runPicker(store string) {
	restore, err := rawConsole()
	if err != nil {
		panic(err)
	}
	defer restore()
	r := make(chan byte, 4096)
	go func() {
		defer close(r)
		reader := bufio.NewReader(os.Stdin)
		for {
			b, err := reader.ReadByte()
			if err != nil {
				return
			}
			r <- b
		}
	}()
	stage, selected, model := 0, 0, 0
	var draft string
	var pasted time.Time
	for {
		var screen strings.Builder
		screen.WriteString("\x1b[2J\x1b[H")
		if stage == 0 {
			fmt.Fprintf(&screen, "CARREL_PICKER_READY\r\n› %s\r\n? for shortcuts", draft)
		} else if stage == 3 {
			screen.WriteString("CARREL_TASK_WORKING\r\nWorking · esc to interrupt\r\n› ")
		} else if stage == 4 {
			screen.WriteString("\x1b[31m■ Selected model is at capacity. Please try a different model.\x1b[0m\r\n\r\n› \r\n? for shortcuts")
		} else {
			title, options := "Select Model and Effort", []string{"fixture/a", "fixture/b", "fixture/c"}
			if stage == 2 {
				title, options = "Select Reasoning Effort", []string{"Low", "Medium", "High"}
			}
			fmt.Fprint(&screen, title+"\r\n")
			for i, label := range options {
				pointer := " "
				if i == selected {
					pointer = "›"
				}
				fmt.Fprintf(&screen, "%s %d. %s\r\n", pointer, i+1, label)
			}
			screen.WriteString("Enter to select · Esc to cancel")
		}
		fmt.Print(screen.String())
		key, err := questionnaireKey(r)
		if err != nil {
			return
		}
		if stage == 0 || stage == 4 {
			if stage == 4 {
				stage, draft = 0, ""
			}
			switch {
			case key == "\r":
				if strings.TrimSpace(draft) == "/model" && time.Since(pasted) >= 200*time.Millisecond {
					stage, selected = 1, 0
				}
				if strings.TrimSpace(draft) == "/work" && time.Since(pasted) >= 200*time.Millisecond {
					stage = 3
				}
				if strings.TrimSpace(draft) == "/fail" && time.Since(pasted) >= 200*time.Millisecond {
					stage = 4
				}
			case strings.HasPrefix(key, "\x1b[200~"):
				draft += strings.TrimSuffix(strings.TrimPrefix(key, "\x1b[200~"), "\x1b[201~")
				pasted = time.Now()
			default:
				draft += key
				pasted = time.Now()
			}
			continue
		}
		if stage == 3 {
			if key == "\x1b" {
				_ = os.WriteFile(filepath.Join(store, "interrupted.txt"), []byte(key), 0600)
				stage, draft = 0, ""
			}
			continue
		}
		switch key {
		case "\x1b[A":
			selected = max(0, selected-1)
		case "\x1b[B":
			selected = min(2, selected+1)
		case "\x1b":
			stage, draft = 0, ""
		case "\r":
			if stage == 1 {
				model, stage, selected = selected, 2, 0
				continue
			}
			data, _ := json.Marshal(map[string]int{"model": model, "effort": selected})
			_ = os.WriteFile(filepath.Join(store, "picker-result.json"), data, 0600)
			fmt.Print("\x1b[2J\x1b[HCARREL_PICKER_DONE\r\n› \r\n? for shortcuts")
			<-r
			return
		}
	}
}
