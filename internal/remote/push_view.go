package remote

import "time"

type pushView struct {
	session, run string
	visible      bool
	active       time.Time
}

// Called only by the peer reader, copies the view under the server lock.
func (p *peer) updatePushView(r request) {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	v := p.pushView
	v.active = s.now()
	switch r.T {
	case "visible":
		v.visible = r.On
	case "open", "term":
		// Modern clients bind the visible detail explicitly. Unbound legacy
		// views cannot silence push to another device or a restarted process.
		v.session, v.run = "", ""
		if r.Epoch == p.epoch && r.RunID != "" && r.HostID == HostIdentity(s.key.Public) {
			v.session, v.run = r.ID, r.RunID
		}
	case "close":
		v.session, v.run = "", ""
		// unterm only stops the terminal stream. The same detail can still be
		// visible in Chat; close/visible are authoritative for leaving it.
	}
	p.pushView = v
}

func (s *Server) pushViewingLocked(device string, a Alert) bool {
	if a.SessionID == "" || a.RunID == "" {
		return false
	}
	for p := range s.peers {
		v := p.pushView
		if p.device == device && p.ctx.Err() == nil && p.epoch == s.epoch && v.visible && v.session == a.SessionID && v.run == a.RunID && s.now().Sub(v.active) < 60*time.Second {
			return true
		}
	}
	return false
}
