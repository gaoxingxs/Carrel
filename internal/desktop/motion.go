package desktop

import (
	"reflect"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Scope the moving marker to this control: settings can contain several.
type segmentMark uint64

const foldDuration = 180 * time.Millisecond

type foldingItem[T any] struct {
	key      any
	value    T
	from, to float32
	since    time.Time
}

func (item foldingItem[T]) amount(now time.Time) float32 {
	t := min(float32(now.Sub(item.since))/float32(foldDuration), 1)
	t = max(t, 0)
	return item.from + (item.to-item.from)*t*t*(3-2*t)
}

type foldingRows[T any] struct {
	items []foldingItem[T]
	ready bool
}

// A fold retains its closing rows until their height reaches zero. The native
// list still virtualizes them; reversing a fold changes the existing target.
type foldRow[T any] struct {
	key    any
	value  *ui.Signal[T]
	motion *ui.Signal[foldingItem[bool]]
}

func foldingList[T any](key string, state *listView, rows func() []T, identity func(T) any, height func(T) float32, draw func(T)) ui.Element {
	c, m := ui.Current(), currentModel()
	now := ui.NewSignal(c.Now())
	entries := ui.NewSignalFunc([]*foldRow[T](nil), slices.Equal[[]*foldRow[T]])
	ready, closed := false, false
	var cancel func()
	instant := func() bool { return c.Instant() || c.Preferences().ReduceMotion }
	var tick func()
	tick = func() {
		if closed {
			return
		}
		at := c.Now()
		now.Set(at)
		items := entries.Peek()
		out := make([]*foldRow[T], 0, len(items))
		moving := false
		for _, r := range items {
			motion := r.motion.Peek()
			if motion.to == 0 && (instant() || at.Sub(motion.since) >= foldDuration) {
				continue
			}
			out = append(out, r)
			moving = moving || motion.from != motion.to && at.Sub(motion.since) < foldDuration
		}
		if len(out) != len(items) {
			entries.Set(out)
		}
		if moving && !instant() {
			cancel = c.After(time.Second/60, tick)
		} else {
			cancel = nil
		}
	}
	ui.OnCleanup(func() {
		closed = true
		if cancel != nil {
			cancel()
		}
	})
	ui.WatchFunc(func() []T { m.version.Get(); return slices.Clone(rows()) }, func(values, _ []T) {
		at := c.Now()
		before := entries.Peek()
		previous := make(map[any]*foldRow[T], len(before))
		for _, r := range before {
			previous[r.key] = r
		}
		next := make([]*foldRow[T], 0, max(len(before), len(values)))
		for _, value := range values {
			id := identity(value)
			r := previous[id]
			if r == nil {
				from := float32(1)
				if ready && !instant() {
					from = 0
				}
				r = &foldRow[T]{key: id, value: ui.NewSignalFunc(value, func(a, b T) bool { return reflect.DeepEqual(a, b) }), motion: ui.NewSignal(foldingItem[bool]{from: from, to: 1, since: at})}
			} else {
				motion := r.motion.Peek()
				if motion.to == 0 {
					motion.from, motion.to, motion.since = motion.amount(at), 1, at
					r.motion.Set(motion)
				}
				r.value.Set(value)
			}
			next = append(next, r)
			delete(previous, id)
		}
		for i, r := range before {
			if _, removed := previous[r.key]; !removed {
				continue
			}
			motion := r.motion.Peek()
			if motion.to != 0 {
				motion.from, motion.to, motion.since = motion.amount(at), 0, at
				r.motion.Set(motion)
			}
			if !instant() && at.Sub(motion.since) < foldDuration {
				next = slices.Insert(next, min(i, len(next)), r)
			}
		}
		ready = true
		entries.Set(next)
		if cancel != nil {
			cancel()
		}
		tick()
	}, func(a, b []T) bool { return reflect.DeepEqual(a, b) })
	list := ui.List(entries, func(r *foldRow[T]) any { return r.key }, func(r *foldRow[T], _ ui.ListRow) {
		amount := func() float32 {
			motion := r.motion.Get()
			if instant() {
				return motion.to
			}
			return motion.amount(now.Get())
		}
		ui.Column().Key("fold-row").Style(s.Height(func() float32 { return max(.01, height(r.value.Get())*amount()) }), s.Overflow(s.Clip), s.Opacity(amount)).IgnoreInput(func() bool { return r.motion.Get().to == 0 }).Children(func() {
			ui.Column().Style(s.Height(func() float32 { return height(r.value.Get()) }), s.NoShrink(true), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() { draw(r.value.Get()) })
			})
		})
	})
	state.view = list
	ui.OnCleanup(func() {
		if state.view == list {
			state.view = nil
		}
	})
	if p := state.pending; p != nil {
		state.pending = nil
		if p.end {
			list.ScrollToEnd()
		} else {
			list.ScrollTo(p.index, p.align)
		}
	}
	return list.Key(key).Style(s.Grow(1), s.MinHeight(0))
}

// openness is a fold's place as a number to animate: 1 open, 0 closed.
func openness(open bool) float32 {
	if open {
		return 1
	}
	return 0
}

// foldProgress follows model state, retaining the animation across reversals.
func foldProgress(read func() bool) *ui.Animated {
	target := modelValue(func() float32 { return openness(read()) })
	return ui.AnimateTo(target.Get, ui.Snappy)
}

func foldChevron(el ui.Element, open func() bool) {
	el.Style(s.Rotate(modelValue(func() float32 { return 90 * openness(open()) })), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
}

// Keep a closing body mounted until its height reaches zero. Its child inputs
// and editor survive a reversal halfway through the closing animation.
func revealPanel(key string, progress *ui.Animated, fn func()) {
	ui.Show(func() bool { return progress.Get() > .001 }, func() {
		clip := ui.Column().Key(key).Style(s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.ClipY))
		var inner ui.Element
		clip.Children(func() { inner = ui.Column().Key("inner").Style(s.Width(s.Fill), s.NoShrink(true)).Children(fn) })
		size := inner.Size()
		clip.Style(s.Height(func() float32 { return progress.Get() * size.Get().Height }), s.Opacity(func() float32 { return min(1, progress.Get()*1.5) }))
	})
}

func growBox(key string, fn func()) ui.Element {
	box := ui.Column().Key(key).Style(s.Width(s.Fill), s.Overflow(s.ClipY))
	var inner ui.Element
	box.Children(func() { inner = ui.Column().Key("inner").Style(s.Width(s.Fill), s.NoShrink(true)).Children(fn) })
	size := inner.Size()
	box.Style(s.Height(func() float32 { return size.Get().Height }), ui.Animate(&ui.Transition{Animation: ui.Snappy, Height: true}))
	return box
}
