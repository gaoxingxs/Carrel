package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"carrel/internal/agents"
	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type deviceCommand struct {
	ctx        context.Context
	generation uint64
	requests   []remote.Request
	done       func(error) // delivered on the UI thread, belongs to its original view
}

type deviceConversation struct {
	terminal                       bool
	id, token, run, wireID         string
	ctx                            context.Context
	cancel                         context.CancelFunc
	generation                     uint64
	entries                        []agents.Entry
	base                           uint64
	bytes                          int
	draft, err, diagnostic         string
	loading, unavailable, snapshot bool
	list                           ui.ListState
	md                             markdown.Options
	question                       chatView // question widget state only; no disk readers or local IDs
	questionAfter                  time.Time
	questionToken                  string
	receipt                        *deviceSubmission
	queryAfter                     time.Time
}

type deviceSubmission struct {
	token, id, text, state, err, epoch string
}

func (a *App) writeDevice(run *deviceRun, client *remote.Client) {
	for {
		select {
		case <-run.ctx.Done():
			return
		case command := <-run.commands:
			var err error
			for _, r := range command.requests {
				if err = command.ctx.Err(); err != nil {
					break
				}
				if err = client.Send(command.ctx, command.generation, r); err != nil {
					break
				}
			}
			if command.done != nil {
				a.post(func() { command.done(err) })
			}
		}
	}
}

func (a *App) queueDevice(v *deviceView, ctx context.Context, requests []remote.Request, done func(error)) bool {
	run := a.devices.run
	if run == nil || a.deviceView() != v || v.state != remote.ConnectionOnline || run.client == nil || !run.client.Current(v.generation) || ctx.Err() != nil {
		return false
	}
	select {
	case run.commands <- deviceCommand{ctx, v.generation, requests, done}:
		return true
	default:
		return false
	}
}

func (v *deviceView) conversation() *deviceConversation { return v.chats[v.session] }

func (v *deviceView) stopConversation(clearContent bool) {
	if chat := v.chats[v.chatID]; chat != nil {
		if chat.cancel != nil {
			chat.cancel()
			chat.cancel = nil
		}
		chat.generation, chat.token = 0, ""
		chat.questionToken = ""
		chat.question.question = nil
		chat.question.sending = false
		chat.question.questionSent, chat.question.questionNavigationState = "", ""
		if chat.receipt != nil && chat.receipt.state == "sending" {
			chat.receipt.state = "unknown"
		}
		if clearContent {
			chat.entries = nil
			chat.bytes = 0
			chat.md = markdown.Options{}
		}
	}
	v.chatID = ""
}

