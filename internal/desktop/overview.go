package desktop

import (
	"cmp"
	"slices"
	"time"

	"carrel/internal/workspace"
	s "github.com/egoist/mygo/style"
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
func (a *App) overviewTab() {
	front := a.overviewShown()
	// No close button at its end: as wide a margin each side.
	tab := tabLook("overview-tab", front, false).Style(s.Padding(0, 10))
	tab.Children(func() {
		tabMarks(front, false)
		label := T("Agents")
		e := ui.ButtonBase().Key("select").Label(label).Tooltip(label+" · "+shortcut("A")).Style(s.Height(28), s.Gap(8), themeStyle(func() s.Attr {
			return s.TextColor(muted)
		}))

		if front {
			e.Style(themeStyle(func() s.Attr {
				return s.TextColor(fg)
			}))
		} else {
			tab.Group()
			e.Style(themeStyle(func() s.Attr {
				return s.GroupHover(s.TextColor(fg.Mix(muted, .3)))
			}))
		}
		running, _ := a.agentCounts()
		e.Style(fade).Children(func() {
			icon("grid").Style(s.Width(14), s.Height(14))
			ui.Text(label).Style(themeStyle(func() s.Attr {
				return s.FontSize(textBody)
			}), s.SingleLine(true))
			if running > 0 {
				col, ground := faint, fg.Alpha(.07)
				ui.Box().Key("count").Style(s.Height(16), s.MinWidth(16), s.Padding(0, 5), s.Radius(8), s.Background(ground), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Textf("%d", running).Style(themeStyle(func() s.Attr {
						return s.FontSize(textMicro)
					}), s.FontWeight(600), s.TextColor(col)).ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
		}).OnClick(modelAction(a.showOverview))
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
func (a *App) overviewView() {
	modelSection(func() any { return []any{a.agentCards(), a.agentFilter} }, func() {
		cards := a.agentCards()
		var counts [3]int
		for _, card := range cards {
			counts[card.group]++
		}
		pageHeader("overview-head", T("Agents"), func() {
			a.agentFilterControl(len(cards), counts)
			ui.Spacer()
			modelShow(func() bool {
				return a.state.Project(a.state.ActiveProject) != nil
			}, func() {
				e := button("overview-start", T("Start agent…"))
				e.OnClick(modelAction(a.newSessionForm))
			})
		})
		if len(cards) == 0 {
			ui.Column().Key("overview-empty").Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(20)).Children(func() {
				emptyIcon("spark", muted)
				ui.Text(T("No agents running")).Style(themeStyle(func() s.Attr {
					return s.FontSize(textLabel)
				}), themeStyle(func() s.Attr {
					return s.TextColor(muted)
				}))
				modelShow(func() bool {
					return a.state.Project(a.state.ActiveProject) != nil
				}, func() {
					primaryButton("overview-first", T("Start agent…")).Style(s.Padding(0, 16, 0, 16), s.Margin(4, 0, 0, 0)).OnClick(modelAction(a.newSessionForm))
				})
			})
			return
		}
		filter := a.agentFilter - 1 // 0 in the state is all
		body := ui.ScrollView().Key("overview-body").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 22, 22, 22))
		// As many columns as cards of cardMinWidth fit, from the width the
		// board had in the frame before.
		size := body.Size()
		columns := func() int { return max(1, int((size.Get().Width-44+cardGap)/(cardMinWidth+cardGap))) }
		body.Children(func() {
			ui.Column().Key("overview-groups").Style(s.Width(s.Fill), s.Gap(22)).Children(func() {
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
					ui.Column().Key(groupNames[g]).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						if filter < 0 {
							ui.Row().Style(s.Height(22), s.Padding(0, 2), s.Gap(6)).Children(func() {
								ui.Text(T(groupNames[g])).Style(themeStyle(func() s.Attr {
									return s.FontSize(textSmall)
								}), s.FontWeight(600), themeStyle(func() s.Attr {
									return s.TextColor(muted)
								}))
								ui.Textf("%d", len(group)).Style(themeStyle(func() s.Attr {
									return s.FontSize(textSmall)
								}), themeStyle(func() s.Attr {
									return s.TextColor(faint)
								})).ContentTransition(ui.ContentTransition{Numeric: true})
							})
						}
						ui.Box().Key("cards").Style(s.Dynamic(func() s.Attr { return s.Columns(s.Repeat(columns(), s.Fr(1))) }), s.Gap(cardGap), s.Width(s.Fill)).Children(func() {
							for _, card := range group {
								a.agentCardView(card)
							}
						})
					})
				}
				if shown == 0 {
					ui.Text(T("No agents here")).Style(themeStyle(func() s.Attr {
						return s.FontSize(textBody)
					}), themeStyle(func() s.Attr {
						return s.TextColor(faint)
					}), s.Padding(30, 10))
				}
			})
		})
	})
}

// The board's cards: the narrowest a card gets before a column goes, and
// the room between them.
const cardMinWidth, cardGap = 260, 12

// agentFilterControl narrows the board to a group, or shows all, each
// with how many agents it holds: the same segments as every other choice
// of a view, as the usage page's period.
func (a *App) agentFilterControl(all int, counts [3]int) {
	labels := []string{T("All")}
	for _, name := range groupNames {
		labels = append(labels, T(name))
	}
	segments(&a.agentFilter, len(labels), func(i int, on bool) {
		n := all
		if i > 0 {
			n = counts[i-1]
		}
		ui.Text(labels[i]).Style(themeStyle(func() s.Attr {
			return s.FontSize(textBody)
		}), s.SingleLine(true))
		if n > 0 || on {
			segmentCount(n, on)
		}
	}, labels...).Label(T("Show agents"))
}

