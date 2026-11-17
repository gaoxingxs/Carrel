package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// Prompt is a menu an agent asks the person to choose from, as its screen
// shows it: Claude Code's "Do you want to proceed? ❯ 1. Yes  2. No", and
// the numbered menus of the others.
type Prompt struct {
	Question string   `json:"question,omitempty"`
	Options  []Option `json:"options"`
	// FP names this prompt: an answer meant for it is typed only while
	// the screen still shows it.
	FP string `json:"fp"`
}

// Option is one choice and the key that chooses it.
type Option struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// An option's line: a pointer maybe, its number, then its text, inside a
// box's sides maybe.
var optionLine = regexp.MustCompile(`^(?:[❯›>▶→●*]\s*)?(\d{1,2})[.)]\s+(\S.*?)\s*$`)

// boxSides strip the frame a TUI draws around a prompt.
func boxSides(line string) string {
	line = strings.TrimSpace(line)
	line = strings.TrimLeft(line, "│┃|╎╏ ")
	line = strings.TrimRight(line, "│┃|╎╏ ")
	return strings.TrimSpace(line)
}

// promptReach is how far from the screen's end a menu may begin: one
// further up is history, no longer asked.
const promptReach = 14

// ParsePrompt finds the menu at the end of a screen's text, nil when none:
// options numbered 1, 2, … on lines of their own, and the question above
// them.
func ParsePrompt(text string) *Prompt {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		lines = append(lines, boxSides(l))
	}
	// The last lines that say something.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	start := max(0, len(lines)-promptReach)
	for i := len(lines) - 1; i >= start; i-- {
		m := optionLine.FindStringSubmatch(lines[i])
		if m == nil || m[1] != "1" {
			continue
		}
		// Option 1 found: the others follow it in order, a line each,
		// or a wrapped line of the one before.
		var opts []Option
		next, last := 1, i
		for j := i; j < len(lines); j++ {
			if lines[j] == "" {
				continue
			}
			om := optionLine.FindStringSubmatch(lines[j])
			if om == nil {
				// A wrapped line of the option before, or the menu ended.
				if j == last+1 && len(lines[j]) < 120 {
					continue
				}
				break
			}
			if om[1] != itoa(next) {
				break
			}
			opts = append(opts, Option{Key: om[1], Label: cutLabel(om[2])})
			next, last = next+1, j
		}
		if len(opts) < 2 {
			return nil
		}
		// What follows the menu may be a hint ("Esc to cancel"), no more
		// than a few lines: more, and the menu is history.
		after := 0
		for _, l := range lines[last+1:] {
			if l != "" {
				after++
			}
		}
		if after > 3 {
			return nil
		}
		p := &Prompt{Options: opts}
		for k := i - 1; k >= 0 && k >= i-4; k-- {
			if q := lines[k]; q != "" && !strings.ContainsAny(q[:1], "─━═╭╰┌└") {
				p.Question = cutLabel(q)
				break
			}
		}
		h := sha256.New()
		h.Write([]byte(p.Question))
		for _, o := range opts {
			h.Write([]byte{0})
			h.Write([]byte(o.Key + "\x00" + o.Label))
		}
		p.FP = hex.EncodeToString(h.Sum(nil)[:8])
		return p
	}
	return nil
}

func cutLabel(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