func (a *App) syncDeviceConversation() {
	v := a.deviceView()
	if v == nil || v.state != remote.ConnectionOnline || a.devices.run == nil {
		return
	}
	a.syncDeviceOperations(v)
	var entry remote.DirectoryEntry
	for _, e := range v.entries {
		if e.Kind == "session" && e.ID == v.session {
			entry = e
			break
		}
	}
	if entry.ID == "" {
		a.syncDeviceTerminal(v, entry)
		if v.chatID != "" {
			v.stopConversation(true)
			a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "close"}}, nil)
		}
		return
	}
	if v.chats == nil {
		v.chats = map[string]*deviceConversation{}
	}
	chat := v.chats[entry.ID]
	if chat == nil {
		chat = &deviceConversation{id: entry.ID, terminal: !entry.Chat, list: ui.ListState{FollowEnd: true}}
		v.chats[entry.ID] = chat
	}
	if a.syncDeviceTerminal(v, entry) {
		return
	}
	if v.chatID != entry.ID || chat.generation != v.generation || chat.run != entry.RunID {
		// Older targets cannot label subscriptions. A fresh connection makes
		// revisiting an identical ID safe even with delayed legacy messages.
		if v.legacyChatUsed && !slices.Contains(v.capabilities, remote.CapabilityChatStream) {
			a.selectDevice(v.target.ID)
			return
		}
		v.stopConversation(true)
		chat.ctx, chat.cancel = context.WithCancel(a.devices.run.ctx)
		chat.token, chat.run, chat.generation = workspace.ID(), entry.RunID, v.generation
		chat.loading, chat.unavailable, chat.snapshot = entry.Chat, !entry.Chat, entry.State == "stopped"
		chat.err, chat.diagnostic = "", ""
		chat.questionAfter, chat.queryAfter = time.Time{}, time.Time{}
		chat.wireID = entry.ID
		if !slices.Contains(v.capabilities, remote.CapabilityHistory) && entry.TerminalID != "" {
			chat.wireID = entry.TerminalID
		}
		v.chatID = entry.ID
		requests := []remote.Request{{T: "close"}, {T: "visible", On: true}}
		if entry.Chat {
			v.legacyChatUsed = !slices.Contains(v.capabilities, remote.CapabilityChatStream)
			requests = append(requests, remote.Request{T: "open", ID: chat.wireID, Token: chat.token})
		}
		if !a.queueDevice(v, chat.ctx, requests, nil) {
			v.stopConversation(false)
			return
		}
	}
	if entry.State == "running" && entry.RunID != "" && slices.Contains(v.capabilities, remote.CapabilityQuestions) && time.Now().After(chat.questionAfter) && !chat.question.sending {
		if a.queueDevice(v, chat.ctx, []remote.Request{{T: "question", ID: entry.ID, RunID: entry.RunID, Token: chat.token}}, nil) {
			chat.questionAfter = time.Now().Add(time.Second)
		}
	}
	if entry.State != "running" {
		chat.question.question = nil
	}
	if r := chat.receipt; r != nil && (r.state == "sending" || r.state == "unknown") && time.Now().After(chat.queryAfter) {
		if r.epoch != v.epoch {
			r.state = "unknown"
			chat.queryAfter = time.Now().Add(24 * time.Hour)
		} else if a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "submission", ID: r.id, Token: r.token}}, nil) {
			chat.queryAfter = time.Now().Add(2 * time.Second)
		}
	}
}

func (a *App) deviceChatMessage(v *deviceView, data json.RawMessage) {
	var msg struct {
		T, ID, Token, RunID, Text, State, Error string
		Reset, None, Snapshot                   bool
		Entries                                 []agents.Entry
		Question                                *remote.Question
	}
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	if msg.T == "submission" {
		for _, chat := range v.chats {
			r := chat.receipt
			if r == nil || r.token != msg.Token || r.id != msg.ID {
				continue
			}
			if msg.State != "sent" && msg.State != "sending" && msg.State != "failed" && msg.State != "unknown" {
				return
			}
			r.state, r.err = msg.State, msg.Error
			if r.state == "sent" && chat.draft == r.text {
				chat.draft = ""
			}
			return
		}
		return
	}
	chat := v.chats[v.chatID]
	if chat == nil || chat.generation != v.generation || chat.ctx == nil || chat.ctx.Err() != nil {
		return
	}
	if msg.T == "question-result" {
		if msg.ID != chat.id || msg.Token != chat.questionToken || msg.RunID != chat.run {
			return
		}
		chat.question.sending = false
		chat.question.questionErr = msg.Error
		if msg.Error == "" && chat.question.question != nil {
			chat.question.questionSent = chat.question.question.FP
			chat.question.questionSentAt = time.Now()
		}
		chat.questionAfter = time.Time{}
		return
	}
	if msg.T == "question" {
		if msg.ID != chat.id || msg.Token != chat.token || msg.RunID != chat.run {
			return
		}
		if !validDeviceQuestion(msg.Question) {
			chat.question.questionErr = T("Invalid device response")
			return
		}
		chat.question.question = msg.Question
		if q := msg.Question; q == nil || q.FP != chat.question.questionSent || chat.question.questionNavigationState != "" && q.State != chat.question.questionNavigationState {
			chat.question.questionSent = ""
			chat.question.questionNavigationState = ""
		} else if time.Since(chat.question.questionSentAt) > 4*time.Second {
			chat.question.questionSent = ""
			chat.question.questionErr = T("The CLI did not confirm the change. Your answer is saved; review and retry.")
		}
		return
	}
	if msg.ID != chat.wireID || slices.Contains(v.capabilities, remote.CapabilityChatStream) && msg.Token != chat.token {
		return
	}
	switch msg.T {
	case "chat":
		chat.loading, chat.unavailable, chat.snapshot, chat.err = false, msg.None, msg.Snapshot, msg.Error
		if msg.Reset {
			chat.entries = nil
			chat.bytes = 0
			chat.base = 0
		}
		for _, e := range msg.Entries {
			if len(e.Text) > 64<<10 || len(e.Tool) > 1024 {
				chat.err = T("Invalid device response")
				continue
			}
			chat.entries = append(chat.entries, e)
			chat.bytes += len(e.Text) + len(e.Tool)
		}
		for len(chat.entries) > 300 || chat.bytes > 2<<20 {
			e := chat.entries[0]
			chat.bytes -= len(e.Text) + len(e.Tool)
			chat.entries[0] = agents.Entry{}
			chat.entries = chat.entries[1:]
			chat.base++
		}
	case "diagnostic":
		chat.diagnostic = msg.Text
	}
}

