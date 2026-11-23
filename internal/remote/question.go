package remote

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Question describes an observable CLI interaction. FP identifies the question;
// State also includes its cursor, checks and editor contents. Neither is a
// transport: input still goes through the original terminal.
type Question struct {
	Context, FP, State    string
	Options               []Option
	Selected              int
	Multi                 bool
	Checked, Custom       []bool
	Notes, InputActive    bool
	Input                 string
	CustomValue           string
	Editor                string
	Review, Final, Cancel bool
	Step, Total           int
	Previous, Next        string
	Fields                []QuestionField
	Field                 int
	Clear                 string // Only set when the CLI explicitly advertises the binding.
	// Blind: a question only the terminal can answer, as CodeBuddy's
	// checkboxes, which mark the cursor by color alone. It still needs
	// the person.
	Blind bool
}

// questionAction is a row CodeBuddy Code draws after a question's options:
// its step button and its ways out of the questionnaire.
func questionAction(s string) bool {
	switch s {
	case "Next", "Submit", "Chat about this", "Skip interview and plan immediately":
		return true
	}
	return false
}

type QuestionField struct{ Label, Value string }

var (
	questionNumber   = regexp.MustCompile(`^(\d{1,2})[.)]\s+(.*)$`)
	questionProgress = regexp.MustCompile(`(?i)^Question\s+(\d+)/(\d+)\b`)
	questionField    = regexp.MustCompile(`^([^:\[\]]{1,80}):\s*\[(.*)\]$`)
)

func questionFrame(s string) bool {
	return s != "" && strings.Trim(s, "─━═╭╮╰╯┌┐└┘├┤┬┴┼┏┓┗┛╔╗╚╝╟╢╠╣╤╧╪╫ ") == ""
}

func questionPointer(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"›", "❯", ">", "▸", "▶", "➤"} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSpace(strings.TrimPrefix(s, p)), true
		}
	}
	return s, false
}

func questionCheck(s string) (string, bool, bool) {
	for _, p := range []string{"[ ]", "[x]", "[X]", "[✓]", "[×]", "☐", "☑", "☒", "□", "■", "◯", "○", "◉"} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSpace(strings.TrimPrefix(s, p)), true, p != "[ ]" && p != "☐" && p != "□" && p != "◯" && p != "○"
		}
	}
	return s, false, false
}

