package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

// Runtime observations are separate from the person's completion decision.
// Unknown/disconnected terminals never imply either work or success.
func taskStatusLabel(status string) string {
	switch status {
	case "working":
		return T("In progress")
	case "active":
		return T("Session open")
	case "waiting":
		return T("Waiting for you")
	case "review":
		return T("Ready to review")
	case "failed":
		return T("Failed")
	case "stopped":
		return T("Stopped")
	case "offline":
		return T("Not connected")
	case "done":
		return T("Completed")
	case "merged":
		return T("Merged")
	case "merging":
		return T("Merging…")
	case "merge_conflict":
		return T("Merge conflicts")
	case "merge_failed":
		return T("Merge needs attention")
	case "merge_changed":
		return T("Review new changes")
	default:
		return T("To do")
	}
}

func taskStatusGroup(status string) int {
	switch status {
	case "waiting", "failed", "stopped", "offline", "merge_conflict", "merge_failed":
		return 0
	case "review", "merge_changed":
		return 1
	case "working", "active", "merging":
		return 2
	case "done", "merged":
		return 4
	default:
		return 3
	}
}

func (a *App) taskLive(t workspace.Task) (string, *liveSession) {
	if l := a.live[t.TerminalID]; l != nil && !l.History && l.Running {
		return t.TerminalID, l
	}
	if t.SessionID != "" {
		for id, l := range a.live {
			if !l.History && l.Running && l.SessionID == t.SessionID {
				return id, l
			}
		}
	}
	if l := a.live[t.TerminalID]; l != nil && !l.History {
		return t.TerminalID, l
	}
	return "", nil
}

func (a *App) taskStatus(t workspace.Task) string {
	if t.Done {
		if t.Status == "merged" {
			return "merged"
		}
		return "done"
	}
	if t.Status == "merging" && !a.taskBusy(t.ID) {
		return "merge_failed"
	}
	if strings.HasPrefix(t.Status, "merge") {
		return t.Status
	}
	if !t.Started.IsZero() {
		_, l := a.taskLive(t)
		if l == nil || l.Lost {
			if t.Status == "review" || t.Status == "failed" || t.Status == "stopped" {
				return t.Status
			}
			return "offline"
		}
	}
	if t.Status == "" || t.Status == "done" {
		return "todo"
	}
	return t.Status
}

func taskObservedStatus(l *liveSession) (string, string) {
	if l.Lost {
		return "", ""
	}
	if l.StartErr != "" {
		return "failed", l.StartErr
	}
	if !l.Running {
		if l.ExitCode != 0 {
			return "failed", Tf("Exited · %d", l.ExitCode)
		}
		return "stopped", ""
	}
	switch l.Status.State {
	case "working":
		return "working", l.Status.Msg
	case "blocked", stateAttention:
		return "waiting", l.Status.describe()
	case "done":
		return "review", l.Status.Msg
	case "error":
		return "failed", l.Status.describe()
	}
	return "active", ""
}

// Keep a merge result visible until a new agent turn actually starts. Pending
// Git merges always keep their ownership and conflict state, even across turns.
func (a *App) taskObservationAllowed(t workspace.Task, id string, l *liveSession) bool {
	if t.Merge != nil {
		return false
	}
	if !strings.HasPrefix(t.Status, "merge") {
		return true
	}
	if l == nil || l.Lost || !l.Running {
		return false
	}
	if l.Status.Since.After(t.Updated) {
		switch l.Status.State {
		case "working", "blocked", stateAttention:
			return true
		}
	}
	if l.Status.State == "" {
		v := a.boardActivity.views[id]
		return v != nil && time.UnixMilli(v.value.At).After(t.Updated) && a.taskActivityStatus(id, l, t) == "working"
	}
	return false
}

