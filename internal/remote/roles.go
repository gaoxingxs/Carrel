package remote

import "slices"

// RoleWatch is a device that watches agents: it reads the board, the
// conversations and the terminals, and never types into one.
const RoleWatch = "watch"

// SetPairRole sets the role the next device paired takes. A code made for
// another role is spent: a new code, a new QR code.
func (s *Server) SetPairRole(role string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.codeRole != role {
		s.codeRole, s.code = role, ""
	}
}

// PairRole is the role the next device paired takes.
func (s *Server) PairRole() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.codeRole
}

// SetRole changes a device's role, at once on its connections too.
func (s *Server) SetRole(id, role string) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 || s.devices[i].Role == role {
		s.mu.Unlock()
		return nil
	}
	s.devices = slices.Clone(s.devices)
	s.devices[i].Role = role
	err := saveDevices(s.dir, s.devices)
	var told []*peer
	for p := range s.peers {
		if p.device == id {
			p.role = role
			close(p.roleChanged)
			p.roleChanged = make(chan struct{})
			told = append(told, p)
		}
	}
	s.mu.Unlock()
	for _, p := range told {
		p.deliver(p.ctx, map[string]string{"t": "role", "role": role})
	}
	go s.changed()
	return err
}

// answers: the device may type into terminals.
func (p *peer) answers() bool {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	return p.role != RoleWatch
}

// A broadcast reaches both an old view winding down and its replacement.
func (p *peer) answerChanges() (bool, <-chan struct{}) {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	return p.role != RoleWatch, p.roleChanged
}