func validDeviceQuestion(q *remote.Question) bool {
	if q == nil {
		return true
	}
	if len(q.Options) > 100 || len(q.Fields) > 100 || len(q.Context) > 64<<10 || q.Selected < -1 || q.Selected >= len(q.Options) && len(q.Options) > 0 {
		return false
	}
	return len(q.Checked) == len(q.Options) && len(q.Custom) == len(q.Options)
}

func (a *App) deviceCanSend(v *deviceView, chat *deviceConversation) bool {
	if a.deviceView() != v || v.chatID != chat.id || v.state != remote.ConnectionOnline || !remote.CanOperate(v.role) || chat.generation != v.generation || chat.ctx == nil || chat.ctx.Err() != nil {
		return false
	}
	for _, e := range v.entries {
		if e.Kind == "session" && e.ID == chat.id {
			return e.State == "running" && e.RunID == chat.run
		}
	}
	return false
}

func (a *App) sendDeviceMessage(v *deviceView, chat *deviceConversation) bool {
	if !a.deviceCanSend(v, chat) || !slices.Contains(v.capabilities, remote.CapabilityMessages) || chat.question.question != nil {
		return false
	}
	if chat.receipt != nil && (chat.receipt.state == "sending" || chat.receipt.state == "unknown") {
		return false
	}
	text := chat.draft
	if strings.TrimSpace(text) == "" || !validQuestionText(text) {
		return false
	}
	r := &deviceSubmission{token: workspace.ID(), id: chat.id, text: text, state: "sending", epoch: v.epoch}
	if !slices.Contains(v.capabilities, remote.CapabilityChatStream) {
		r.id = chat.wireID
	}
	chat.receipt = r
	if !a.queueDevice(v, a.devices.run.ctx, []remote.Request{{T: "submit", ID: r.id, RunID: chat.run, Token: r.token, Data: text}}, func(err error) {
		if err != nil && chat.receipt == r {
			r.state, r.err = "unknown", T("Delivery could not be confirmed")
		}
	}) {
		chat.receipt = nil
		return false
	}
	chat.queryAfter = time.Now().Add(2 * time.Second)
	return true
}

func (a *App) answerDeviceQuestion(v *deviceView, chat *deviceConversation, answer chatQuestionAnswer) {
	q := chat.question.question
	if q == nil || !a.deviceCanSend(v, chat) || !slices.Contains(v.capabilities, remote.CapabilityQuestions) || chat.question.sending || q.FP == chat.question.questionSent {
		return
	}
	if err := validateQuestionAnswer(q, answer); err != nil {
		chat.question.questionErr = err.Error()
		return
	}
	chat.questionToken = workspace.ID()
	token := chat.questionToken
	chat.question.questionNavigationState = ""
	if answer.Navigate != "" {
		chat.question.questionNavigationState = q.State
	}
	chat.question.sending, chat.question.questionErr = true, ""
	if !a.queueDevice(v, chat.ctx, []remote.Request{{T: "answer-question", ID: chat.id, RunID: chat.run, Token: chat.questionToken, QuestionState: q.State, Answer: &answer}}, func(err error) {
		if err != nil && chat.questionToken == token {
			chat.question.sending = false
			chat.question.questionErr = T("Delivery could not be confirmed")
		}
	}) {
		chat.question.sending = false
	}
}

var errRemoteImage = errors.New("remote images require a host content source")
