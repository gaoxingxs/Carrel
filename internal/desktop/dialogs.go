package desktop

import (
	"cmp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func modal(key string, open *bool, width float32, fn func()) {
	ui.DialogBase(bindField(open), func(backdrop, panel ui.Element) {
		panel.Key(

			key)
		dialogLook(backdrop, panel)

		panel.Style(style.Width(width)).Style(style.MaxWidth(style.Percent(90))).Style(style.MaxHeight(style.Percent(90))).Style(style.Padding(24)).Style(style.Gap(12))
		fn()
	})

}

// dialogLook dims the window and raises the panel over it as it opens.
func dialogLook(backdrop, panel ui.Element, liveEditor ...bool) {
	c := ui.Current()
	scrim := themeStyle(func() style.Attr { scrim, _, _ := dialogColors(); return style.Background(scrim) })
	rim := themeStyle(func() style.Attr {
		_, rim, shadow := dialogColors()
		return style.Of(style.BorderColor(rim), style.Shadow(style.BoxShadow{Y: 20, Blur: 48, Spread: -12, Color: shadow}))
	})
	reduce := ui.Untrack(c.Preferences).ReduceMotion
	motion := style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{ExitDuration: 150 * time.Millisecond,
		ExitEase: easeFluid, Animation: ui.Animation{Duration: 240 * time.Millisecond,
			Ease: easeFluid}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}))

	if reduce {
		motion = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{ExitDuration: 150 * time.Millisecond, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}))
	}
	backdrop.Style(scrim).Style(motion)
	panel.Style(style.Radius(radiusDialog)).Style(themeStyle(func() style.Attr {
		return style.Background(bgElevated)
	})).Style(style.BorderWidth(1), rim)

	panelMotion := style.Of(style.Enter(style.Opacity(0), style.Y(10), style.Scale(.96)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: easeFluid}, Opacity: true, Pose: true}))
	if reduce {
		panelMotion = style.Of(style.Enter(style.Opacity(0)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}, Opacity: true, Pose: true}))
	}
	panel.Style(panelMotion)
}

func dialogColors() (scrim, rim, shadow style.Color) {
	if dark {
		return style.RGBA(0, 0, 0, .55), fg.Alpha(.10), style.RGBA(0, 0, 0, dialogShadow())
	}
	return style.RGBA(20, 20, 30, .22), edge, style.RGBA(24, 26, 38, dialogShadow())
}

// dialogShadow is how dark a dialog's shadow is: faint in light mode, deeper in dark.
func dialogShadow() float32 {
	if dark {
		return .64
	}
	return .16
}

func dialogTitle(text string) {
	ui.Text(text).Style(themeStyle(func() style.Attr {
		return style.FontSize(textHeading)
	}), style.FontWeight(700), style.Margin(0, 0, 4, 0))
}

