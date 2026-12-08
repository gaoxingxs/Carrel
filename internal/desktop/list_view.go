package desktop

import (
	"math"
	"reflect"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// listView keeps navigation commands with the model while the native list is
// mounted. Rows are keyed by domain identity; the native list owns virtualization
// and scrolling, rather than an application-built scrolling container.
type listView struct {
	Key             func(int) any
	Item            func(int) any
	FollowEnd       bool
	FollowAnimation *ui.Animation
	view            nativeList
	pending         *listPosition
	scroll          *ui.ScrollState
	atEnd           bool
	seen            bool
}

type nativeList interface {
	Bounds() ui.Rect
	Size() ui.Reader[ui.Size]
	AtEnd() bool
	Visible() (int, int)
	HoldPlace()
	ScrollTo(int, style.Alignment, ...ui.Animation)
	ScrollToEnd()
}

type listItem struct {
	index int
	key   any
	data  any
}

type listPosition struct {
	index int
	align style.Alignment
	end   bool
}

func (l *listView) Bounds() ui.Rect {
	if l != nil && l.view != nil {
		return l.view.Bounds()
	}
	return ui.Rect{}
}

func (l *listView) AtEnd() bool {
	return l == nil || l.view == nil || l.view.AtEnd()
}

func (l *listView) Visible() (int, int) {
	if l != nil && l.view != nil {
		first, last := l.view.Visible()
		return first, max(first, last-1)
	}
	return 0, 0
}

func (l *listView) HoldPlace() {
	if l != nil && l.view != nil {
		l.view.HoldPlace()
	}
}

func (l *listView) ScrollTo(index int, align style.Alignment) {
	if l.view != nil {
		l.view.ScrollTo(index, align)
		return
	}
	l.pending = &listPosition{index: index, align: align}
}

func (l *listView) ScrollIntoView(index int) { l.ScrollTo(index, 0) }

func (l *listView) ScrollToEnd() {
	if l.view != nil {
		l.view.ScrollToEnd()
		// Resolve the end after the updated items and their heights are laid out.
		if l.scroll != nil {
			l.scroll.ScrollTo(0, math.MaxFloat32)
		}
		return
	}
	l.pending = &listPosition{end: true}
}

func indexedList(state *listView, count func() int, row func(int)) *ui.ListElement[listItem, any] {
	if state == nil {
		state = &listView{}
	}
	m := currentModel()
	// Publishing unrelated model state must not invalidate the native list's
	// measured heights, especially while a mouse-wheel animation is in flight.
	items := ui.NewMemoFunc(func() []listItem {
		m.version.Get()
		out := make([]listItem, count())
		for i := range out {
			var key any = i
			if state.Key != nil {
				key = state.Key(i)
			}
			out[i] = listItem{index: i, key: key}
			if state.Item != nil {
				out[i].data = state.Item(i)
			}
		}
		return out
	}, func(a, b []listItem) bool {
		return slices.EqualFunc(a, b, func(a, b listItem) bool {
			return a.index == b.index && a.key == b.key && reflect.DeepEqual(a.data, b.data)
		})
	})
	list := ui.List(items, func(item listItem) any { return item.key }, func(item listItem, position ui.ListRow) {
		row(item.index)
	})
	restoring := state.seen && !state.atEnd
	state.view = list
	if state.scroll == nil {
		state.scroll = ui.NewScrollState()
	}
	list.TrackScroll(state.scroll)
	if state.seen && state.FollowEnd && state.atEnd {
		state.scroll.ScrollTo(0, math.MaxFloat32)
	}
	ui.Watch(list.AtEnd, func(atEnd, _ bool) { state.atEnd = atEnd; state.seen = true })
	ui.OnCleanup(func() {
		if state.view == list {
			state.view = nil
		}
	})
	if state.FollowEnd {
		list.FollowEnd()
		if restoring {
			list.HoldPlace()
		}
	}
	ui.Watch(func() *ui.Animation { m.version.Get(); return state.FollowAnimation }, func(a, _ *ui.Animation) {
		if a != nil {
			list.FollowAnimation(*a)
		} else {
			list.FollowAnimation(ui.Animation{Duration: -1})
		}
	})
	if p := state.pending; p != nil {
		state.pending = nil
		if p.end {
			state.ScrollToEnd()
		} else {
			list.ScrollTo(p.index, p.align)
		}
	}
	return list
}
