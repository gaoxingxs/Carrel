package desktop

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Scope the moving marker to this control: settings can contain several.
type segmentMark uint64
type filterMark struct{}

func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	parts := ui.SegmentedBase(c, selected, len(labels))
	track := parts.Track.Padding(3).Gap(2).Radius(8).Background(bgRaised).Border(1, border)
	track.Children(func() {
		for i, label := range labels {
			e := parts.Segment(i).Height(28).Padding(0, 10).Center().Radius(5).TextColor(muted)
			if i == *selected {
				e.TextColor(fg)
			} else if e.Hovered() {
				e.Background(hover)
			}
			e.Transition(fade).Children(func() {
				if i == *selected {
					ui.Box(c.Key("mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(5).
						Background(bgCenter).Border(1, edge).IgnoreInput(true).ZIndex(-1).
						Transition(ui.ElementTransition{Animation: &slide, Match: segmentMark(track.ID())})
				}
				ui.Text(c, label).SingleLine().FontSize(12)
			})
		}
	})
	return track
}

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
