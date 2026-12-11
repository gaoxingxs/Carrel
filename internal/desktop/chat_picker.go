package desktop

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"carrel/internal/agentregistry"
	"carrel/internal/remote"
)

var pickerOption = regexp.MustCompile(`^(?:[↑↓]\s*)?(\d{1,3})[.)]\s+(.+)$`)

// Read the CLI's visible rows, including a scrolled window of a longer list.
// Only known model/effort headings and a live Enter/Escape footer qualify.
// Never manufacture a model catalog from transcript history or configuration.
func parseChatPicker(text string) *remote.Question {
	text = text[max(0, len(text)-(16<<10)):]
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	clean := func(s string) string {
		return strings.TrimSpace(strings.Trim(s, " │┃─━═╭╮╰╯┌┐└┘"))
	}
	end := len(lines)
	for end > 0 && clean(lines[end-1]) == "" {
		end--
	}
	if end == 0 {
		return nil
	}
	hint := strings.ToLower(clean(lines[end-1]))
	if !strings.Contains(hint, "enter") || !strings.Contains(hint, "esc") || strings.Contains(hint, "interrupt") {
		return nil
	}
	begin, title := -1, ""
	for i := end - 2; i >= max(0, end-50); i-- {
		s := clean(lines[i])
		switch strings.ToLower(s) {
		case "select model", "select model and effort", "select a model", "select reasoning effort", "select reasoning level", "select effort", "thinking level":
			begin, title = i+1, s
		}
		if strings.HasPrefix(strings.ToLower(s), "select reasoning effort for ") {
			begin, title = i+1, s
		}
		if strings.HasPrefix(s, "Only showing models from configured providers.") || strings.HasPrefix(s, "Scope: ") {
			begin, title = i+1, "Select model"
		}
		if begin >= 0 {
			break
		}
	}
	if begin < 0 {
		return nil
	}
	q := &remote.Question{Context: title, Editor: "picker", Selected: -1, Cancel: true, Previous: "\x1b[A", Next: "\x1b[B"}
	for _, raw := range lines[begin : end-1] {
		s := clean(raw)
		selected := false
		for _, p := range []string{"❯", "›", ">", "▸", "▶", "→"} {
			if strings.HasPrefix(s, p) {
				s, selected = strings.TrimSpace(strings.TrimPrefix(s, p)), true
				break
			}
		}
		m := pickerOption.FindStringSubmatch(s)
		if m == nil && (title == "Thinking Level" || title == "Select model") {
			// Pi rows have no number: models end in a provider badge,
			// thinking rows start with one of the CLI's level names.
			label := strings.TrimSpace(strings.TrimPrefix(s, "✓"))
			first, _, _ := strings.Cut(label, " ")
			level := false
			switch first {
			case "off", "minimal", "low", "medium", "high", "xhigh", "max":
				level = title == "Thinking Level"
			}
			if level || strings.Contains(label, "[") && strings.Contains(label, "]") && !strings.HasPrefix(label, "(") {
				m = []string{s, fmt.Sprint(len(q.Options) + 1), label}
			}
		}
		if m == nil {
			if strings.Contains(s, "←/→") && strings.Contains(strings.ToLower(s), "effort") {
				q.Context += "\n" + s
			}
			continue
		}
		if selected {
			if q.Selected >= 0 {
				return nil
			}
			q.Selected = len(q.Options)
		}
		q.Options = append(q.Options, remote.Option{Key: m[1], Label: m[2]})
		q.Custom = append(q.Custom, false)
		q.Checked = append(q.Checked, false)
	}
	if q.Selected < 0 || len(q.Options) == 0 {
		return nil
	}
	// The footer advertises whether selection changes the global default.
	if strings.Contains(hint, "s to use this session") {
		q.Clear = "s"
	}
	q.FP = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%v/%s", q.Context, q.Options, hint))))
	q.State = fmt.Sprintf("%s/%d", q.FP, q.Selected)
	return q
}

func parseChatQuestion(text string) *remote.Question {
	if q := parseChatPicker(text); q != nil {
		return q
	}
	if q := remote.ParseQuestion(text); q != nil {
		return q
	}
	if p := remote.ParsePrompt(text); p != nil {
		return p.ToQuestion()
	}
	return nil
}

// Toolbar actions leave the message and attachments intact. They use the same
// checked PTY delivery as slash commands and never start another agent.
func (a *App) openChatSetting(id string, v *chatView, effort bool) {
	if !a.canChatSend(id, v) || v.sending || len(v.outbox) > 0 || v.working {
		return
	}
	adapter := agentregistry.Get(v.agent)
	if adapter == nil || adapter.Commands == nil {
		return
	}
	command := adapter.Commands.Model
	if effort {
		command = adapter.Commands.Effort
	}
	if command == "" {
		return
	}
	draft, attachments := v.draft, v.attachments
	v.attachments = nil
	a.sendChat(id, v, command)
	v.draft, v.attachments = draft, attachments
}
