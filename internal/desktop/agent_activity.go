package desktop

import (
	"slices"
	"strings"
	"time"

	"carrel/internal/agents"
)

type activitySource struct {
	ID, Session, Agent, Path string
	Live                     *liveSession
	PID, Gen                 int
}

type activityView struct {
	source activitySource
	value  agents.Activity
}

type activityBoard struct {
	targets  chan []activitySource
	sources  []activitySource
	views    map[string]*activityView
	revision uint64 // invalidates cached phone boards when summaries or sources change
}

// The board has one worker, independent of Chat readers (which pause while
// it is open). Unfinished tasks keep their own readers while running; without
// a board, phone or tracked task consumer, all readers are released.
func (a *App) syncAgentActivities() {
	var sources []activitySource
	if a.overviewShown() || a.phoneRunning() || len(a.tasks.tracked) > 0 {
		for id, l := range a.live {
			if !a.overviewShown() && !a.phoneRunning() && !a.taskTracksTerminal(id, l) {
				continue
			}
			if !l.Running || l.History || l.Lost {
				continue
			}
			s := a.chatSource(id)
			if s == nil || s.SourcePath == "" || !agents.HasConversation(s.Agent) {
				continue
			}
			sources = append(sources, activitySource{id, s.ID, s.Agent, s.SourcePath, l, l.Detected.PID, l.gen})
		}
	}
	slices.SortFunc(sources, func(x, y activitySource) int { return strings.Compare(x.ID, y.ID) })
	b := &a.boardActivity
	if slices.Equal(sources, b.sources) {
		return
	}
	if b.targets == nil {
		b.targets, b.views = make(chan []activitySource, 1), map[string]*activityView{}
		go a.readAgentActivities(b.targets)
	}
	next := make(map[string]*activityView, len(sources))
	for _, source := range sources {
		v := b.views[source.ID]
		if v == nil || v.source != source {
			v = &activityView{source: source}
		}
		next[source.ID] = v
	}
	b.views, b.sources = next, sources
	b.revision++
	select {
	case <-b.targets:
	default:
	}
	b.targets <- sources
}

func (a *App) readAgentActivities(targets <-chan []activitySource) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	ticker.Stop()
	type reader struct {
		source activitySource
		log    agents.ActivityReader
		sent   agents.Activity
	}
	readers := map[string]*reader{}
	for {
		resend := false
		select {
		case <-a.ctx.Done():
			return
		case sources := <-targets:
			// The UI can close and reopen before this worker consumes the
			// empty list. Its new views still need our unchanged summaries.
			resend = true
			next := make(map[string]*reader, len(sources))
			for _, source := range sources {
				r := readers[source.ID]
				if r == nil || r.source != source {
					r = &reader{source: source, log: agents.ActivityReader{Agent: source.Agent, Path: source.Path}}
				}
				next[source.ID] = r
			}
			readers = next
			if len(readers) == 0 {
				ticker.Stop()
				continue
			}
			ticker.Reset(500 * time.Millisecond)
		case <-ticker.C:
		}
		var changed []activityView
		for _, r := range readers {
			if a.ctx.Err() != nil {
				return
			}
			_ = r.log.Scan(a.ctx)
			if r.log.Value != r.sent || resend {
				r.sent = r.log.Value
				changed = append(changed, activityView{r.source, r.sent})
			}
		}
		if len(changed) == 0 {
			continue
		}
		// At most one update is queued even while the native window sleeps.
		done := make(chan struct{})
		a.post(func() {
			defer close(done)
			for _, update := range changed {
				v := a.boardActivity.views[update.source.ID]
				if v != nil && v.source == update.source {
					v.value = update.value
					a.boardActivity.revision++
				}
			}
			a.syncTaskTracking()
		})
		select {
		case <-a.ctx.Done():
			return
		case <-done:
		}
	}
}

func (a *App) cardActivity(id string, l *liveSession) (string, bool) {
	v := a.boardActivity.views[id]
	if v == nil || v.source.Live != l || v.source.PID != l.Detected.PID || v.source.Gen != l.gen {
		return "", false
	}
	value := v.value
	if value.State == "running" || value.State == "processing" {
		// A log tail can end in an interrupted tool from an earlier process.
		// Without recent evidence, describe the observation without claiming
		// that it is still executing. Long running tools remain live when the
		// terminal itself reports that work continues.
		beforeProcess := value.At > 0 && value.At < l.DetectedAt.Add(-3*time.Second).UnixMilli()
		stale := value.At > 0 && time.Since(time.UnixMilli(value.At)) > 2*time.Minute && l.Status.State != "working"
		if beforeProcess || stale || l.Status.State == "done" || l.Status.State == "idle" || l.Status.State == "error" {
			if value.State == "processing" {
				return "", false
			}
			value.State = "recent"
		}
	}
	return activityDescription(value), value.State == "failed"
}

func activityDescription(value agents.Activity) string {
	r := agents.ChatRef{Tool: value.Tool, Target: value.Target}
	target := toolShown(r)
	switch value.State {
	case "processing":
		return T("Processing…")
	case "progress":
		return value.Text
	case "finished":
		if value.Text != "" {
			return Tf("Replied: %s", value.Text)
		}
		return ""
	case "interrupted":
		return T("Interrupted")
	case "completed":
		return Tf("Completed: %s", toolLabel(r))
	case "failed":
		if target == "" {
			target = value.Tool
		}
		return Tf("Failed: %s", target)
	case "recent":
		return Tf("Last activity: %s", toolLabel(r))
	case "running":
		kind := toolKindOf(value.Tool)
		if target == "" {
			if kind == kindOther || kind == kindMCP {
				return Tf("Calling %s", value.Tool)
			}
			return kind.clause(1, true)
		}
		switch kind {
		case kindRead:
			return Tf("Reading %s", target)
		case kindEdit:
			return Tf("Editing %s", target)
		case kindSearch:
			return Tf("Searching %s", target)
		case kindList:
			return Tf("Listing %s", target)
		case kindCommand:
			return Tf("Running %s", target)
		case kindWeb:
			return Tf("Browsing %s", target)
		}
		return Tf("Calling %s", value.Tool) + " · " + target
	}
	return ""
}
