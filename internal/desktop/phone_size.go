package desktop

import (
	"io"
	"slices"

	"carrel/internal/remote"
	"github.com/egoist/mygo/ui"
)

// phoneSize belongs to one phone view, so a late close of an older view
// cannot restore the desktop over the phone that replaced it.
type phoneSize struct {
	conn       *coreConn
	cols, rows int
	closed     bool
}

func (h phoneHost) TerminalSize(id string) (remote.SizeLease, error) {
	conn, ok := onMain(h.a, func() *coreConn {
		if l := h.a.liveTerminal(id); l != nil && !l.Lost {
			return l.Conn
		}
		return nil
	})
	if !ok || conn == nil {
		return nil, ended()
	}
	return &phoneSize{conn: conn}, nil
}

func (s *phoneSize) Resize(cols, rows int) error {
	c := s.conn
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || s.closed {
		return io.ErrClosedPipe
	}
	if n := len(c.phoneSizes); n > 0 && c.phoneSizes[n-1] == s && s.cols == cols && s.rows == rows {
		return nil
	}
	s.cols, s.rows = cols, rows
	c.phoneSizes = slices.DeleteFunc(c.phoneSizes, func(p *phoneSize) bool { return p == s })
	c.phoneSizes = append(c.phoneSizes, s)
	return c.applySize()
}

func (s *phoneSize) Close() error {
	c := s.conn
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	c.phoneSizes = slices.DeleteFunc(c.phoneSizes, func(p *phoneSize) bool { return p == s })
	return c.applySize()
}

// Only UI input takes the desktop's size back. Conn.Write also carries
// automatic terminal replies and phone input, so it must not claim a size.
func (c *coreConn) desktopInput(ev ui.InputEvent) {
	if !((ev.Kind == ui.InputKeyDown && ev.Key != ui.KeyUnknown) ||
		(ev.Kind == ui.InputText && ev.Text != "") ||
		(ev.Kind == ui.InputCommand && ev.Text == "paste")) {
		return
	}
	c.claimDesktopSize()
}

func (c *coreConn) claimDesktopSize() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.phoneSizes) == 0 {
		return
	}
	// Leases remain open: the next phone input can reclaim its size. Old
	// closes cannot revive a phone that was superseded by desktop input.
	c.phoneSizes = nil
	_ = c.applySize()
}

// applySize runs under c.mu. The native terminal's Resize is synchronized
// with its reader, like Feed; ResizeByConn keeps window paints from
// changing this grid. The window's requests still update cols/rows, so
// restoring it uses the latest window size, including changes while away.
func (c *coreConn) applySize() error {
	if c.closed {
		return nil
	}
	cols, rows := c.cols, c.rows
	if n := len(c.phoneSizes); n > 0 {
		cols, rows = c.phoneSizes[n-1].cols, c.phoneSizes[n-1].rows
	}
	if c.screen != nil {
		c.screen.Resize(cols, rows)
	}
	if c.stream != nil && c.applied != [2]int{cols, rows} {
		if err := c.stream.Resize(cols, rows); err != nil {
			return err
		}
		c.applied = [2]int{cols, rows}
	}
	return nil
}
