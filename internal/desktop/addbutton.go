package desktop

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// longPress is how long the + button is held before it offers its choices.
const longPress = 450 * time.Millisecond

// addAction is what a click on a project's + button starts: "" a terminal,
// else the agent Settings chose.
func (a *App) addAction() string {
	if slices.Contains(defaultAgents, a.state.AddAction) {
		return a.state.AddAction
	}
	return ""
}

// startHere starts a terminal, or the agent named, in the checkout in front.
func (a *App) startHere(agent string) {
	if agent == "" {
		a.createTerminal()
		return
	}
	a.startAgent(agent, "", "", "")
}

// addMenuShown: the + button of key has its menu open, so it stays though
// the pointer has left its row for the menu.
func (a *App) addMenuShown(key string) bool { return a.addMenu.open && a.addMenu.key == key }

// addButton is the + of a project or worktree in place: a click starts what
// Settings chose; held, or clicked with the secondary button, it offers a
// terminal and each agent. ready puts the checkout in front first, and
// says whether it is.
func (a *App) addButton(key, place string, size float32, ready func() bool) ui.Element {
	c := ui.Current()
	model := currentModel()
	shown := ui.NewSignal(a.addMenuShown(key))
	ui.Watch(modelValue(func() bool { return a.addMenuShown(key) }).Get, func(on, _ bool) { shown.Set(on) })
	ui.Watch(shown.Get, func(on, _ bool) {
		if !on && a.addMenu.key == key && a.addMenu.open {
			a.addMenu.open = false
			model.schedule()
		}
	})
	label := modelValue(func() string {
		if action := a.addAction(); action != "" {
			return Tf("Start %s in %s", action, place)
		}
		return Tf("New terminal in %s", place)
	})
	run := func(agent string) {
		if ready() {
			a.startHere(agent)
		}
	}
	open := func() { a.addMenu.key, a.addMenu.open = key, true; shown.Set(true); model.publish() }
	offered := false
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	e := iconButtonWith(key, label.Peek(), func() {
		anchor := ui.Box().Key("menu").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0)).IgnoreInput(true)
		anchor.PopoverMenuButton(func(m *ui.Menu) { a.addMenuItems(m, run) }, menuLook(ui.PopoverMenuButtonOptions{
			Placement: ui.Placement{Side: ui.SideBottom, Align: s.Start}, Open: shown}))
		icon("plus")
	}).Label(label).Tooltip(label).Style(s.Width(size), s.Height(size), s.Dynamic(func() s.Attr {
		if shown.Get() {
			return s.Of(s.Background(fillPressed), s.TextColor(fg))
		}
		return s.Attr{}
	}))
	e.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			stop()
			offered = false
			if ev.Button == 1 {
				offered = true
				open()
				return
			}
			if ev.Button == 0 {
				cancel = c.After(longPress, func() { offered = true; open() })
			}
		case ui.PointerRelease:
			stop()
		case ui.PointerCancel:
			stop()
			offered = true
		}
	})
	return e.OnClick(modelAction(func() {
		if offered {
			offered = false
			return
		}
		run(a.addAction())
	}))
}

// addMenuItems are the + button's choices: a terminal, then each agent,
// those not installed unusable. Their marks draw as vectors in the item, as
// a bitmap scaled down to a menu's icon blurs the fine ones (Codex's knot).
func (a *App) addMenuItems(m *ui.Menu, run func(string)) {
	markedItem(m, T("New terminal"), "").OnClick(modelAction(func() { run("") }))
	m.Separator()
	for _, name := range defaultAgents {
		found, known := a.agentsFound[name]
		markedItem(m, name, name).Disabled(known && !found).OnClick(modelAction(func() { run(name) }))
	}
}

func markedItem(m *ui.Menu, label, agent string) *ui.MenuItem {
	return m.Item(label).Content(func(x ui.MenuItemContent) {
		mark, col := brand(agent)
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			pic := ui.Icon(mark).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(col))
			if x.Disabled {
				pic.Style(themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}), s.Opacity(.5))
			}
			ui.Text(label).Style(s.SingleLine(true))
		})
	})
}
