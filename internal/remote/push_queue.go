package remote

import (
	"context"
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"
)

const (
	pushConcurrency = 4
	pushQueueLimit  = 128
	pushDeviceLimit = 8
	pushQueueLife   = 120 * time.Second
	pushDedupeLimit = 4096
)

type pushJob struct {
	device       string
	revision     uint64
	epoch        string
	alert        Alert
	requestID    string
	sequence     uint64
	due, expires time.Time
	attempt      int
	cancel       context.CancelFunc
	invalidated  bool
}

type pushCompletion struct {
	job     *pushJob
	outcome pushOutcome
}

type pushDedupeEntry struct {
	key   string
	until time.Time
}

// Queue and active are guarded by Server.mu. One dispatcher owns its timer.
type pushDispatcher struct {
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	wake        chan struct{}
	completed   chan pushCompletion
	queue       []*pushJob
	active      map[string]*pushJob
	dedupe      map[string]time.Time
	dedupeOrder [pushDedupeLimit]pushDedupeEntry
	dedupeNext  int
}

func (s *Server) startPushLocked() {
	ctx, cancel := context.WithCancel(context.Background())
	q := &pushDispatcher{ctx: ctx, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), completed: make(chan pushCompletion, pushConcurrency), active: map[string]*pushJob{}, dedupe: map[string]time.Time{}}
	s.pushQueue = q
	s.pushResults, s.pushTests, s.pushLastTest = map[string]PushResult{}, map[string]pushTestRecord{}, map[string]time.Time{}
	go s.dispatchPush(q)
}

func (q *pushDispatcher) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (s *Server) cancelDevicePushLocked(device string) {
	q := s.pushQueue
	if q == nil {
		return
	}
	q.queue = slices.DeleteFunc(q.queue, func(j *pushJob) bool { return j.device == device })
	if j := q.active[device]; j != nil && j.cancel != nil {
		j.cancel()
	}
	q.signal()
}

// Alert only enqueues immutable, bounded snapshots; it does no network work.
func (s *Server) Alert(a Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv == nil {
		return
	}
	if a.Epoch != "" && a.Epoch != s.epoch {
		return
	}
	a.HostID, a.Epoch = HostIdentity(s.key.Public), s.epoch
	if s.info.Name != "" && a.ID != "" {
		a.Title = s.info.Name + " · " + a.Title
	}
	for _, d := range s.devices {
		if d.Push != nil && !s.pushViewingLocked(d.ID, a) {
			s.enqueuePushLocked(d, a, "")
		}
	}
}

// InvalidateAlert drops queued work when a run/question genuinely moves on.
// Reading a status is deliberately not an invalidation.
func (s *Server) InvalidateAlert(session, run string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.pushQueue
	if q == nil {
		return
	}
	q.queue = slices.DeleteFunc(q.queue, func(j *pushJob) bool {
		if j.requestID == "" && j.alert.SessionID == session && j.alert.RunID == run {
			s.recordPushLocked(j, pushOutcome{state: "failed", code: "superseded"})
			return true
		}
		return false
	})
	for _, j := range q.active {
		if j.requestID == "" && j.alert.SessionID == session && j.alert.RunID == run {
			// An accepted request cannot be recalled, but a late 5xx must not
			// requeue this resolved event.
			s.recordPushLocked(j, pushOutcome{state: "unknown", code: "superseded"})
			j.invalidated = true
		}
	}
	q.signal()
}