// agentCardView is an agent's card on the board: its mark, name and
// project at the top, what it is doing below, and since when with its
// state at the foot; a click brings its terminal forward.
func (a *App) agentCardView(card agentCard) {
	waits := card.Status.waits()
	// Two preview lines and larger text must be able to expand the card;
	// shrinking a text box does not reduce the number of lines it paints.
	e := ui.ButtonBase().Key(card.ID).Label(Tf("Agent %s", card.Name)).Style(s.MinHeight(86), s.MinWidth(0), s.Padding(12, 14), s.Radius(radiusSurface), themeStyle(func() s.Attr { return s.Background(cardGround()) }), s.BorderWidth(1), themeStyle(func() s.Attr {
		return s.BorderColor(edge)
	}), s.Align(s.Stretch))
	e.Style(themeStyle(func() s.Attr {
		alpha := float32(.04)
		if dark {
			alpha = 0
		}
		return s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(24, 26, 38, alpha)})
	}))
	if card.group == 2 {
		e.Style(s.Opacity(.84), s.Hover(s.Opacity(1)), s.Pressed(s.Opacity(1)))
	}
	e.Style(themeStyle(func() s.Attr {
		hoverShadow := s.RGBA(24, 26, 38, shadowAlpha()*.7)
		if dark {
			hoverShadow = s.RGBA(0, 0, 0, shadowAlpha()*.5)
		}
		return s.Hover(s.BorderWidth(1), s.BorderColor(accent.Alpha(.4)), s.Shadow(s.BoxShadow{Y: 6, Blur: 18, Spread: -2, Color: hoverShadow}))
	}), themeStyle(func() s.Attr {
		return s.Pressed(s.Background(cardGround().Mix(fg, .06)))
	}))

	e.Style(s.Of(s.Enter(s.Opacity(0), s.Scale(.96)), s.Exit(s.Opacity(0), s.Scale(.96)), ui.Animate(&ui.Transition{Colors: true, Position: true, Match: agentMatch(card.ID), Animation: slide, Opacity: true, Pose: true})))
	e.Children(func() {
		ui.Column().Key("card").Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() { a.agentCardBody(card, waits) })
	})
	e.OnClick(modelAction(func() {
		a.cardOriginID = card.ID
		a.cardOrigin = e.Bounds()
		a.reveal(card.ID)
	}))
	contextMenu(e, func(m *appMenu) {
		m.Item(T("Open")).Icon(menuIcon("arrow")).OnClick(modelAction(func() {
			a.reveal(card.ID)
		}))
		m.Separator()
		m.Item(T("Stop process")).Icon(menuIcon("stop")).OnClick(modelAction(func() {
			a.ask(T("Close the terminal and stop the agent in it?"), func() { a.stopLocalTerminal(card.ID, true) })
		}))
	})
}

// agentCardBody is what a card shows.
func (a *App) agentCardBody(card agentCard, waits bool) {
	ui.Row().Key("head").Style(s.Gap(10), s.MinWidth(0)).Children(func() {
		agentIcon(card.Agent, 30)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(card.Name).Style(themeStyle(func() s.Attr {
				return s.FontSize(textLabel)
			}), s.FontWeight(600), s.SingleLine(true)).Tooltip(card.Name)
			ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
				if card.Project != "" {
					project := ui.Row().Style(s.Gap(4), s.MinWidth(0))
					if card.Branch != "" {
						project.Style(s.Shrink(0)).Style(s.MaxWidth(s.Percent(55)))
					}
					project.Children(func() {
						icon("folder").Style(s.Width(11), s.Height(11), s.NoShrink(true), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}))
						ui.Text(card.Project).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}), s.SingleLine(true), s.MinWidth(0)).Tooltip(card.Project)
					})
				}
				if card.Branch != "" {
					ui.Row().Style(s.Gap(4), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						icon("branch").Style(s.Width(11), s.Height(11), s.NoShrink(true), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}))
						ui.Text(card.Branch).Style(themeStyle(func() s.Attr {
							return s.FontSize(textSmall)
						}), themeStyle(func() s.Attr {
							return s.TextColor(faint)
						}), s.SingleLine(true), s.MinWidth(0)).Tooltip(card.Branch)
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
	ui.Text(line).Style(themeStyle(func() s.Attr {
		return s.FontSize(textBody)
	}), s.FontWeight(s.Weight(weight)), s.TextColor(tone), s.LineHeight(1.6), s.MaxLines(2), themeStyle(func() s.Attr {
		return s.MinHeight(3.2 * textBody)
	}), s.Grow(1), s.NoShrink(true)).Tooltip(line)
	ui.Row().Key("foot").Style(s.Gap(6)).Children(func() {
		if _, visible := card.Status.color(); visible {
			ui.Box().Style(s.Width(14), s.Height(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() { statusDot(card.Status, 8) })
		}
		ui.Text(humanTime(card.Since)).Style(themeStyle(func() s.Attr {
			return s.FontSize(textSmall)
		}), themeStyle(func() s.Attr {
			return s.TextColor(faint)
		}), s.SingleLine(true))
	})
}

// cardGround is a card's face on the board: a step off the pane, so the
// card reads by its shade as much as by its edge.
func cardGround() s.Color {
	if dark {
		return gray.step(3)
	}
	return gray.step(2)
}
