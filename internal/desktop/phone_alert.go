package desktop

import (
	"strconv"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
)

func phoneAttention(state string) bool {
	return state == "blocked" || state == "done" || state == "error" || state == stateAttention
}

// Capture before Seen changes the desktop status. This path never reads a
// terminal or starts a monitor: question snapshots come from existing readers.
func (a *App) phoneStatusChanged(id string, l *liveSession, next agentStatus) {
	prev := l.phoneStatus
	if l.phoneRun != l.RunID {
		prev = agentStatus{}
		l.phoneFingerprint = ""
		l.phonePrompt = nil
		l.phonePending = nil
		l.phoneAlertActive = false
		l.phoneRun = l.RunID
	}
	l.phoneStatus = next
	if !phoneAttention(next.State) {
		l.phonePending = nil
		l.phoneAlertActive = false
		l.phoneFingerprint = ""
		l.phonePrompt = nil
		if a.phoneRunning() {
			a.phone.srv.InvalidateAlert(phoneSessionID(id, l), l.RunID)
		}
		return
	}
	if prev.State == next.State && prev.Kind == next.Kind && prev.Msg == next.Msg {
		return
	}
	a.queuePhoneAlert(id, l)
}

func phoneSessionID(id string, l *liveSession) string {
	if l.SessionID != "" {
		return l.SessionID
	}
	return id
}

func (a *App) queuePhoneAlert(id string, l *liveSession) {
	if a.watching(id) {
		a.dismissPhoneAlert(id, l)
		return
	}
	if !a.phoneRunning() && a.phoneAlertFn == nil {
		return
	}
	if l.RunID == "" {
		l.RunID = workspace.ID()
		l.phoneRun = l.RunID
	}
	l.phoneEvent++
	v := remote.Alert{ID: id, SessionID: phoneSessionID(id, l), RunID: l.RunID, EventID: l.RunID + ":" + strconv.FormatUint(l.phoneEvent, 10), Title: a.alertTitle(id, l), Body: l.phoneStatus.describe(), Prompt: l.phonePrompt}
	srv := a.phone.srv
	if srv != nil {
		v.Epoch = srv.Epoch()
	}
	l.phonePending = &v
	l.phoneAlertActive = true
	flush := func() {
		l.phoneAlertTimer = false
		pending := l.phonePending
		l.phonePending = nil
		if pending == nil || pending.RunID != l.RunID {
			return
		}
		// The person can return to the desktop during the coalescing delay,
		// before a frame has acknowledged this status.
		if a.watching(id) {
			a.dismissPhoneAlert(id, l)
			return
		}
		if a.phoneAlertFn != nil {
			a.phoneAlertFn(*pending)
			return
		}
		if a.phoneRunning() && a.phone.srv.Epoch() == pending.Epoch {
			a.phone.srv.Alert(*pending)
		}
	}
	if a.alertDelay == 0 {
		flush()
		return
	}
	if l.phoneAlertTimer {
		return
	}
	l.phoneAlertTimer = true
	time.AfterFunc(a.alertDelay, func() { a.post(flush) })
}

// Opening a desktop pane dismisses its pending phone reminder, including a
// provider retry. Keep the observed status/fingerprint so leaving the pane
// does not replay the same event. A remote Seen acknowledgement never calls
// this: one phone's view must not silence the other phones.
func (a *App) dismissPhoneAlert(id string, l *liveSession) {
	if l == nil || !l.phoneAlertActive {
		return
	}
	l.phonePending = nil
	l.phoneAlertActive = false
	if a.phoneRunning() {
		a.phone.srv.InvalidateAlert(phoneSessionID(id, l), l.RunID)
	}
}

// FP describes the question, not its moving selection/cursor state. The first
// observation decorates an existing status; a different question is a new event.
func (a *App) phoneObservedQuestion(id string, l *liveSession, q *remote.Question, prompt *remote.Prompt) {
	fp := ""
	if q != nil {
		fp = q.FP
	} else if prompt != nil {
		fp = prompt.FP
	}
	if fp == "" {
		if l.screenMisses >= 2 {
			l.phoneFingerprint = ""
			l.phonePrompt = nil
		}
		return
	}
	previous := l.phoneFingerprint
	l.phoneFingerprint, l.phonePrompt = fp, prompt
	if l.phonePending != nil {
		l.phonePending.Prompt = prompt
	}
	if previous != "" && previous != fp && phoneAttention(l.phoneStatus.State) {
		a.queuePhoneAlert(id, l)
	}
}