func (s *Server) enqueuePushLocked(d Device, a Alert, requestID string) {
	q := s.pushQueue
	retired, gone := s.pushGone[d.ID]
	if q == nil || q.ctx.Err() != nil || d.Push == nil || gone && retired == d.PushRevision {
		return
	}
	now := s.now()
	if a.EventID != "" {
		key := d.ID + ":" + a.EventID
		if until, ok := q.dedupe[key]; ok && now.Before(until) {
			return
		}
		old := q.dedupeOrder[q.dedupeNext]
		if old.key != "" && q.dedupe[old.key].Equal(old.until) {
			delete(q.dedupe, old.key)
		}
		until := now.Add(time.Hour)
		q.dedupe[key] = until
		q.dedupeOrder[q.dedupeNext] = pushDedupeEntry{key, until}
		q.dedupeNext = (q.dedupeNext + 1) % pushDedupeLimit
	}
	a.HostID, a.Epoch = HostIdentity(s.key.Public), s.epoch
	// Bound retained payload before queueing (including optional prompts).
	b, err := pushPayload(a)
	if err == nil {
		_ = json.Unmarshal(b, &a)
	}
	s.pushSequence++
	j := &pushJob{device: d.ID, revision: d.PushRevision, epoch: s.epoch, alert: a, requestID: requestID, sequence: s.pushSequence, due: now, expires: now.Add(pushQueueLife)}
	if err != nil {
		s.recordPushLocked(j, pushOutcome{state: "failed", code: "payload_too_large"})
		return
	}
	if requestID == "" && a.SessionID != "" {
		if old := q.active[d.ID]; old != nil && old.requestID == "" && old.alert.SessionID == a.SessionID {
			s.recordPushLocked(old, pushOutcome{state: "unknown", code: "superseded"})
			old.invalidated = true
		}
		q.queue = slices.DeleteFunc(q.queue, func(old *pushJob) bool {
			if old.device == d.ID && old.requestID == "" && old.alert.SessionID == a.SessionID {
				s.recordPushLocked(old, pushOutcome{state: "failed", code: "superseded"})
				return true
			}
			return false
		})
	}
	n := 0
	for _, old := range q.queue {
		if old.device == d.ID {
			n++
		}
	}
	if len(q.queue) >= pushQueueLimit || n >= pushDeviceLimit {
		s.recordPushLocked(j, pushOutcome{state: "failed", code: "queue_full"})
		return
	}
	q.queue = append(q.queue, j)
	s.recordPushLocked(j, pushOutcome{state: "pending"})
	q.signal()
}

func (s *Server) pushDeviceForJobLocked(j *pushJob) (Device, bool) {
	if s.srv == nil || s.epoch != j.epoch || j.invalidated {
		return Device{}, false
	}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == j.device })
	if i < 0 {
		return Device{}, false
	}
	d := s.devices[i]
	retired, gone := s.pushGone[d.ID]
	return d, d.Push != nil && d.PushRevision == j.revision && (!gone || retired != d.PushRevision)
}

func (s *Server) recordPushLocked(j *pushJob, out pushOutcome) {
	d, ok := s.pushDeviceForJobLocked(j)
	if !ok {
		return
	}
	r := PushResult{State: out.state, Code: out.code, RequestID: j.requestID, Revision: j.revision, Sequence: j.sequence, At: s.now().UnixMilli()}
	if j.requestID != "" {
		s.pushTests[j.device+":"+j.requestID] = pushTestRecord{Device: j.device, Until: s.now().Add(10 * time.Minute), Result: r}
	}
	if previous, ok := s.pushResults[j.device]; ok && previous.Sequence > j.sequence && out.code != "subscription_gone" {
		return
	}
	if out.code == "subscription_gone" {
		list := slices.Clone(s.devices)
		i := slices.IndexFunc(list, func(d Device) bool { return d.ID == j.device })
		list[i].Push = nil
		list[i].PushRevision++
		if saveDevices(s.dir, list) == nil {
			s.devices = list
			r.Revision = d.PushRevision + 1
		} else {
			r.Code = "save_failed"
			// A storage failure must not cause another delivery attempt to a
			// known expired subscription. Keep the persisted revision visible
			// for a later explicit repair, while quarantining it in this host.
			s.pushGone[j.device] = j.revision
		}
		s.cancelDevicePushLocked(j.device)
	}
	s.pushResults[j.device] = r
	if r.Code != "" {
		s.pushErrs[j.device] = r.Code
	} else {
		delete(s.pushErrs, j.device)
	}
}

