package desktop

import (
	"cmp"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// The Agents tab shows every agent running, in all the projects, on one
// board: those waiting on the person first, then those at work, then the
// rest, each a card that brings its terminal forward. A program that
// reports no states (OSC 7501) sits with the rest until it rings.

// agentCard is one agent on the board.
type agentCard struct {
	ID      string // the terminal's
	Name    string
	Agent   string
	Project string
	Status  agentStatus
	Since   time.Time
	Title   string // what the agent titled its terminal, when it names its work
	group   int
}

// The board's groups, and its filters: all of them, or one.
const (
	groupNeedsYou = iota
	groupWorking
	groupIdle
)

var groupNames = []string{"Needs you", "Working", "Idle"}

// agentMatch is a card's identity, as it moves from group to group.
type agentMatch string

// agentCards are the agents running, by group, each in the order it came
// to its state: those waiting longest first.
func (a *App) agentCards() []agentCard {
	var cards []agentCard
	for id, l := range a.live {
		if !l.Running || l.History {
			continue
		}
		t := a.terminalInfo(id)
		if t == nil {
			continue
		}
		agent := l.Detected.Name
		if agent == "" && t.Agent != "Shell" {
			agent = t.Agent
		}
		if agent == "" {
			continue
		}
		card := agentCard{ID: id, Agent: agent, Status: l.Status, Since: l.Status.Since, Name: a.terminalTitle(id, t.Name)}
		if card.Name == "" || card.Name == T("Terminal") {
			card.Name = agent
		}
		if p := a.state.Project(t.ProjectID); p != nil {
			card.Project = p.Name
		}
		if name := titleName(l.title, agent); name != "" && name != card.Name {
			card.Title = name
		}
		if card.Since.IsZero() {
			card.Since = l.Created
		}
		switch {
		case l.Status.needsYou():
			card.group = groupNeedsYou
		case l.Status.State == "working":
			card.group = groupWorking
		default:
			card.group = groupIdle
		}
		cards = append(cards, card)
	}
	slices.SortFunc(cards, func(x, y agentCard) int {
		return cmp.Or(cmp.Compare(x.group, y.group), x.Since.Compare(y.Since), cmp.Compare(x.ID, y.ID))
	})
	return cards
}

// showOverview puts the board in front, over the terminal and files.
func (a *App) showOverview() {
	a.hideUsage()
	a.tasks.Open = false
	a.overview = true
	a.focusMode = false
	a.preview = nil
	a.previewRequest++
}

// toggleOverview shows the board, or goes back from it to the terminal.
func (a *App) toggleOverview() {
	if a.overviewShown() {
		a.overview = false
		return
	}
	a.showOverview()
}

// overviewShown: the board is in front.
func (a *App) overviewShown() bool {
	return !a.usage.Open && !a.tasks.Open && a.overview && a.preview == nil
}

// overviewTab is the first tab of the title bar, which shows the board,
// with how many agents run, in yellow while some wait on the person.
func (a *App) overviewTab(c *ui.Context) {
	front := a.overviewShown()
	tab := tabLook(c, "overview-tab", front, false)
	tab.Children(func() {
		tabMarks(c, front, false)
		label := T("Agents")
		e := ui.ButtonBase(c.Key("select")).Label(label).Tooltip(label + " · " + shortcut("A")).Height(28).Gap(7).TextColor(muted)
		if front {
			e.TextColor(fg)
		} else if tab.Hovered() {
			e.TextColor(fg.Mix(muted, .3))
		}
		running, waiting := a.agentCounts()
		e.Transition(fade).Children(func() {
			icon(c, "grid").Size(14, 14)
			ui.Text(c, label).FontSize(12).SingleLine()
			if running > 0 {
				col, ground := faint, fg.Alpha(.07)
				if waiting > 0 {
					col, ground = yellow, yellow.Alpha(.16)
				}
				ui.Box(c.Key("count")).Height(16).MinWidth(16).Padding(0, 5).Radius(8).Background(ground).Center().Children(func() {
					ui.Textf(c, "%d", running).FontSize(10).FontWeight(600).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
		}).OnClick(a.showOverview)
	})
}

// agentCounts counts the agents running, and those that need the person.
func (a *App) agentCounts() (running, waiting int) {
	for id, l := range a.live {
		if !l.Running || l.History {
			continue
		}
		if t := a.terminalInfo(id); l.Detected.Name != "" || t != nil && t.Agent != "Shell" {
			running++
			if l.Status.needsYou() {
				waiting++
			}
		}
	}
	return running, waiting
}

// overviewView is the board.
func (a *App) overviewView(c *ui.Context) {
	cards := a.agentCards()
	var counts [3]int
	for _, card := range cards {
		counts[card.group]++
	}
	ui.Row(c.Key("overview-head")).Height(56).Shrink(0).Padding(0, 14, 0, 22).Gap(6).Children(func() {
		ui.Text(c, T("Agents")).FontSize(16).FontWeight(700).Margin(0, 10, 0, 0)
		a.filterPill(c, -1, T("All"), len(cards), muted)
		for g, name := range groupNames {
			a.filterPill(c, g, T(name), counts[g], groupColor(g))
		}
		ui.Spacer(c)
		if a.state.Project(a.state.ActiveProject) != nil {
			e := button(c, "overview-start", T("Start agent…"))
			e.OnClick(a.newSessionForm)
		}
	})
	if len(cards) == 0 {
		ui.Column(c.Key("overview-empty")).Grow(1).FillWidth().Center().Gap(12).Padding(20).Children(func() {
			emptyIcon(c, "spark", muted)
			ui.Text(c, T("No agents running")).FontSize(13).TextColor(muted)
			if a.state.Project(a.state.ActiveProject) != nil {
				ui.PrimaryButton(c.Key("overview-first"), T("Start agent…")).Height(32).PaddingX(16).Margin(4, 0, 0, 0).OnClick(a.newSessionForm)
			}
		})
		return
	}
	filter := a.agentFilter - 1 // 0 in the state is all
	ui.Scroll(c.Key("overview-body")).Grow(1).FillWidth().MinHeight(0).Padding(0, 22, 22, 22).Children(func() {
		body := ui.Column(c.Key("overview-groups")).FillWidth().Gap(22)
		cols := gridColumns(body.Bounds().W, 280, 14, 4)
		body.Children(func() {
			shown := 0
			for g := range groupNames {
				if filter >= 0 && g != filter {
					continue
				}
				group := slices.DeleteFunc(slices.Clone(cards), func(card agentCard) bool { return card.group != g })
				if len(group) == 0 {
					continue
				}
				shown++
				ui.Column(c.Key(groupNames[g])).FillWidth().Gap(10).Children(func() {
					if filter < 0 {
						ui.Row(c).Gap(8).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(groupColor(g))
							ui.Text(c, T(groupNames[g])).FontSize(11).FontWeight(600).TextColor(muted)
							ui.Textf(c, "%d", len(group)).FontSize(11).TextColor(faint)
						})
					}
					ui.Grid(c.Key("cards")).Columns(cols).Gap(14).FillWidth().Children(func() {
						for _, card := range group {
							a.agentCardView(c, card)
						}
					})
				})
			}
			if shown == 0 {
				ui.Text(c, T("No agents here")).FontSize(12).TextColor(faint).Padding(30, 0)
			}
		})
	})
}

// gridColumns is how many columns of at least min wide, gap apart, fit in
// width, up to most; one before the width is known.
func gridColumns(width, min, gap float32, most int) int {
	if width <= 0 {
		return 1
	}
	return max(1, minInt(most, int((width+gap)/(min+gap))))
}

func minInt(x, y int) int {
	if x < y {
		return x
	}
	return y
}

// groupColor is the color of a group's dot and count.
func groupColor(g int) ui.Color {
	switch g {
	case groupNeedsYou:
		return yellow
	case groupWorking:
		return accent
	}
	return faint
}

// filterPill narrows the board to a group (-1 all), with how many agents
// it holds.
func (a *App) filterPill(c *ui.Context, g int, label string, n int, col ui.Color) {
	on := a.agentFilter == g+1
	e := ui.ButtonBase(c.Key("filter-"+label)).Label(label).Height(26).Padding(0, 10).Gap(6).Radius(13).Background(fg.Alpha(0)).Border(1, border.Alpha(0)).TextColor(muted)
	switch {
	case on:
		e.TextColor(fg)
	case e.Hovered():
		e.Background(fg.Alpha(.05)).TextColor(fg)
	}
	e.Transition(fade).Children(func() {
		if on {
			ui.Box(c.Key("filter-mark")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Radius(13).
				Background(bgRaised).Border(1, edge).IgnoreInput(true).ZIndex(-1).
				Transition(ui.ElementTransition{Animation: &slide, Match: filterMark{}})
		}
		if g >= 0 {
			ui.Box(c).Size(6, 6).Radius(3).Background(col)
		}
		ui.Text(c, label).FontSize(12).SingleLine()
		if n > 0 || on {
			ui.Textf(c, "%d", n).FontSize(11).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
		}
	}).OnClick(func() { a.agentFilter = g + 1 })
}

// agentCardView is an agent's card: its mark, its conversation and
// project, what it is doing, and since when; a click brings its terminal
// forward.
func (a *App) agentCardView(c *ui.Context, card agentCard) {
	waits := card.Status.waits()
	e := ui.ButtonBase(c.Key(card.ID)).Label(Tf("Agent %s", card.Name)).MinHeight(100).Padding(14, 14, 12, 14).Gap(10).Radius(10).
		Background(bgSide).Border(1, edge).Column().AlignItems(ui.Stretch)
	switch {
	case waits && e.Hovered():
		e.Background(bgSide.Mix(yellow, .1)).Border(1, yellow.Alpha(.7))
	case waits:
		e.Background(bgSide.Mix(yellow, .06)).Border(1, yellow.Alpha(.45))
	case e.Hovered():
		e.Background(bgRaised.Alpha(.6)).Border(1, fg.Alpha(.16))
	}
	e.Transition(ui.ElementTransition{Colors: true, Duration: 160 * time.Millisecond, Animation: &slide, Position: true, Match: agentMatch(card.ID),
		Enter: &ui.Motion{Scale: .96}, Exit: &ui.Motion{Scale: .96}})
	e.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			agentIcon(c, card.Agent, 30)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, card.Name).FontSize(13).FontWeight(600).SingleLine().Tooltip(card.Name)
				ui.Text(c, card.Agent).FontSize(11).TextColor(faint).SingleLine()
			})
			statusDot(c, card.Status, 8)
		})
		ui.Box(c).Grow(1)
		ui.Row(c).Gap(8).Children(func() {
			line, col := T("Running"), muted
			if text := card.Status.describe(); text != "" {
				line = text
			}
			if c2, ok := card.Status.color(); ok && card.Status.needsYou() {
				col = c2
			}
			if card.Title != "" && !card.Status.needsYou() {
				line = card.Title
			}
			if card.Project != "" {
				line = card.Project + " · " + line
			}
			ui.Text(c, line).FontSize(12).TextColor(col).SingleLine().Grow(1).MinWidth(0).Tooltip(line)
			ui.Text(c, humanTime(card.Since)).FontSize(10).TextColor(faint).SingleLine().Shrink(0)
		})
	})
	e.OnClick(func() { a.reveal(card.ID) })
	e.ContextMenu(func(m *ui.Menu) {
		if m.Item(T("Open")).Icon(menuIcon("arrow")).Chosen() {
			a.reveal(card.ID)
		}
		m.Separator()
		if m.Item(T("Stop process")).Icon(menuIcon("stop")).Chosen() {
			a.ask(T("Close the terminal and stop the agent in it?"), func() { a.closeTerminal(card.ID) })
		}
	})
}
