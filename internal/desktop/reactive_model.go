package desktop

import (
	"reflect"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A window's domain model also serves persistence and background workers. Keep
// that model independent of the UI, and publish its changes to mounted readers
// on the UI thread. Memos cut off unchanged values before native properties or
// keyed branches are updated. Painting alone never publishes a model change.
type viewModel struct {
	version    *ui.Signal[uint64]
	context    *ui.Context
	pending    bool
	closed     bool
	prepare    func()
	preparing  bool
	appearance *ui.Signal[appearanceKey]
	bindings   map[*struct{ token byte }]func()
}

type appearanceKey struct {
	dark     bool
	palette  string
	backdrop string
	vibrant  bool
	size     float32
}

func appearance() appearanceKey {
	return appearanceKey{dark, paletteID, backdropMode, vibrancyActive, textBase}
}

var windowModels = map[*ui.Context]*viewModel{}

func currentModel() *viewModel {
	c := ui.Current()
	if m := windowModels[c]; m != nil {
		return m
	}
	m := &viewModel{version: ui.NewSignal(uint64(0)), appearance: ui.NewSignal(appearance()), context: c}
	windowModels[c] = m
	ui.OnCleanup(func() {
		m.closed = true
		delete(windowModels, c)
	})
	return m
}

func (m *viewModel) publish() {
	if m == nil || m.closed {
		return
	}
	if m.preparing {
		return
	}
	if m.prepare != nil {
		m.preparing = true
		m.prepare()
		m.preparing = false
	}
	m.appearance.Set(appearance())
	m.version.Update(func(v uint64) uint64 { return v + 1 })
}

// Theme attributes subscribe separately from application events. Typing and
// terminal output do not recalculate the window's colors and typography.
func themeStyle(read func() style.Attr) style.Attr {
	m := currentModel()
	return style.Dynamic(func() style.Attr {
		m.appearance.Get()
		return read()
	})
}

// Conditional decoration follows both the model and the current palette.
func styleWhen(when func() bool, read func() style.Attr) style.Attr {
	m := currentModel()
	on := modelValue(when)
	return style.Dynamic(func() style.Attr {
		m.appearance.Get()
		if on.Get() {
			return read()
		}
		return style.Attr{}
	})
}

func modelShow(read func() bool, shown func(), otherwise ...func()) {
	ui.Show(modelValue(read), shown, otherwise...)
}

func modelDynamic[T comparable](read func() T, draw func(T)) {
	ui.DynamicOn(modelValue(read).Get, draw)
}

func modelItems[T any, K comparable](read func() []T, key func(T) K, draw func(T)) {
	m := currentModel()
	ui.For(func() []T { m.version.Get(); return read() }, key, draw)
}

// modelSection rebuilds a small structural region only when its snapshot
// changes. Callers copy mutable collections and leave input values out of the
// snapshot so edits do not replace the control holding focus.
func modelSection[T any](read func() T, draw func()) {
	m := currentModel()
	snapshot := ui.NewMemoFunc(func() *T {
		m.version.Get()
		v := read()
		return &v
	}, func(a, b *T) bool { return reflect.DeepEqual(*a, *b) })
	ui.DynamicOn(snapshot.Get, func(*T) { draw() })
}

// schedule coalesces edits from several controls in one native input handler.
func (m *viewModel) schedule() {
	if m.closed || m.pending {
		return
	}
	m.pending = true
	m.context.Post(func() {
		m.pending = false
		m.publish()
	})
}

func modelValue[T comparable](read func() T) *ui.Memo[T] {
	m := currentModel()
	return ui.NewMemo(func() T {
		m.version.Get()
		return read()
	})
}

// bindField keeps a form's persisted field and its retained input signal in
// sync. Watches run their writes in apply handlers, never in a view or effect.
func bindField[T comparable](field *T) *ui.Signal[T] {
	m := currentModel()
	value := ui.NewSignal(*field)
	last := *field
	key := &struct{ token byte }{}
	if m.bindings == nil {
		m.bindings = make(map[*struct{ token byte }]func())
	}
	m.bindings[key] = func() {
		if v := value.Peek(); v != last {
			*field, last = v, v
		}
	}
	ui.OnCleanup(func() { delete(m.bindings, key) })
	model := modelValue(func() T { return *field })
	ui.Watch(model.Get, func(v, _ T) { last = v; value.Set(v) })
	ui.Watch(value.Get, func(v, _ T) {
		last = v
		if *field != v {
			*field = v
			m.schedule()
		}
	})
	return value
}

func modelAction(fn func()) func() {
	m := currentModel()
	return func() {
		// Controls invoke OnChange inside their input batch, before signal
		// watches flush. Actions must see the value the user just selected.
		for _, sync := range m.bindings {
			sync()
		}
		fn()
		m.publish()
	}
}

// Text handlers that consume a key can also change navigation or selection.
// Publish those changes in the same input batch as button actions.
func modelTextKey(fn func(ui.TextKey) bool) func(ui.TextKey) bool {
	m := currentModel()
	return func(key ui.TextKey) bool {
		for _, sync := range m.bindings {
			sync()
		}
		handled := fn(key)
		if handled {
			m.publish()
		}
		return handled
	}
}
