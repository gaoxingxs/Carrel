package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Stateful terminal fixture. It interprets keys and redraws its own UI, so the
// integration test verifies resulting answers rather than expected byte strings.
func runQuestionnaire(store string) <-chan byte {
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
	step, cursor, field := 0, 0, 0
	editing := false
	checks := []bool{false, true, false, false}
	custom, notes, multiCustom := "", "", ""
	free, freeCursor := "old answer", len("old answer")
	fields := []string{"localhost", ""}
	for {
		var screen strings.Builder
		screen.WriteString("\x1b[2J\x1b[H")
		if step < 5 {
			fmt.Fprintf(&screen, "Question %d/5\r\n", step+1)
		}
		options := []string{}
		switch step {
		case 0:
			screen.WriteString("Select capabilities. [multi-select]\r\n")
			options = []string{"Chat", "Anchors", "Forms", "Other"}
		case 1:
			screen.WriteString("Describe your approach.\r\n")
			options = []string{"Use the default", "Type something."}
		case 2:
			screen.WriteString("Choose rollout scope.\r\n")
			options = []string{"Local workspace", "All workspaces"}
		case 3:
			screen.WriteString("Connection settings\r\n")
		case 4:
			value := free
			if value == "" {
				value = "Type your answer (optional)"
			}
			fmt.Fprintf(&screen, "Share final details.\r\n› %s\r\nenter to submit answer | esc to interrupt", value)
		case 5:
			fmt.Fprintf(&screen, "Ready to submit\r\nCapabilities: %v\r\nApproach: %s\r\nScope notes: %s\r\nHost: %s\r\nLabel: %s\r\nDetails: %s\r\nPress Enter to submit\r\nTab/←→ navigate • ↑↓ select • Enter confirm • Esc cancel", checks, custom, notes, fields[0], fields[1], free)
		}
		for i, label := range options {
			prefix := "  "
			if cursor == i {
				prefix = "› "
			}
			check := ""
			if step == 0 {
				check = "[ ] "
				if checks[i] {
					check = "[x] "
				}
			}
			fmt.Fprintf(&screen, "%s%d. %s%s\r\n", prefix, i+1, check, label)
		}
		switch step {
		case 0:
			if editing {
				fmt.Fprintf(&screen, "Your answer:\r\n%s\r\nEnter submit • Esc go back", multiCustom)
			} else {
				screen.WriteString("Space to toggle • Enter to submit • Esc to cancel")
			}
		case 1:
			if editing {
				fmt.Fprintf(&screen, "Your answer:\r\n%s\r\nEnter to submit • Esc to go back", strings.ReplaceAll(custom, "\n", "\r\n"))
			} else {
				screen.WriteString("↑↓ navigate • Enter to select • Esc to cancel")
			}
		case 2:
			if editing {
				value := notes
				if value == "" {
					value = "Add notes"
				}
				fmt.Fprintf(&screen, "› %s\r\ntab or esc to clear notes | enter to submit answer", value)
			} else {
				screen.WriteString("tab to add notes | enter to submit answer | ←/→ to navigate questions | esc to interrupt")
			}
		case 3:
			for i, label := range []string{"Host", "Label"} {
				prefix := "  "
				if i == field {
					prefix = "› "
				}
				fmt.Fprintf(&screen, "%s%s: [%s]\r\n", prefix, label, fields[i])
			}
			screen.WriteString("Tab next field • Ctrl+U clear • Enter submit • Esc cancel")
		}
		fmt.Print(screen.String())
		key, err := questionnaireKey(r)
		if err != nil {
			return r
		}
		if strings.HasPrefix(key, "\x1b[200~") {
			text := strings.TrimSuffix(strings.TrimPrefix(key, "\x1b[200~"), "\x1b[201~")
			switch {
			case step == 0 && editing:
				multiCustom += text
			case step == 1 && editing:
				custom += text
			case step == 2 && editing:
				notes += text
			case step == 3:
				fields[field] += text
			case step == 4:
				free = free[:freeCursor] + text + free[freeCursor:]
				freeCursor += len(text)
			}
			continue
		}
		if key == "\x1b[5~" || step == 5 && key == "\x1b[D" {
			step = max(0, step-1)
			cursor = 0
			editing = false
			continue
		}
		if key == "\x1b[6~" {
			step = min(5, step+1)
			cursor = 0
			editing = false
			continue
		}
		if key == "\x1b[A" {
			cursor = max(0, cursor-1)
		}
		if key == "\x1b[B" {
			cursor = min(len(options)-1, cursor+1)
		}
		if key == " " && step == 0 {
			checks[cursor] = !checks[cursor]
		}
		if key == "\x15" && step == 3 {
			fields[field] = ""
		}
		if editing && key == "\x15" {
			if step == 1 {
				custom = ""
			}
			if step == 0 {
				multiCustom = ""
			}
		}
		if step == 4 && key == "\x01" {
			freeCursor = 0
		}
		if step == 4 && key == "\x0b" {
			free = free[:freeCursor]
		}
		if key == "\t" {
			if step == 3 {
				field = (field + 1) % len(fields)
			}
			if step == 2 {
				editing = !editing
				notes = ""
			}
		}
		if key == "\x1b" {
			if step == 0 && editing {
				editing = false
				multiCustom = ""
			} else if step == 1 && editing {
				editing = false
				custom = ""
			} else if step == 2 && editing {
				editing = false
				notes = ""
			} else {
				return r
			}
		}
		if key == "\r" {
			if step == 0 && cursor == 3 && !editing {
				editing = true
				continue
			}
			if step == 0 && editing {
				checks[3] = true
			}
			if step == 1 && cursor == 1 && !editing {
				editing = true
				continue
			}
			if step == 5 {
				b, _ := json.Marshal(map[string]any{"checks": checks, "custom": custom, "notes": notes, "fields": fields, "multiCustom": multiCustom, "free": free})
				_ = os.WriteFile(filepath.Join(store, "questionnaire.json"), b, 0600)
				return r
			}
			step++
			cursor = 0
			editing = false
		}
	}
}

func questionnaireKey(r <-chan byte) (string, error) {
	b, ok := <-r
	if !ok {
		return "", io.EOF
	}
	if b != 27 {
		return string(b), nil
	}
	select {
	case b, ok = <-r:
		if !ok {
			return "", io.EOF
		}
	case <-time.After(60 * time.Millisecond):
		return "\x1b", nil
	}
	if b != '[' {
		return "\x1b" + string(b), nil
	}
	seq := []byte{27, '['}
	for len(seq) < 24 {
		b, ok = <-r
		if !ok {
			return "", io.EOF
		}
		seq = append(seq, b)
		if len(seq) > 2 && (b == '~' || b >= 'A' && b <= 'Z') {
			break
		}
	}
	if string(seq) == "\x1b[200~" {
		for len(seq) < 128<<10 {
			b, ok = <-r
			if !ok {
				return "", io.EOF
			}
			seq = append(seq, b)
			if strings.HasSuffix(string(seq), "\x1b[201~") {
				break
			}
		}
	}
	return string(seq), nil
}
