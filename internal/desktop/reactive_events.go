package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Every timer belongs to the component that requested it. Closing a panel stops
// refresh work immediately, including a callback already queued on its window.
func repeatEvery(interval time.Duration, fn func()) {
	c := ui.Current()
	var cancel func()
	closed := false
	var tick func()
	tick = func() {
		if closed {
			return
		}
		fn()
		cancel = c.After(interval, tick)
	}
	cancel = c.After(interval, tick)
	ui.OnCleanup(func() {
		closed = true
		if cancel != nil {
			cancel()
		}
	})
}

func hoverSignal(el ui.Element) *ui.Signal[bool] {
	hovered := ui.NewSignal(false)
	el.OnHover(hovered.Set)
	return hovered
}

func activeUntil(since func() time.Time, duration time.Duration) *ui.Signal[bool] {
	c := ui.Current()
	active := ui.NewSignal(false)
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(modelValue(since).Get, func(at, _ time.Time) {
		stop()
		remaining := duration - c.Now().Sub(at)
		active.Set(!at.IsZero() && remaining > 0)
		if active.Peek() {
			cancel = c.After(remaining, func() { active.Set(false) })
		}
	})
	return active
}