func questionHint(s string) bool {
	l := strings.ToLower(s)
	for _, p := range []string{"enter", "press enter", "esc", "escape", "tab", "space", "↑", "←", "use arrow", "use the arrow", "回车", "按 Enter", "空格"} {
		if strings.HasPrefix(l, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

func customOption(s string) bool {
	l := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(s, "✎")))
	for _, p := range []string{"type something", "other", "none of the above", "custom answer", "自定义", "其他", "其它"} {
		if l == p || strings.HasPrefix(l, p+".") || strings.HasPrefix(l, p+" ") || strings.HasPrefix(l, p+"(") || strings.HasPrefix(l, p+"（") {
			return true
		}
	}
	return false
}

// ParseQuestion accepts only a current menu/editor with a trailing Enter hint.
// Progress, notes and navigation bindings follow the Codex and Pi CLI layouts.
// Checkbox and field layouts additionally require explicit key instructions.
func ParseQuestion(text string) *Question {
	start, count := len(text), 0
	for start > 0 && count < 100 && len(text)-start < 32768 {
		start--
		if text[start] == '\n' {
			count++
		}
	}
	if start > 0 {
		start++
	}
	raw := strings.Split(strings.ReplaceAll(text[start:], "\r", ""), "\n")
	lines := make([]string, len(raw))
	for i, l := range raw {
		lines[i] = boxSides(l)
	}
	end := len(lines)
	for end > 0 && (lines[end-1] == "" || questionFrame(lines[end-1])) {
		end--
	}
	if end == 0 || !questionHint(lines[end-1]) {
		return nil
	}
	hintStart := end
	for hintStart > 0 {
		s := lines[hintStart-1]
		if s != "" && !questionFrame(s) && !questionHint(s) {
			break
		}
		hintStart--
	}
	hints := strings.ToLower(strings.Join(lines[hintStart:end], " "))
	if !strings.Contains(hints, "enter") && !strings.Contains(hints, "回车") {
		return nil
	}
	q := &Question{Selected: -1, Field: -1, Cancel: strings.Contains(hints, "esc")}
	q.Final = strings.Contains(hints, "submit all")
	q.Multi = (strings.Contains(hints, "space") && (strings.Contains(hints, "toggle") || strings.Contains(hints, "select"))) || strings.Contains(hints, "空格")
	q.Notes = strings.Contains(hints, "notes")
	q.InputActive = strings.Contains(hints, "clear notes") || strings.Contains(hints, "esc to go back") || strings.Contains(hints, "esc go back")
	if strings.Contains(hints, "tab/←→ navigate") {
		q.Previous, q.Next = "\x1b[D", "\x1b[C"
	} else if strings.Contains(hints, "←/→ to navigate questions") {
		q.Previous, q.Next = "\x1b[5~", "\x1b[6~" // Codex: valid in both notes and options.
	}
	if strings.Contains(hints, "ctrl+u") && strings.Contains(hints, "clear") && strings.Contains(hints, "tab") && strings.Contains(hints, "field") {
		q.Clear = "\x15"
	}
	// The latest progress header or frame bounds the active question. Editor
	// borders occur below options, so only frames preceding the first item count.
	begin, first := max(0, hintStart-70), -1
	for i := begin; i < hintStart; i++ {
		s, _ := questionPointer(lines[i])
		if m := questionProgress.FindStringSubmatch(s); m != nil {
			begin = i + 1
			first = -1
			q.Step, _ = strconv.Atoi(m[1])
			q.Total, _ = strconv.Atoi(m[2])
			continue
		}
		_, check, _ := questionCheck(s)
		if first < 0 && (questionNumber.MatchString(s) || check || (q.Clear != "" && questionField.MatchString(s))) {
			first = i
		}
		if first < 0 && questionFrame(s) {
			begin = i + 1
		}
	}
	var context []string
	checks, radios, editor, actions := 0, 0, false, 0
	for i := begin; i < hintStart; i++ {
		line := lines[i]
		if line == "" || questionFrame(line) {
			continue
		}
		// Pi's tab bar is a navigation indicator, never a list of checkboxes.
		if strings.HasPrefix(line, "←") && strings.HasSuffix(line, "→") || strings.Contains(line, "│") && strings.Contains(line, "Submit") {
			continue
		}
		s, pointer := questionPointer(line)
		low := strings.ToLower(s)
		if low == "ready to submit" || low == "review & submit" {
			q.Review = true
		}
		if strings.HasPrefix(low, "your answer:") || low == "add notes" || strings.HasPrefix(low, "type your answer") {
			editor = true
			q.InputActive = true
			if strings.HasPrefix(low, "your answer:") {
				q.Input = strings.TrimSpace(s[len("Your answer:"):])
			}
			continue
		}
		if editor {
			if q.Input != "" {
				q.Input += "\n"
			}
			q.Input += s
			continue
		}
		if pointer && (q.InputActive && q.Selected >= 0 || q.Step > 0 && len(q.Options) == 0 && !strings.Contains(hints, "notes") && (strings.Contains(hints, "submit answer") || q.Final)) {
			q.InputActive, editor, q.Input = true, true, s
			continue
		}
		if q.Clear != "" {
			if m := questionField.FindStringSubmatch(s); m != nil {
				if pointer {
					if q.Field >= 0 {
						return nil
					}
					q.Field = len(q.Fields)
				}
				q.Fields = append(q.Fields, QuestionField{strings.TrimSpace(m[1]), m[2]})
				continue
			}
		}
		label, hasCheck, checked := questionCheck(s)
		if strings.HasPrefix(s, "◉") || strings.HasPrefix(s, "○") || strings.HasPrefix(s, "◯") {
			radios++
		}
		num := ""
		if m := questionNumber.FindStringSubmatch(label); m != nil {
			num, label = m[1], m[2]
			if !hasCheck {
				label, hasCheck, checked = questionCheck(label)
			}
		}
		if len(q.Options) > 0 && !hasCheck && num == "" && questionAction(s) {
			// The rows go on below the options, so the cursor counts on.
			if pointer {
				if q.Selected >= 0 {
					return nil
				}
				q.Selected = len(q.Options) + actions
			}
			actions++
			continue
		}
		if num != "" || hasCheck {
			if actions > 0 || num != "" && num != strconv.Itoa(len(q.Options)+1) || len(q.Options) >= 32 {
				return nil
			}
			if pointer {
				if q.Selected >= 0 {
					return nil
				}
				q.Selected = len(q.Options)
			}
			if hasCheck {
				checks++
			}
			label = strings.TrimSpace(strings.TrimSuffix(label, "✎"))
			if strings.HasPrefix(label, "Other:") {
				q.CustomValue = strings.TrimSpace(strings.TrimPrefix(label, "Other:"))
				label = "Other"
			}
			q.Options = append(q.Options, Option{strconv.Itoa(len(q.Options) + 1), label})
			q.Checked = append(q.Checked, checked)
			q.Custom = append(q.Custom, customOption(label))
			continue
		}
		if len(q.Options) > 0 {
			// Codex's active notes editor replaces its placeholder with text.
			if pointer && q.InputActive {
				editor = true
				q.Input = s
				continue
			}
			indent := len(raw[i]) - len(strings.TrimLeft(raw[i], " "))
			if indent >= 4 && !pointer && !questionHint(s) {
				last := len(q.Options) - 1
				q.Options[last].Label += "\n" + s
				continue
			}
			return nil
		}
		if pointer && q.Step > 0 && strings.Contains(hints, "submit answer") {
			q.InputActive, editor, q.Input = true, true, s
			continue
		}
		context = append(context, s)
	}
	q.Context = strings.TrimSpace(strings.Join(context, "\n"))
	if q.InputActive && strings.Contains(q.Context, "[multi-select]") {
		q.Multi = true
	}
	if q.Step > 0 && (strings.Contains(hints, "submit answer") || q.Final) {
		q.Editor = "codex"
	}
	if strings.Contains(hints, "go back") {
		q.Editor = "pi"
	}
	// CodeBuddy Code: the last option is always its own answer, a field
	// that has the input while the cursor is on it and shows what was
	// typed when it is not. Its checkboxes do not show the cursor, and
	// Enter toggles them: the terminal answers those.
	if actions > 0 && len(q.Options) > 0 {
		q.Editor = "codebuddy"
		last := len(q.Options) - 1
		typed := strings.TrimSpace(strings.SplitN(q.Options[last].Label, "\n", 2)[0])
		if typed == "Type something" {
			typed = ""
		}
		q.Options[last].Label, q.Custom[last] = "Type something", true
		if q.Selected == last {
			q.InputActive, q.Input = true, typed
		} else {
			q.CustomValue = typed
		}
		if checks > 0 && checks == len(q.Options) {
			q.Multi, q.Blind = true, true
		}
	}
	if q.Context == "" || len(q.Context) > 8192 {
		return nil
	}
	if q.Multi && (checks != len(q.Options) || checks == 0) || !q.Multi && checks > 0 && radios != checks {
		return nil
	}
	if len(q.Options) > 0 && q.Selected < 0 && !q.Blind {
		return nil
	}
	if len(q.Fields) > 0 && (q.Field < 0 || len(q.Options) > 0) {
		return nil
	}
	if len(q.Options) == 0 && len(q.Fields) == 0 && !q.InputActive && !q.Review {
		return nil
	}
	if q.Review && (len(q.Options) > 0 || q.InputActive) {
		return nil
	}
	identity := fmt.Sprintf("%s\x00%d/%d\x00%t/%t", q.Context, q.Step, q.Total, q.Multi, q.Review)
	for _, o := range q.Options {
		identity += "\x00" + o.Key + "\x00" + o.Label
	}
	for _, f := range q.Fields {
		identity += "\x00" + f.Label
	}
	q.FP = fmt.Sprintf("%x", sha256.Sum256([]byte(identity)))
	q.State = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%v/%t/%s/%d/%v/%s", q.FP, q.Selected, q.Checked, q.InputActive, q.Input, q.Field, q.Fields, q.CustomValue))))
	return q
}

func (q *Question) Move(index int) []byte {
	if q == nil || q.Selected < 0 || index < 0 || index >= len(q.Options) {
		return nil
	}
	if index < q.Selected {
		return []byte(strings.Repeat("\x1b[A", q.Selected-index))
	}
	return []byte(strings.Repeat("\x1b[B", index-q.Selected))
}

// Keys is the immediate single-choice action. Complex editors use staged input.
func (q *Question) Keys(key string) []byte {
	if q == nil || q.Multi || q.InputActive {
		return nil
	}
	for i, o := range q.Options {
		if o.Key == key && q.Selected >= 0 {
			return append(q.Move(i), '\r')
		}
	}
	return nil
}
