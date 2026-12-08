package desktop

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carrel/internal/agents"
	"github.com/egoist/mygo/ui"
)

// Escape goes to the same CLI as terminal input, including herdr-core.
// Invalidate staged input immediately, before checking the process off-thread,
// so an Enter or questionnaire step cannot follow the user's cancellation.
func (a *App) escapeChat(id string, v *chatView) bool {
	if v.outline {
		v.closeSearch()
		return true
	}
	if v.child != nil || !v.active || v.terminal || !a.chatProcessAvailable(id, v) {
		return false
	}
	if v.escaping {
		return true
	}
	l := a.live[id]
	term, gen, detected, root := l.Term, l.gen, l.Detected, l.ShellPID
	l.lastInput = time.Now()
	input := l.lastInput
	v.escaping, v.paste = true, nil
	for _, o := range v.outbox {
		if o.state == outWaiting {
			o.state, o.err = outFailed, T("Interrupted")
		}
	}
	go func() {
		ok := a.checkChatProcess(detected, root)
		deadline := time.Now().Add(time.Second)
		a.post(func() {
			v.escaping = false
			cur := a.chats[id]
			if cur == nil {
				return
			}
			cur.escaping = false
			if !ok || time.Now().After(deadline) || a.live[id] != l || l.gen != gen || l.Detected != detected || l.lastInput != input || !cur.active || cur.terminal || !a.chatProcessAvailable(id, cur) {
				return
			}
			term.Send([]byte("\x1b"))
			l.lastInput = time.Now()
			cur.questionAfter, cur.questionUntil = time.Time{}, time.Now().Add(3*time.Second)
		})
	}()
	return true
}

type chatHistoryEntry struct {
	ref agents.ChatRef
	out *chatOutgoing
}

// Transcript entries keep only references; bodies use the existing background
// reader. Recent submissions also retain commands and attachments after the
// outbox disappears. Both the navigation snapshot and local history are bounded.
type chatHistory struct {
	sent         []*chatOutgoing
	entries      []chatHistoryEntry
	pos          int
	draft, shown string
	attachments  []string
	pending      bool
}

func (h *chatHistory) reset() {
	h.entries, h.attachments = nil, nil
	h.pos, h.draft, h.shown, h.pending = 0, "", "", false
}

func (h *chatHistory) remember(o *chatOutgoing) {
	h.reset()
	h.sent = append(h.sent, o)
	bytes, first := 0, len(h.sent)
	for first > 0 && len(h.sent)-first < 100 {
		n := len(h.sent[first-1].text) + len(h.sent[first-1].draft)
		if bytes+n > 1<<20 {
			break
		}
		bytes += n
		first--
	}
	h.sent = slices.Delete(h.sent, 0, first)
}

func (v *chatView) historyEntries() []chatHistoryEntry {
	var entries []chatHistoryEntry
	matched := map[*chatOutgoing]bool{}
	for n := max(0, len(v.users)-100); n < len(v.users); n++ {
		e := chatHistoryEntry{ref: v.userRef(n)}
		for _, o := range v.history.sent {
			if o.want == n+1 && o.historyPath == v.path && strings.HasPrefix(strings.Join(strings.Fields(o.text), " "), strings.TrimSuffix(e.ref.Preview, "…")) {
				e.out, matched[o] = o, true
				break
			}
		}
		entries = append(entries, e)
	}
	// Insert commands (which have no transcript row) before the next local
	// submission that does, preserving their order after later turns arrive.
	insert := len(entries)
	for i := len(v.history.sent) - 1; i >= 0; i-- {
		o := v.history.sent[i]
		if matched[o] {
			insert = slices.IndexFunc(entries, func(e chatHistoryEntry) bool { return e.out == o })
			continue
		}
		if !matched[o] && (o.want == 0 || o.historyPath != v.path || o.want > len(v.users)) {
			entries = slices.Insert(entries, insert, chatHistoryEntry{out: o})
		}
	}
	return entries
}

func (v *chatView) chatHistoryKey(k ui.TextKey, frameText string, start, end int) bool {
	if k.Mods != 0 || k.Key != ui.KeyUp && k.Key != ui.KeyDown {
		return false
	}
	text := k.Text()
	// Selection belongs to the last frame. If typing got ahead of it, let
	// the editor move rather than use an obsolete caret to replace a draft.
	if text != frameText || start != end {
		return false
	}
	runes := []rune(text)
	if end > len(runes) || k.Key == ui.KeyUp && strings.ContainsRune(string(runes[:end]), '\n') || k.Key == ui.KeyDown && strings.ContainsRune(string(runes[end:]), '\n') {
		return false
	}
	h := &v.history
	if h.entries != nil && text != h.shown {
		h.reset()
	}
	if h.entries == nil {
		if k.Key == ui.KeyDown {
			return false
		}
		h.entries = v.historyEntries()
		if len(h.entries) == 0 {
			return false
		}
		h.pos, h.draft, h.shown = len(h.entries), text, text
		h.attachments = slices.Clone(v.attachments)
	}
	if k.Key == ui.KeyUp {
		h.pos = max(0, h.pos-1)
	} else {
		h.pos = min(len(h.entries), h.pos+1)
	}
	h.pending = true
	return true
}

func (a *App) chatHistoryInput(v *chatView, input *ui.TextAreaElement) {
	h := &v.history
	if !h.pending {
		return
	}
	if v.draft != h.shown || !input.Focused() {
		h.reset()
		return
	}
	text, attachments := h.draft, h.attachments
	if h.pos < len(h.entries) {
		e := h.entries[h.pos]
		if e.out != nil {
			text, attachments = e.out.draft, e.out.attachments
		} else {
			if i, ok := v.ids[e.ref.ID]; !ok || v.refs[i] != e.ref {
				h.reset()
				return
			}
			var ready bool
			text, ready = v.body(e.ref)
			if !ready {
				return
			}
			if v.bodies[e.ref.ID].err {
				h.reset()
				return
			}
			attachments = nil
		}
	}
	input.ReplaceText(0, utf8.RuneCountInString(v.draft), text)
	runes := []rune(text)
	input.SetTextSelection(len(runes), len(runes))
	v.attachments = slices.Clone(attachments)
	h.shown, h.pending = text, false
	word := len(runes)
	for word > 0 && !unicode.IsSpace(runes[word-1]) {
		word--
	}
	v.complete = chatComplete{dismissed: word + 1}
	if h.pos == len(h.entries) {
		h.reset()
	}
}
