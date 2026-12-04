package desktop

import (
	"cmp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func modal(c *ui.Context, key string, open *bool, width float32, fn func()) {
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(width).MaxWidthPercent(90).MaxHeightPercent(90).Padding(24).Gap(12)
		fn()
	})
}

// dialogLook dims the window and raises the panel over it as it opens.
func dialogLook(c *ui.Context, backdrop, panel ui.Element, liveEditor ...bool) {
	scrim, rim, shadowCol := dialogColors()
	reduce := c.Preferences().ReduceMotion
	motion := ui.ElementTransition{
		Duration:     240 * time.Millisecond,
		Ease:         easeFluid,
		ExitDuration: 150 * time.Millisecond,
		ExitEase:     easeFluid,
		Enter:        &ui.Motion{},
		Exit:         &ui.Motion{},
	}
	if reduce {
		motion = ui.ElementTransition{Duration: 150 * time.Millisecond, ExitDuration: 150 * time.Millisecond, Enter: &ui.Motion{}, Exit: &ui.Motion{}}
	}
	// MyGo's diff divider (verified through v0.11.1) retains a per-frame element
	// in its paint callback; it cannot be replayed in an exit copy after close.
	if len(liveEditor) > 0 && liveEditor[0] {
		motion.Exit = nil
	}
	backdrop.Background(scrim).Transition(motion)
	panel.Radius(radiusDialog).Background(bgElevated).Border(1, rim).Shadow(0, 20, 48, -12, shadowCol)
	// The backdrop owns the exit copy, including the panel.
	panelMotion := ui.ElementTransition{Colors: true, Duration: 240 * time.Millisecond, Ease: easeFluid, Enter: &ui.Motion{Y: 10, Scale: .96}}
	if reduce {
		panelMotion = ui.ElementTransition{Colors: true, Duration: 150 * time.Millisecond, Enter: &ui.Motion{}}
	}
	panel.Transition(panelMotion)
}

func dialogColors() (scrim, rim, shadow ui.Color) {
	if dark {
		return ui.RGBA(0, 0, 0, .55), fg.Alpha(.10), ui.RGBA(0, 0, 0, dialogShadow())
	}
	return ui.RGBA(20, 20, 30, .22), edge, ui.RGBA(24, 26, 38, dialogShadow())
}

// dialogShadow is how dark a dialog's shadow is: faint in light mode, deeper in dark.
func dialogShadow() float32 {
	if dark {
		return .64
	}
	return .16
}

func dialogTitle(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(textHeading).FontWeight(700).Margin(0, 0, 4, 0)
}

