package desktop

import (
	"strings"

	"carrel/internal/workspace"
)

type sessionNode struct {
	index, parent, depth                     int
	children                                 []int
	match, keep, visible, limited, collapsed bool
}

// Scratch storage is reused across projects and frames. All work is linear
// after the existing recent-first sort, including cycle repair and ancestry.
type sessionForest struct {
	index        map[string]int
	nodes        []sessionNode
	marks        []uint8
	order, stack []int
}

func (a *App) sessionTreeRows(rows []sidebarRow, indices []int, query string, all, open, fold bool, depth int) ([]sidebarRow, int, int) {
	f := &a.forest
	if f.index == nil {
		f.index = map[string]int{}
	}
	clear(f.index)
	for len(f.nodes) < len(indices) {
		f.nodes = append(f.nodes, sessionNode{})
	}
	f.nodes = f.nodes[:len(indices)]
	for len(f.marks) < len(indices) {
		f.marks = append(f.marks, 0)
	}
	f.marks = f.marks[:len(indices)]
	clear(f.marks)
	for i, idx := range indices {
		s := &a.state.Sessions[idx]
		f.index[s.ID] = i
		f.nodes[i] = sessionNode{index: idx, parent: -1, children: f.nodes[i].children[:0], match: all || strings.Contains(strings.ToLower(s.Name+" "+s.Agent), query), keep: a.keepShown(s)}
	}
	for i := range f.nodes {
		s := a.state.Sessions[f.nodes[i].index]
		if p, ok := f.index[s.ParentID]; ok && p != i {
			f.nodes[i].parent = p
		}
	}
	// A malformed persisted cycle becomes a root; it never hides sessions
	// or recurses forever. Cross-checkout and missing parents are roots too.
	for i := range f.nodes {
		f.stack = f.stack[:0]
		j := i
		for j >= 0 && f.marks[j] == 0 {
			f.marks[j] = 1
			f.stack = append(f.stack, j)
			j = f.nodes[j].parent
		}
		if j >= 0 && f.marks[j] == 1 {
			f.nodes[j].parent = -1
		}
		for _, j := range f.stack {
			f.marks[j] = 2
		}
	}
	f.stack, f.order = f.stack[:0], f.order[:0]
	for i := len(f.nodes) - 1; i >= 0; i-- {
		if f.nodes[i].parent < 0 {
			f.stack = append(f.stack, i)
		}
	}
	for i := range f.nodes {
		if p := f.nodes[i].parent; p >= 0 {
			f.nodes[p].children = append(f.nodes[p].children, i)
		}
	}
	for len(f.stack) > 0 {
		i := f.stack[len(f.stack)-1]
		f.stack = f.stack[:len(f.stack)-1]
		n := &f.nodes[i]
		if n.parent >= 0 {
			n.depth = f.nodes[n.parent].depth + 1
		}
		f.order = append(f.order, i)
		for j := len(n.children) - 1; j >= 0; j-- {
			f.stack = append(f.stack, n.children[j])
		}
	}
	for j := len(f.order) - 1; j >= 0; j-- {
		n := &f.nodes[f.order[j]]
		if n.parent >= 0 {
			p := &f.nodes[n.parent]
			p.match, p.keep = p.match || n.match, p.keep || n.keep
		}
	}
	count, hidden, eligible, shown := 0, 0, 0, 0
	for _, i := range f.order {
		n := &f.nodes[i]
		s := &a.state.Sessions[n.index]
		if len(n.children) > 0 {
			a.sessionBranches[s.ID] = true
		}
		if !n.match {
			continue
		}
		count++
		n.visible = open
		if n.parent >= 0 {
			p := &f.nodes[n.parent]
			n.collapsed = p.collapsed || query == "" && a.sessionCollapsed[a.state.Sessions[p.index].ID]
			n.limited = p.limited
		}
		if !open || n.collapsed {
			n.visible = false
			continue
		}
		eligible++
		if fold && eligible > sessionsShown && !n.keep {
			n.limited = true
		}
		if n.limited {
			n.visible = false
			hidden++
		}
		if n.visible {
			rows = append(rows, sidebarRow{Session: s, Nth: shown, Depth: depth + n.depth})
			shown++
		}
	}
	return rows, count, hidden
}

// Keep the lineage when its provider removes a parent transcript. A person
// explicitly removing a session still removes it; orphaned children stay roots.
func (a *App) hasSessionChildren(id string) bool {
	for _, s := range a.state.Sessions {
		if s.ParentID == id {
			return true
		}
	}
	return false
}

func sessionStopPrompt(s workspace.Session, hasChildren bool) string {
	if hasChildren {
		return T("Stop this session and its subagents? Terminal history is kept.")
	}
	return T("Stop this session's process? Its terminal history is kept.")
}