// Only tasks associated with a terminal are revisited on steady frames. No I/O,
// transcript readers or scans over the backlog are added to rendering.
func (a *App) syncTaskTracking() {
	b := &a.tasks
	if !b.trackingReady || b.trackingCount != len(a.state.Tasks) {
		b.tracked = b.tracked[:0]
		clear(b.statuses)
		for i, t := range a.state.Tasks {
			if !t.Done && !t.Started.IsZero() {
				b.tracked = append(b.tracked, i)
			}
		}
		b.trackingReady, b.trackingCount = true, len(a.state.Tasks)
	}
	if b.statuses == nil {
		b.statuses = map[string]string{}
	}
	changed := false
	for _, i := range b.tracked {
		t := &a.state.Tasks[i]
		id, l := a.taskLive(*t)
		if !a.taskObservationAllowed(*t, id, l) {
			continue
		}
		if l != nil {
			status, message := taskObservedStatus(l)
			if status == "active" {
				if observed := a.taskActivityStatus(id, l, *t); observed != "" {
					status = observed
					if observed == "review" {
						message = a.boardActivity.views[id].value.Text
					}
				}
			}
			// A turn submitted for review remains reviewable after process exit.
			if (status == "stopped" || status == "active") && t.Status == "review" {
				status, message = t.Status, t.StatusMessage
			}
			if status != "" {
				changed = t.RecordStatus(status, taskStatusMessage(message), time.Now()) || changed
			}
		}
		status := a.taskStatus(*t)
		if b.statuses[t.ID] != status {
			b.statuses[t.ID], b.ready = status, false
		}
	}
	if changed {
		b.ready = false
		a.save()
	}
}

func taskStatusMessage(message string) string {
	r := []rune(strings.TrimSpace(message))
	if len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return string(r)
}

// Called before terminal status can be acknowledged/cleared or its process
// removed, including while the native window is occluded.
func (a *App) recordTaskTerminal(id string, l *liveSession) {
	status, message := taskObservedStatus(l)
	if status == "" {
		return
	}
	changed := false
	for i := range a.state.Tasks {
		t := &a.state.Tasks[i]
		if t.Done || t.Started.IsZero() || t.TerminalID != id && (t.SessionID == "" || t.SessionID != l.SessionID) || !a.taskObservationAllowed(*t, id, l) {
			continue
		}
		if current, live := a.taskLive(*t); live != nil && live.Running && current != id {
			continue
		}
		if (status == "stopped" || status == "active") && t.Status == "review" {
			continue
		}
		changed = t.RecordStatus(status, taskStatusMessage(message), time.Now()) || changed
	}
	if changed {
		a.tasksChanged()
	}
}

// Logs may fill the gap for a CLI without a terminal status protocol. Old
// transcript tails, individual tool failures and silence cannot imply success.
func (a *App) taskActivityStatus(id string, l *liveSession, t workspace.Task) string {
	v := a.boardActivity.views[id]
	if v == nil || v.source.Live != l || v.source.PID != l.Detected.PID || v.source.Gen != l.gen {
		return ""
	}
	at := time.UnixMilli(v.value.At)
	if v.value.At <= 0 || at.Before(t.Started.Add(-3*time.Second)) || at.Before(l.DetectedAt.Add(-3*time.Second)) || at.Before(l.Status.Since) {
		return ""
	}
	switch v.value.State {
	case "finished":
		return "review"
	case "interrupted":
		return "stopped"
	case "processing", "running", "progress":
		if time.Since(at) < 2*time.Minute {
			return "working"
		}
	}
	return ""
}

func (a *App) taskTrackingRows() {
	b := &a.tasks
	b.progressRows = b.progressRows[:0]
	groups := [5][]workspace.Task{}
	query := strings.ToLower(strings.TrimSpace(b.Query))
	for _, t := range a.state.Tasks {
		g := taskStatusGroup(a.taskStatus(t))
		if query != "" && !strings.Contains(strings.ToLower(t.Title+"\n"+t.Notes+"\n"+a.taskProjectName(t.ProjectID)+"\n"+t.Agent), query) {
			continue
		}
		if t.Done && !b.ShowDone || b.Filter > 0 && g != b.Filter-1 {
			continue
		}
		groups[g] = append(groups[g], t)
	}
	for g, items := range groups {
		if len(items) == 0 {
			continue
		}
		slices.SortStableFunc(items, func(x, y workspace.Task) int {
			if x.Quadrant != y.Quadrant {
				return x.Quadrant - y.Quadrant
			}
			xAt, yAt := x.Updated, y.Updated
			if xAt.IsZero() {
				xAt = x.Created
			}
			if yAt.IsZero() {
				yAt = y.Created
			}
			return yAt.Compare(xAt)
		})
		b.progressRows = append(b.progressRows, taskProgressRow{group: g, count: len(items)})
		for _, t := range items {
			b.progressRows = append(b.progressRows, taskProgressRow{task: t, group: g})
		}
	}
}

type taskProgressRow struct {
	task         workspace.Task
	group, count int
}

func (a *App) taskTracksTerminal(id string, l *liveSession) bool {
	for _, i := range a.tasks.tracked {
		t := a.state.Tasks[i]
		if t.TerminalID == id || t.SessionID != "" && t.SessionID == l.SessionID {
			return true
		}
	}
	return false
}

