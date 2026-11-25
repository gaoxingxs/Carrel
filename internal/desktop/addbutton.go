package desktop

import (
	"slices"
	"time"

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
	if err := a.startAgent(agent, "", "", ""); err != nil {
		a.notify(err.Error())
	}
}

// addMenuShown: the + button of key has its menu open, so it stays though
// the pointer has left its row for the menu.
func (a *App) addMenuShown(key string) bool { return a.addMenu.open && a.addMenu.key == key }

// addButton is the + of a project or worktree in place: a click starts what
// Settings chose; held, or clicked with the secondary button, it offers a
// terminal and each agent. ready puts the checkout in front first, and
// says whether it is.
func (a *App) addButton(c *ui.Context, key, place string, size float32, ready func() bool) ui.Element {
	action := a.addAction()
	label := Tf("New terminal in %s", place)
	if action != "" {
		label = Tf("Start %s in %s", action, place)
	}
	run := func(agent string) {
		if ready() {
			a.startHere(agent)
		}
	}
	open := func() {
		a.addMenu.key, a.addMenu.open = key, true
		c.Invalidate()
	}
	e := iconButtonWith(c, key, label, func() {
		// The menu hangs from the button; it takes no pointer of its own.
		anchor := ui.Box(c.Key("menu")).Absolute().Left(0).Right(0).Top(0).Bottom(0).IgnoreInput(true)
		shown := &a.addMenu.open
		if a.addMenu.key != key {
			closed := false
			shown = &closed
		}
		anchor.PopoverMenuButton(func(m *ui.Menu) { a.addMenuItems(m, run) },
			menuLook(ui.PopoverMenuButtonOptions{At: ui.AnchorBottomStart, Self: ui.AnchorTopStart, Open: shown}))
		icon(c, "plus")
	}).Size(size, size)
	if a.addMenuShown(key) {
		e.Background(fillPressed).TextColor(fg)
	}
	// held is when the press began; offered, that this press opened the
	// menu, so its release starts nothing.
	held := ui.Local(e, "held", func() time.Time { return time.Time{} })
	offered := ui.Local(e, "offered", func() bool { return false })
	if button, ok := e.PressedButton(); ok {
		if held.IsZero() {
			*held = c.Now()
		}
		switch {
		case *offered:
		case button == 1, c.Now().Sub(*held) >= longPress:
			*offered = true
			open()
		default:
			c.Invalidate()
		}
	} else {
		*held = time.Time{}
		if !a.addMenuShown(key) && !e.Clicked() {
			*offered = false
		}
	}
	return e.OnClick(func() {
		if *offered {
			*offered = false
			return
		}
		run(action)
	})
}

// addMenuItems are the + button's choices: a terminal, then each agent,
// those not installed unusable. Their marks draw as vectors in the item, as
// a bitmap scaled down to a menu's icon blurs the fine ones (Codex's knot).
func (a *App) addMenuItems(m *ui.Menu, run func(string)) {
	if markedItem(m, T("New terminal"), "").Chosen() {
		run("")
	}
	m.Separator()
	for _, name := range defaultAgents {
		found, known := a.agentsFound[name]
		if markedItem(m, name, name).Disabled(known && !found).Chosen() {
			run(name)
		}
	}
}

// markedItem is a menu item led by an agent's mark, or by the terminal's
// for none, in the agent's color, the label's while it is unusable.
func markedItem(m *ui.Menu, label, agent string) *ui.MenuItem {
	return m.Item(label).Content(func(x ui.MenuItemContent) {
		c := x.Context
		mark, col := brand(agent)
		// menuLook uses a neutral highlight. Content's Text/Muted still
		// describe MyGo's accent highlight, so keep the palette's mark color.
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			pic := ui.Icon(c, mark).Size(16, 16).Shrink(0).TextColor(col)
			if x.Disabled {
				pic.TextColor(x.Text).Opacity(.5)
			}
			ui.Text(c, label).SingleLine()
		})
	})
}