func field(label string, fn func()) {
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Text(label).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		fn()
	})
}
func (a *App) dialogs() {
	a.pushDialog()
	a.usageDialogs()
	a.taskDialogs()
	a.groupDialog()
	modal("project-dialog", &a.projectForm.Open, 590, func() {
		f := &a.projectForm
		title := T("Add project")
		if f.ID != "" {
			title = T("Edit project")
		}
		dialogTitle(title)
		submitProject := func() {
			if !f.Saving {
				a.saveProject()
			}
		}
		field(T("Project name"), func() {
			ui.TextInput(bindField(&f.Name)).Placeholder(T("The folder's name if empty")).OnSubmit(modelAction(submitProject)).Key("project-name").Label(T("Project name")).Style(style.Height(heightControl)).AutoFocus()
		})
		field(T("Main folder"), func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.TextInput(bindField(&f.Root)).Placeholder(T("The folder the project works in")).OnSubmit(modelAction(submitProject)).Key("project-root").Label(T("Main folder")).Style(style.Height(heightControl), style.Grow(1))
				button("choose-main", T("Choose…")).OnClick(modelAction(func() { a.pickDirectory(false) }))
			})
		})
		field(T("Extra folders"), func() {
			ui.TextArea(bindField(&f.Extra)).Placeholder(T("One per line: a parent folder, or another project's")).Key("extra-roots").Label(T("Extra folders")).Style(style.Height(96), themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}))
			button("choose-extra", T("Add folders…")).OnClick(modelAction(func() { a.pickDirectory(true) }))
		})
		modelShow(func() bool {
			return len(a.state.ProjectGroups) > 0
		}, func() {
			field(T("Group"), func() {
				ids := make([]string, 0, len(a.state.ProjectGroups)+1)
				ids = append(ids, "")
				for _, g := range a.state.ProjectGroups {
					ids = append(ids, g.ID)
				}
				dropdownOf("project-group", &f.GroupID, ids, func(id string) string {
					if id == "" {
						return T("Ungrouped")
					}
					if g := a.state.ProjectGroup(id); g != nil {
						return g.Name
					}
					return id
				}, T("Ungrouped")).Label(T("Group")).Style(style.Width(style.Fill))
			})
		})
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() style.Attr {
					return style.TextColor(red)
				}), themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}))
			})
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			button("cancel", T("Cancel")).Disabled(modelValue(func() bool {
				return f.Saving
			})).OnClick(modelAction(func() { f.Open = false }))
			label := T("Save project")
			if f.Saving {
				label = T("Saving…")
			}
			primaryButton("save-project", label).Disabled(modelValue(func() bool {
				return f.Saving
			})).OnClick(modelAction(a.saveProject))
		})
	})
	modal("session-dialog", &a.sessionForm.Open, 550, func() {
		f := &a.sessionForm
		title := T("New session")
		if f.ParentID != "" {
			title = T("Start subagent")
		}
		dialogTitle(title)
		field(T("Agent"), func() {
			ui.Row().Style(style.Gap(10)).Children(func() {
				dropdown("agent-select", &f.Agent, agentLabels()).Label(T("Agent type")).Style(style.Grow(1))
				modelShow(func() bool { found, known := a.agentsFound[agentID(f.Agent)]; return known && !found }, func() {
					ui.Text(T("Not installed")).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(yellow)
					}))
				})
			})
		})
		field(T("Session name"), func() {
			ui.TextInput(bindField(&f.Name)).Placeholder(T("e.g. Refactor the sign-in flow")).OnSubmit(modelAction(a.createSession)).Key("session-name").Label(T("Session name")).Style(style.Height(heightControl)).AutoFocus()
		})
		modelShow(
			func() bool {
				return agentID(f.Agent) == agentCustom
			}, func() {
				field(T("Program"), func() {
					ui.TextInput(bindField(&f.Program)).Placeholder(T("A program's name or full path")).OnSubmit(modelAction(a.createSession)).Key("program").Label(T("Program")).Style(style.Height(heightControl))
				})
			})
		modelShow(
			func() bool {
				return f.Agent != "Shell"
			}, func() {
				field(T("Arguments, one per line"), func() {
					ui.TextArea(bindField(&f.Args)).Placeholder(T("Optional: a CLI's resume command, a model option")).Key("args").Label(T("Arguments")).Style(style.Height(70))
				})
			})
		modelShow(
			func() bool {
				return f.ParentID != ""
			}, func() {
				field(T("Task"), func() {
					ui.TextArea(bindField(&f.Prompt)).Key("subagent-task").Label(T("Subagent task")).Style(style.Height(90))
				})
			})
		modelShow(
			func() bool {
				return f.Error != ""
			}, func() {
				ui.Text(modelValue(func() string {
					return f.Error
				})).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), themeStyle(func() style.Attr {
					return style.TextColor(red)
				}))
			})
		ui.Row().Style(style.Gap(10), style.Justify(style.End), style.Margin(8, 0, 0, 0)).Children(func() {
			button("cancel", T("Cancel")).OnClick(modelAction(func() { f.Open = false }))
			primaryButton("start-session", T("Start session")).OnClick(modelAction(a.createSession))
		})
	})
	modal("rename-dialog", &a.renameOpen, 430, func() {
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
		dialogTitle(T("Rename session"))
		ui.TextInput(bindField(&a.renameText)).OnSubmit(modelAction(saveRename)).Key("rename-input").Label(T("New name")).Style(style.Height(heightControl)).AutoFocus()
		ui.Row().Style(style.Justify(style.End), style.Gap(10)).Children(func() {
			button("cancel", T("Cancel")).OnClick(modelAction(func() { a.renameOpen = false }))
			primaryButton("rename-save", T("Save name")).Disabled(modelValue(func() bool {
				return strings.TrimSpace(a.renameText) == ""
			})).OnClick(modelAction(saveRename))
		})
	})
	modelShow(func() bool { return a.devices.selected == "" }, a.popupView)
	a.fileDialog()
	a.settingsDialog()
	a.deviceDialog()
	a.keysDialog()
	a.dataDirectoryDialog()
	a.worktreeDialog()
	a.toolDialog()
	a.paletteView()
	modal("confirm-dialog", &a.confirmOpen, 450, func() {
		ui.Text(modelValue(func() string {
			return a.confirmText
		})).Style(themeStyle(func() style.Attr {
			return style.FontSize(textTitle)
		}), style.FontWeight(600), style.Margin(0, 0, 8, 0))
		modelShow(
			func() bool {
				return a.confirmWarning != ""
			}, func() {
				ui.Row().Key("confirm-warning").Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Radius(radiusControl), themeStyle(func() style.Attr {
					return style.Background(danger.step(3))
				}), style.BorderWidth(1), themeStyle(func() style.Attr {
					return style.BorderColor(danger.step(6))
				}), style.Align(style.Start)).Children(func() {
					icon("alert").Style(style.Width(16), style.Height(16), themeStyle(func() style.Attr {
						return style.TextColor(danger.step(11))
					}))
					ui.Text(modelValue(func() string {
						return a.confirmWarning
					})).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), themeStyle(func() style.Attr {
						return style.TextColor(danger.step(11))
					}), style.Grow(1), style.MinWidth(0))
				})
			})
		ui.Row().Style(style.Justify(style.End), style.Gap(10), style.Margin(4, 0, 0, 0)).Children(func() {
			button("cancel", T("Cancel")).OnClick(modelAction(func() { a.confirmOpen = false }))
			act := func() {
				a.confirmOpen = false
				if a.confirmAction != nil {
					a.confirmAction()
				}
			}
			if a.confirmWarning != "" {
				dangerButton("confirm", cmp.Or(a.confirmLabel, T("Confirm"))).OnClick(modelAction(act))
			} else {
				primaryButton("confirm", modelValue(func() string {
					return cmp.Or(a.confirmLabel, T("Confirm"))
				})).OnClick(modelAction(act))
			}
		})
	})
}

// popupView shows a file over the window, when files open there.
func (a *App) popupView() {
	modelSection(func() any { return a.popup }, func() {
		if a.popup != nil && !a.popupOpen {
			// Escape or a click beside it closed it.
			a.closePopup()
		}
		if a.popup == nil {
			a.popupExit()
			return
		}
		a.popupLeaving = nil
		open := bindField(&a.popupOpen)
		m := currentModel()
		ui.Watch(open.Get, func(on, prev bool) {
			if prev && !on {
				a.closePopup()
				m.schedule()
			}
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			panel.Key(

				"file-popup")
			dialogLook(backdrop, panel, true)

			panel.Style(style.Width(1100)).Style(style.MaxWidth(style.Percent(92))).Style(style.Height(style.Percent(86))).Style(style.Padding(cardInset + 1))
			a.documentView(a.popup)
		})

	})
}

// MyGo 1.x retains editor paint state for the native dialog exit transition.
func (a *App) popupExit() { a.popupLeaving = nil }