func (a *App) taskProgressView(c *ui.Context) {
	b := &a.tasks
	rows := b.progressRows
	names := []string{T("Needs you"), T("Ready to review"), T("In progress"), T("To do"), T("Completed")}
	b.progressList.Key = func(i int) any {
		if rows[i].count > 0 {
			return names[rows[i].group]
		}
		return rows[i].task.ID
	}
	ui.List(c.Key("task-progress"), &b.progressList, len(rows), func(i int) {
		r := rows[i]
		if r.count > 0 {
			ui.Row(c.Key(names[r.group])).Height(38).Padding(8, 10, 0, 10).Gap(8).Children(func() {
				ui.Text(c, names[r.group]).FontSize(textLabel).FontWeight(600).TextColor(muted)
				ui.Textf(c, "%d", r.count).FontSize(textSmall).TextColor(faint)
			})
		} else {
			a.taskCard(c.Key(r.task.ID), r.task)
		}
	}).Grow(1).MinHeight(0).Gap(3).Children(func() {
		if len(rows) == 0 {
			ui.Column(c).Fill().Center().Children(func() { ui.Text(c, T("No tasks")).TextColor(faint) })
		}
	})
}

func (a *App) taskProgressMeta(c *ui.Context, t workspace.Task) {
	status := a.taskStatus(t)
	ui.Row(c).Height(20).Gap(7).FillWidth().Children(func() {
		col, mark := faint, markStill
		switch status {
		case "working", "merging":
			col, mark = accent, markTurning
		case "waiting":
			col, mark = lamp, markPulsing
		case "failed", "merge_failed", "merge_conflict":
			col = red
		case "review", "done", "merged":
			col = green
		}
		activityMark(c, mark, col, 6)
		ui.Text(c, taskStatusLabel(status)).FontSize(textSmall).TextColor(muted).SingleLine()
		if a.tasks.View == 0 {
			context := a.taskProjectName(t.ProjectID)
			if t.Agent != "" {
				if context != "" {
					context += " · "
				}
				context += t.Agent
			}
			if context != "" {
				ui.Text(c, "· "+context).FontSize(textSmall).TextColor(faint).SingleLine().MinWidth(0)
			}
		}
		ui.Box(c).Grow(1)
		at := t.Updated
		if id, l := a.taskLive(t); l != nil && l.Running && !l.Lost {
			if v := a.boardActivity.views[id]; v != nil && v.source.Live == l && v.value.At > at.UnixMilli() {
				at = time.UnixMilli(v.value.At)
			}
		}
		if at.IsZero() {
			at = t.Created
		}
		if !at.IsZero() {
			ui.Text(c, taskUpdatedLabel(at)).FontSize(textSmall).TextColor(faint).Tooltip(at.Local().Format("2006-01-02 15:04:05")).SingleLine().Shrink(0)
		}
	})
	message := t.StatusMessage
	if id, l := a.taskLive(t); l != nil && l.Running && !l.Lost && status != "waiting" && status != "failed" && !strings.HasPrefix(status, "merge") {
		if activity, _ := a.cardActivity(id, l); activity != "" {
			message = activity
		}
	}
	if message != "" && !t.Done {
		ui.Text(c, message).FontSize(textSmall).TextColor(muted).SingleLine().FillWidth().Tooltip(message)
	}
}

func taskUpdatedLabel(at time.Time) string {
	d := time.Since(at)
	if d < time.Minute {
		return T("Just now")
	}
	if d < time.Hour {
		return Tf("%dm ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return Tf("%dh ago", int(d.Hours()))
	}
	return at.Local().Format("01-02 15:04")
}

func (a *App) taskHistoryView(c *ui.Context, t workspace.Task) {
	a.taskProgressMeta(c, t)
	if len(t.History) == 0 {
		return
	}
	ui.Scroll(c.Key("task-history")).Label(T("Task history")).Height(116).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for i := len(t.History) - 1; i >= 0; i-- {
				e := t.History[i]
				ui.Row(c.Key(i)).Gap(12).FillWidth().AlignItems(ui.Start).Children(func() {
					ui.Text(c, e.At.Local().Format("01-02 15:04")).FontSize(textSmall).TextColor(faint).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, taskStatusLabel(e.Status)).FontSize(textSmall).TextColor(muted)
						if e.Message != "" {
							ui.Text(c, e.Message).FontSize(textSmall).TextColor(faint).MaxLines(2)
						}
					})
				})
			}
		})
	})
}