func field(c *ui.Context, label string, fn func()) {
	ui.Column(c).Gap(6).Children(func() { ui.Text(c, label).FontSize(textBody).TextColor(muted); fn() })
}
func (a *App) dialogs(c *ui.Context) {
	a.pushDialog(c)
	a.usageDialogs(c)
	a.taskDialogs(c)
	a.groupDialog(c)
	modal(c, "project-dialog", &a.projectForm.Open, 590, func() {
		f := &a.projectForm
		title := T("Add project")
		if f.ID != "" {
			title = T("Edit project")
		}
		dialogTitle(c, title)
		submitProject := func() {
			if !f.Saving {
				a.saveProject()
			}
		}
		field(c, T("Project name"), func() {
			ui.TextInput(c.Key("project-name"), &f.Name).Label(T("Project name")).Placeholder(T("The folder's name if empty")).Height(heightControl).AutoFocus().OnSubmit(submitProject)
		})
		field(c, T("Main folder"), func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("project-root"), &f.Root).Label(T("Main folder")).Placeholder(T("The folder the project works in")).Height(heightControl).Grow(1).OnSubmit(submitProject)
				button(c, "choose-main", T("Choose…")).OnClick(func() { a.pickDirectory(false) })
			})
		})
		field(c, T("Extra folders"), func() {
			ui.TextArea(c.Key("extra-roots"), &f.Extra).Label(T("Extra folders")).Placeholder(T("One per line: a parent folder, or another project's")).Height(96).FontSize(textBody)
			button(c, "choose-extra", T("Add folders…")).OnClick(func() { a.pickDirectory(true) })
		})
		if len(a.state.ProjectGroups) > 0 {
			field(c, T("Group"), func() {
				ids := make([]string, 0, len(a.state.ProjectGroups)+1)
				ids = append(ids, "")
				for _, g := range a.state.ProjectGroups {
					ids = append(ids, g.ID)
				}
				dropdownOf(c, "project-group", &f.GroupID, ids, func(id string) string {
					if id == "" {
						return T("Ungrouped")
					}
					if g := a.state.ProjectGroup(id); g != nil {
						return g.Name
					}
					return id
				}, T("Ungrouped")).Label(T("Group")).FillWidth()
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(textBody)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).Disabled(f.Saving).OnClick(func() { f.Open = false })
			label := T("Save project")
			if f.Saving {
				label = T("Saving…")
			}
			primaryButton(c, "save-project", label).Disabled(f.Saving).OnClick(a.saveProject)
		})
	})
	modal(c, "session-dialog", &a.sessionForm.Open, 550, func() {
		f := &a.sessionForm
		title := T("New session")
		if f.ParentID != "" {
			title = T("Start subagent")
		}
		dialogTitle(c, title)
		field(c, T("Agent"), func() {
			ui.Row(c).Gap(10).Children(func() {
				dropdown(c, "agent-select", &f.Agent, agentLabels()).Label(T("Agent type")).Grow(1)
				if found, known := a.agentsFound[agentID(f.Agent)]; known && !found {
					ui.Text(c, T("Not installed")).FontSize(textBody).TextColor(yellow)
				}
			})
		})
		field(c, T("Session name"), func() {
			ui.TextInput(c.Key("session-name"), &f.Name).Label(T("Session name")).Placeholder(T("e.g. Refactor the sign-in flow")).Height(heightControl).AutoFocus().OnSubmit(a.createSession)
		})
		if agentID(f.Agent) == agentCustom {
			field(c, T("Program"), func() {
				ui.TextInput(c.Key("program"), &f.Program).Label(T("Program")).Placeholder(T("A program's name or full path")).Height(heightControl).OnSubmit(a.createSession)
			})
		}
		if f.Agent != "Shell" {
			field(c, T("Arguments, one per line"), func() {
				ui.TextArea(c.Key("args"), &f.Args).Label(T("Arguments")).Placeholder(T("Optional: a CLI's resume command, a model option")).Height(70)
			})
		}
		if f.ParentID != "" {
			field(c, T("Task"), func() {
				ui.TextArea(c.Key("subagent-task"), &f.Prompt).Label(T("Subagent task")).Height(90)
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(textBody).TextColor(red)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { f.Open = false })
			primaryButton(c, "start-session", T("Start session")).OnClick(a.createSession)
		})
	})
	modal(c, "rename-dialog", &a.renameOpen, 430, func() {
		saveRename := func() {
			name := strings.TrimSpace(a.renameText)
			if name == "" {
				return
			}
			if s := a.state.Session(a.renameID); s != nil {
				s.Name = name
				s.CustomName = true
				a.save()
			}
			a.renameOpen = false
		}
		dialogTitle(c, T("Rename session"))
		ui.TextInput(c.Key("rename-input"), &a.renameText).Label(T("New name")).Height(heightControl).AutoFocus().OnSubmit(saveRename)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { a.renameOpen = false })
			primaryButton(c, "rename-save", T("Save name")).Disabled(strings.TrimSpace(a.renameText) == "").OnClick(saveRename)
		})
	})
	if a.devices.selected == "" {
		a.popupView(c)
	}
	a.fileDialog(c)
	a.settingsDialog(c)
	a.deviceDialog(c)
	a.keysDialog(c)
	a.dataDirectoryDialog(c)
	a.worktreeDialog(c)
	a.toolDialog(c)
	a.paletteView(c)
	modal(c, "confirm-dialog", &a.confirmOpen, 450, func() {
		ui.Text(c, a.confirmText).FontSize(textTitle).FontWeight(600).Margin(0, 0, 8, 0)
		if a.confirmWarning != "" {
			ui.Row(c.Key("confirm-warning")).FillWidth().Padding(10, 12).Gap(10).Radius(radiusControl).
				Background(danger.step(3)).Border(1, danger.step(6)).AlignItems(ui.Start).Children(func() {
				icon(c, "alert").Size(16, 16).TextColor(danger.step(11))
				ui.Text(c, a.confirmWarning).FontSize(textBody).TextColor(danger.step(11)).Grow(1).MinWidth(0)
			})
		}
		ui.Row(c).Justify(ui.End).Gap(10).Margin(4, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { a.confirmOpen = false })
			act := func() {
				a.confirmOpen = false
				if a.confirmAction != nil {
					a.confirmAction()
				}
			}
			if a.confirmWarning != "" {
				dangerButton(c, "confirm", cmp.Or(a.confirmLabel, T("Confirm"))).OnClick(act)
			} else {
				primaryButton(c, "confirm", cmp.Or(a.confirmLabel, T("Confirm"))).OnClick(act)
			}
		})
	})
}

// popupView shows a file over the window, when files open there.
func (a *App) popupView(c *ui.Context) {
	if a.popup != nil && !a.popupOpen {
		// Escape or a click beside it closed it.
		a.closePopup()
	}
	if a.popup == nil {
		a.popupExit(c)
		return
	}
	a.popupLeaving = nil
	ui.DialogBase(c.Key("file-popup"), &a.popupOpen, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel, true)
		panel.Width(1100).MaxWidthPercent(92).HeightPercent(86).Padding(cardInset + 1)
		a.documentView(c, a.popup)
	})
}

// Rebuild a closing editor for each frame instead of replaying MyGo's saved
// paint callbacks. The disappearing overlay takes neither input nor focus.
func (a *App) popupExit(c *ui.Context) {
	p := a.popupLeaving
	if p == nil {
		return
	}
	if a.popup != nil || c.Preferences().ReduceMotion || c.Instant() {
		a.popupLeaving = nil
		return
	}
	scrim, rim, shadow := dialogColors()
	ui.Overlay(c.Key("file-exit"), func() {
		back := ui.Box(c.Key(p)).Absolute().Left(0).Right(0).Top(0).Bottom(0).Center().IgnoreInput(true)
		started := ui.Local(back, "start", func() time.Time { return c.Now() })
		t := min(float32(c.Now().Sub(*started))/float32(150*time.Millisecond), 1)
		if t >= 1 {
			a.popupLeaving = nil
			return
		}
		eased := easeFluid(t)
		back.Background(scrim).Opacity(1 - eased).Children(func() {
			ui.Column(c).Width(1100).MaxWidthPercent(92).HeightPercent(86).Padding(cardInset+1).
				Radius(radiusDialog).Background(bgElevated).Border(1, rim).Shadow(0, 20, 48, -12, shadow).
				Translate(0, 8*eased).Children(func() { a.documentView(c, p) })
		})
		c.Invalidate()
	})
}
