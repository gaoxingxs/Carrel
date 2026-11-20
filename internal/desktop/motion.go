package desktop

import (
	"slices"
	"time"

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

// Keep closing rows for the short collapse, while the list still builds only
// its viewport. Scrolling does not replay entrances; reopening midway reverses.
func foldingList[T any](c *ui.Context, key string, state *ui.ListState, rows []T, identity func(T) any, height func(T) float32, draw func(T)) ui.Element {
	host := ui.Column(c.Key(key)).Grow(1).MinHeight(0)
	cache := ui.Local(host, "folding", func() foldingRows[T] { return foldingRows[T]{} })
	now := c.Now()
	instant := c.Instant() || c.Preferences().ReduceMotion
	next := cache.items
	same := len(rows) == len(next)
	if same {
		for i, row := range rows {
			if next[i].to != 1 || next[i].key != identity(row) {
				same = false
				break
			}
		}
	}
	if same {
		for i, row := range rows {
			next[i].value = row
		}
	} else {
		previous := make(map[any]foldingItem[T], len(cache.items))
		for _, item := range cache.items {
			previous[item.key] = item
		}
		next = make([]foldingItem[T], 0, max(len(rows), len(cache.items)))
		for _, row := range rows {
			id := identity(row)
			item, exists := previous[id]
			if !exists {
				item = foldingItem[T]{key: id, from: 1, to: 1, since: now}
				if cache.ready {
					item.from = 0
				}
			} else if item.to == 0 {
				item.from, item.to, item.since = item.amount(now), 1, now
			}
			item.value = row
			next = append(next, item)
			delete(previous, id)
		}
		for i, item := range cache.items {
			if _, removed := previous[item.key]; !removed {
				continue
			}
			if item.to != 0 {
				item.from, item.to, item.since = item.amount(now), 0, now
			}
			if now.Sub(item.since) < foldDuration && !instant {
				next = slices.Insert(next, min(i, len(next)), item)
			}
		}
		cache.items, cache.ready = next, true
	}

	state.Key = func(i int) any { return next[i].key }
	var list ui.Element
	host.Children(func() {
		list = ui.List(c.Key("rows"), state, len(next), func(i int) {
			item := next[i]
			amount := item.amount(now)
			if instant {
				amount = item.to
			}
			h := height(item.value)
			ui.Column(c.Key("fold-row")).Height(max(.01, h*amount)).Clip().Opacity(amount).IgnoreInput(item.to == 0).
				Children(func() {
					ui.Column(c).Height(h).Shrink(0).FillWidth().Children(func() { draw(item.value) })
				})
		}).Grow(1)
	})
	for _, item := range next {
		if now.Sub(item.since) < foldDuration && item.from != item.to && !instant {
			c.Invalidate()
			break
		}
	}
	return list
}

// openness is a fold's place as a number to animate: 1 open, 0 closed.
func openness(open bool) float32 {
	if open {
		return 1
	}
	return 0
}

// revealPanel builds fn under a fold that is p open, from 0 to 1: it grows
// into view as it opens and shrinks away as it closes, clipping what fn
// builds, as MyGo's Collapsible does. Closed, it builds nothing, so a
// folded body is never read.
func revealPanel(c *ui.Context, key string, p float32, fn func()) {
	if p <= 0.001 {
		return
	}
	clip := ui.Column(c.Key(key)).FillWidth().Shrink(0)
	var inner ui.Element
	clip.Children(func() { inner = ui.Column(c.Key("inner")).FillWidth().Shrink(0).Children(fn) })
	if p < 1 {
		clip.ClipY().Height(p * inner.Bounds().H).Opacity(min(1, p*1.5))
	}
}

// growBox builds fn in a box that moves to the height of what it builds as
// that changes, as a message opening to its end and folding back.
func growBox(c *ui.Context, key string, fn func()) ui.Element {
	box := ui.Column(c.Key(key)).FillWidth().ClipY()
	var inner ui.Element
	box.Children(func() { inner = ui.Column(c.Key("inner")).FillWidth().Shrink(0).Children(fn) })
	if h := inner.Bounds().H; h > 0 {
		box.Height(box.AnimateTo("height", h, ui.Snappy))
	}
	return box
}
