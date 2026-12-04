package desktop

import (
	"cmp"
	"slices"
	"time"

	"carrel/internal/workspace"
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
	Branch  string
	Status  agentStatus
	Since   time.Time
	Title   string // latest observed activity, never a duplicate terminal title
	Failed  bool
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
		cwd := a.terminalCwd(id, l)
		if workspace.IsGeneralProject(t.ProjectID) {
			card.Project = T("General")
		} else if p := a.state.Project(t.ProjectID); p != nil {
			card.Project = p.Name
			// Use this terminal's checkout, even when the project navigator
			// has selected another one. Branches are already cached off-thread.
			if path := a.state.WorktreeFor(p.ID, cwd); path != "" {
				if w := a.state.Worktree(p.ID, path); w != nil {
					card.Branch = w.Branch
				}
			} else if workspace.Within(p.Root, cwd) {
				card.Branch = a.mainBranches[p.ID]
			}
		}
		card.Title, card.Failed = a.cardActivity(id, l)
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
	a.newChat.Open = false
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
	return !a.usage.Open && !a.tasks.Open && !a.newChat.Open && a.overview && a.preview == nil
}

// overviewTab is the first tab of the title bar, which shows the board,
// with how many agents run.
func (a *App) overviewTab(c *ui.Context) {
	front := a.overviewShown()
	// No close button at its end: as wide a margin each side.
	tab := tabLook(c, "overview-tab", front, false).Padding(0, 10)
	tab.Children(func() {
		tabMarks(c, front, false)
		label := T("Agents")
		e := ui.ButtonBase(c.Key("select")).Label(label).Tooltip(label + " · " + shortcut("A")).Height(28).Gap(8).TextColor(muted)
		if front {
			e.TextColor(fg)
		} else if tab.Hovered() {
			e.TextColor(fg.Mix(muted, .3))
		}
		running, _ := a.agentCounts()
		e.Transition(fade).Children(func() {
			icon(c, "grid").Size(14, 14)
			ui.Text(c, label).FontSize(textBody).SingleLine()
			if running > 0 {
				col, ground := faint, fg.Alpha(.07)
				ui.Box(c.Key("count")).Height(16).MinWidth(16).Padding(0, 5).Radius(8).Background(ground).Center().Children(func() {
					ui.Textf(c, "%d", running).FontSize(textMicro).FontWeight(600).TextColor(col).ContentTransition(ui.ContentTransition{Numeric: true})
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
	pageHeader(c, "overview-head", T("Agents"), func() {
		a.agentFilterControl(c, len(cards), counts)
		ui.Spacer(c)
		if a.state.Project(a.state.ActiveProject) != nil {
			e := button(c, "overview-start", T("Start agent…"))
			e.OnClick(a.newSessionForm)
		}
	})
	if len(cards) == 0 {
		ui.Column(c.Key("overview-empty")).Grow(1).FillWidth().Center().Gap(12).Padding(20).Children(func() {
			emptyIcon(c, "spark", muted)
			ui.Text(c, T("No agents running")).FontSize(textLabel).TextColor(muted)
			if a.state.Project(a.state.ActiveProject) != nil {
				primaryButton(c, "overview-first", T("Start agent…")).PaddingX(16).Margin(4, 0, 0, 0).OnClick(a.newSessionForm)
			}
		})
		return
	}
	filter := a.agentFilter - 1 // 0 in the state is all
	body := ui.Scroll(c.Key("overview-body")).Grow(1).FillWidth().MinHeight(0).Padding(0, 22, 22, 22)
	// As many columns as cards of cardMinWidth fit, from the width the
	// board had in the frame before.
	columns := max(1, int((body.Bounds().W-44+cardGap)/(cardMinWidth+cardGap)))
	body.Children(func() {
		ui.Column(c.Key("overview-groups")).FillWidth().Gap(22).Children(func() {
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
				ui.Column(c.Key(groupNames[g])).FillWidth().Gap(8).Children(func() {
					if filter < 0 {
						ui.Row(c).Height(22).Padding(0, 2).Gap(6).Children(func() {
							ui.Text(c, T(groupNames[g])).FontSize(textSmall).FontWeight(600).TextColor(muted)
							ui.Textf(c, "%d", len(group)).FontSize(textSmall).TextColor(faint).ContentTransition(ui.ContentTransition{Numeric: true})
						})
					}
					ui.Grid(c.Key("cards")).Columns(columns).Gap(cardGap).FillWidth().Children(func() {
						for _, card := range group {
							a.agentCardView(c, card)
						}
					})
				})
			}
			if shown == 0 {
				ui.Text(c, T("No agents here")).FontSize(textBody).TextColor(faint).Padding(30, 10)
			}
		})
	})
}

// The board's cards: the narrowest a card gets before a column goes, and
// the room between them.
const cardMinWidth, cardGap = 260, 12

// agentFilterControl narrows the board to a group, or shows all, each
// with how many agents it holds: the same segments as every other choice
// of a view, as the usage page's period.
func (a *App) agentFilterControl(c *ui.Context, all int, counts [3]int) {
	labels := []string{T("All")}
	for _, name := range groupNames {
		labels = append(labels, T(name))
	}
	segments(c.Key("agent-filter"), &a.agentFilter, len(labels), func(i int, on bool) {
		n := all
		if i > 0 {
			n = counts[i-1]
		}
		ui.Text(c, labels[i]).FontSize(textBody).SingleLine()
		if n > 0 || on {
			segmentCount(c, n, on)
		}
	}, labels...).Label(T("Show agents"))
}

// agentCardView is an agent's card on the board: its mark, name and
// project at the top, what it is doing below, and since when with its
// state at the foot; a click brings its terminal forward.
func (a *App) agentCardView(c *ui.Context, card agentCard) {
	waits := card.Status.waits()
	// Two preview lines and larger text must be able to expand the card;
	// shrinking a text box does not reduce the number of lines it paints.
	e := ui.ButtonBase(c.Key(card.ID)).Label(Tf("Agent %s", card.Name)).MinHeight(86).MinWidth(0).Padding(12, 14).
		Radius(radiusSurface).Background(cardGround()).Border(1, edge).AlignItems(ui.Stretch)
	if !dark {
		e.Shadow(0, 1, 3, 0, ui.RGBA(24, 26, 38, .04))
	}
	if card.group == 2 && !e.Hovered() && !e.Pressed() {
		e.Opacity(.84)
	}
	if e.Pressed() {
		e.Background(cardGround().Mix(fg, .06))
	} else if e.Hovered() {
		hoverShadow := ui.RGBA(24, 26, 38, shadowAlpha()*.7)
		if dark {
			hoverShadow = ui.RGBA(0, 0, 0, shadowAlpha()*.5)
		}
		e.Border(1, accent.Alpha(.4)).Shadow(0, 6, 18, -2, hoverShadow)
	}
	e.Transition(ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond, Animation: &slide, Position: true, Match: agentMatch(card.ID),
		Enter: &ui.Motion{Scale: .96}, Exit: &ui.Motion{Scale: .96}})
	e.Children(func() {
		ui.Column(c.Key("card")).Grow(1).MinWidth(0).Gap(10).Children(func() { a.agentCardBody(c, card, waits) })
	})
	e.OnClick(func() {
		a.cardOriginID = card.ID
		a.cardOrigin = e.Bounds()
		a.reveal(card.ID)
	})
	contextMenu(e, func(m *ui.Menu) {
		if m.Item(T("Open")).Icon(menuIcon("arrow")).Chosen() {
			a.reveal(card.ID)
		}
		m.Separator()
		if m.Item(T("Stop process")).Icon(menuIcon("stop")).Chosen() {
			a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(card.ID, true) })
		}
	})
}

// agentCardBody is what a card shows.
func (a *App) agentCardBody(c *ui.Context, card agentCard, waits bool) {
	ui.Row(c.Key("head")).Gap(10).MinWidth(0).Children(func() {
		agentIcon(c, card.Agent, 30)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, card.Name).FontSize(textLabel).FontWeight(600).SingleLine().Tooltip(card.Name)
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				if card.Project != "" {
					project := ui.Row(c).Gap(4).MinWidth(0)
					if card.Branch != "" {
						project.Shrink(0).MaxWidthPercent(55)
					}
					project.Children(func() {
						icon(c, "folder").Size(11, 11).Shrink(0).TextColor(faint)
						ui.Text(c, card.Project).FontSize(textSmall).TextColor(faint).SingleLine().MinWidth(0).Tooltip(card.Project)
					})
				}
				if card.Branch != "" {
					ui.Row(c).Gap(4).Grow(1).Basis(0).MinWidth(0).Children(func() {
						icon(c, "branch").Size(11, 11).Shrink(0).TextColor(faint)
						ui.Text(c, card.Branch).FontSize(textSmall).TextColor(faint).SingleLine().MinWidth(0).Tooltip(card.Branch)
					})
				}
			})
		})
	})
	line, tone, weight := card.Title, muted, 400
	if card.Failed {
		tone = red
	}
	if waits {
		line = card.Status.describe()
		tone, weight = fg, 500
	} else if card.Status.State == "error" {
		line, tone = card.Status.describe(), red
	}
	if line == "" {
		line, tone = T("No activity yet"), faint
	}
	// Noto CJK's ascent + descent on Linux can exceed 1.5 em. Reserve two
	// 1.6 em lines, including when the placeholder only occupies one line,
	// so fallback fonts cannot expand the preview and move the footer.
	ui.Text(c, line).FontSize(textBody).FontWeight(weight).TextColor(tone).LineHeight(1.6).
		MaxLines(2).MinHeight(3.2 * textBody).Grow(1).Shrink(0).Tooltip(line)
	ui.Row(c.Key("foot")).Gap(6).Children(func() {
		if _, visible := card.Status.color(); visible {
			ui.Box(c).Size(14, 14).Center().Shrink(0).Children(func() { statusDot(c, card.Status, 8) })
		}
		ui.Text(c, humanTime(card.Since)).FontSize(textSmall).TextColor(faint).SingleLine()
	})
}

// cardGround is a card's face on the board: a step off the pane, so the
// card reads by its shade as much as by its edge.
func cardGround() ui.Color {
	if dark {
		return gray.step(3)
	}
	return gray.step(2)
}