func (s *Server) dispatchPush(q *pushDispatcher) {
	defer close(q.done)
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	for {
		s.mu.Lock()
		stopping := q.ctx.Err() != nil
		if stopping {
			q.queue = nil
		}
		now := s.now()
		var next time.Time
		var publish []string
		for i := 0; i < len(q.queue); {
			j := q.queue[i]
			_, valid := s.pushDeviceForJobLocked(j)
			code := ""
			if !valid {
				code = "cancelled"
			} else if !now.Before(j.expires) {
				code = "expired"
			} else if j.requestID == "" && s.pushViewingLocked(j.device, j.alert) {
				code = "viewing"
			}
			if code != "" {
				s.recordPushLocked(j, pushOutcome{state: "failed", code: code})
				publish = append(publish, j.device)
				q.queue = slices.Delete(q.queue, i, i+1)
				continue
			}
			if next.IsZero() || j.expires.Before(next) {
				next = j.expires
			}
			if !j.due.After(now) && len(q.active) < pushConcurrency && q.active[j.device] == nil {
				q.queue = slices.Delete(q.queue, i, i+1)
				ctx, cancel := context.WithCancel(q.ctx)
				j.cancel = cancel
				q.active[j.device] = j
				go func() { q.completed <- pushCompletion{j, s.sendPush(ctx, j)}; cancel() }()
				continue
			}
			if j.due.After(now) && (next.IsZero() || j.due.Before(next)) {
				next = j.due
			}
			i++
		}
		finished := stopping && len(q.active) == 0
		s.mu.Unlock()
		for _, device := range publish {
			s.publishPushState(device)
		}
		if finished {
			return
		}
		var tick <-chan time.Time
		if !next.IsZero() {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(max(time.Millisecond, next.Sub(now)))
			tick = timer.C
		}
		stop := q.ctx.Done()
		if stopping {
			stop = nil
		}
		select {
		case <-stop:
		case <-q.wake:
		case <-tick:
		case c := <-q.completed:
			s.mu.Lock()
			delete(q.active, c.job.device)
			_, valid := s.pushDeviceForJobLocked(c.job)
			delay := c.outcome.retryAfter
			if delay <= 0 {
				delay = time.Duration(2+8*c.job.attempt) * time.Second
			}
			// Small deterministic jitter, stable for tests and distinct per job.
			delay += time.Duration(c.job.sequence%101) * time.Millisecond
			if valid && q.ctx.Err() == nil && c.outcome.retry && c.job.attempt < 2 && s.now().Add(delay).Before(c.job.expires) {
				c.job.attempt++
				c.job.due = s.now().Add(delay)
				count := 0
				for _, j := range q.queue {
					if j.device == c.job.device {
						count++
					}
				}
				if len(q.queue) < pushQueueLimit && count < pushDeviceLimit {
					q.queue = append(q.queue, c.job)
				} else {
					s.recordPushLocked(c.job, pushOutcome{state: "failed", code: "queue_full"})
				}
			} else if valid && q.ctx.Err() == nil {
				s.recordPushLocked(c.job, c.outcome)
			}
			s.mu.Unlock()
			s.publishPushState(c.job.device)
		}
	}
}

func (s *Server) sendPush(ctx context.Context, j *pushJob) pushOutcome {
	s.mu.Lock()
	d, ok := s.pushDeviceForJobLocked(j)
	a := j.alert
	s.mu.Unlock()
	if !ok || ctx.Err() != nil {
		return pushOutcome{state: "failed", code: "cancelled"}
	}
	if !CanOperate(d.Role) {
		a.Prompt = nil
	}
	b, err := pushPayload(a)
	if err != nil {
		return pushOutcome{state: "failed", code: "payload_too_large"}
	}
	return s.postPush(ctx, d.Push, b)
}

func pushText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func pushPayload(a Alert) ([]byte, error) {
	a.Title, a.Body = pushText(a.Title, 512), pushText(a.Body, 1800)
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	if len(b) > 3072 {
		a.Prompt = nil
		b, err = json.Marshal(a)
	}
	if len(b) > 3072 {
		return nil, errPushPayload
	}
	return b, err
}
