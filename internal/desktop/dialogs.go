package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func modal(c *ui.Context, key string, open *bool, width float32, fn func()) {
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(width).MaxWidthPercent(90).MaxHeightPercent(90).Padding(24).Gap(14)
		fn()
	})
}

// dialogLook dims the window and raises the panel over it as it opens.
func dialogLook(c *ui.Context, backdrop, panel ui.Element) {
	scrim := ui.RGBA(0, 0, 0, .55)
	if !dark {
		scrim = ui.RGBA(20, 20, 30, .22)
	}
	appear(c, backdrop.Background(scrim), ui.Pose{Fade: 1})
	panel.Radius(12).Background(bgCenter).Border(1, border).Shadow(0, 24, 64, 0, ui.RGBA(0, 0, 0, .38))
	appear(c, panel, ui.Pose{Y: 8, Scale: .97, Fade: 1})
}

func dialogTitle(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(17).FontWeight(700).Margin(0, 0, 4, 0)
}

func field(c *ui.Context, label string, fn func()) {
	ui.Column(c).Gap(6).Children(func() { ui.Text(c, label).FontSize(12).TextColor(muted); fn() })
}
func (a *App) dialogs(c *ui.Context) {
	a.taskDialogs(c)
	modal(c, "project-dialog", &a.projectForm.Open, 590, func() {
		f := &a.projectForm
		title := T("Add project")
		if f.ID != "" {
			title = T("Edit project")
		}
		dialogTitle(c, title)
		field(c, T("Project name"), func() {
			ui.TextInput(c.Key("project-name"), &f.Name).Label(T("Project name")).Placeholder(T("The folder's name if empty")).Height(34).AutoFocus()
		})
		field(c, T("Main folder"), func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("project-root"), &f.Root).Label(T("Main folder")).Placeholder(T("The folder the project works in")).Height(34).Grow(1)
				button(c, "choose-main", T("Choose…")).OnClick(func() { a.pickDirectory(false) })
			})
		})
		field(c, T("Extra folders"), func() {
			ui.TextArea(c.Key("extra-roots"), &f.Extra).Label(T("Extra folders")).Placeholder(T("One per line: a parent folder, or another project's")).Height(96).FontSize(12)
			button(c, "choose-extra", T("Add folders…")).OnClick(func() { a.pickDirectory(true) })
		})
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(12)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).Disabled(f.Saving).OnClick(func() { f.Open = false })
			label := T("Save project")
			if f.Saving {
				label = T("Saving…")
			}
			ui.PrimaryButton(c.Key("save-project"), label).Height(32).Disabled(f.Saving).OnClick(a.saveProject)
		})
	})
	modal(c, "session-dialog", &a.sessionForm.Open, 550, func() {
		f := &a.sessionForm
		dialogTitle(c, T("New session"))
		field(c, "Agent", func() {
			ui.Row(c).Gap(10).Children(func() {
				ui.Select(c.Key("agent-select"), &f.Agent, agentLabels()).Label(T("Agent type")).Height(34).Grow(1)
				if found, known := a.agentsFound[agentID(f.Agent)]; known && !found {
					ui.Text(c, T("Not installed")).FontSize(12).TextColor(yellow)
				}
			})
		})
		field(c, T("Session name"), func() {
			ui.TextInput(c.Key("session-name"), &f.Name).Label(T("Session name")).Placeholder(T("e.g. Refactor the sign-in flow")).Height(34).AutoFocus()
		})
		if agentID(f.Agent) == agentCustom {
			field(c, T("Program"), func() {
				ui.TextInput(c.Key("program"), &f.Program).Label(T("Program")).Placeholder(T("A program's name or full path")).Height(34)
			})
		}
		if f.Agent != "Shell" {
			field(c, T("Arguments, one per line"), func() {
				ui.TextArea(c.Key("args"), &f.Args).Label(T("Arguments")).Placeholder(T("Optional: a CLI's resume command, a model option")).Height(70)
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(12).TextColor(red)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { f.Open = false })
			ui.PrimaryButton(c.Key("start-session"), T("Start session")).Height(32).OnClick(a.createSession)
		})
	})
	modal(c, "rename-dialog", &a.renameOpen, 430, func() {
		dialogTitle(c, T("Rename session"))
		ui.TextInput(c.Key("rename-input"), &a.renameText).Label(T("New name")).Height(34).AutoFocus()
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { a.renameOpen = false })
			ui.PrimaryButton(c.Key("rename-save"), T("Save name")).Disabled(strings.TrimSpace(a.renameText) == "").OnClick(func() {
				if s := a.state.Session(a.renameID); s != nil {
					s.Name = strings.TrimSpace(a.renameText)
					s.CustomName = true
					a.save()
				}
				a.renameOpen = false
			})
		})
	})
	a.popupView(c)
	a.fileDialog(c)
	a.settingsDialog(c)
	a.dataDirectoryDialog(c)
	a.worktreeDialog(c)
	a.toolDialog(c)
	a.paletteView(c)
	modal(c, "confirm-dialog", &a.confirmOpen, 450, func() {
		ui.Text(c, a.confirmText).FontSize(14).FontWeight(600).Margin(0, 0, 8, 0)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "cancel", T("Cancel")).OnClick(func() { a.confirmOpen = false })
			ui.PrimaryButton(c.Key("confirm"), T("Confirm")).OnClick(func() {
				a.confirmOpen = false
				if a.confirmAction != nil {
					a.confirmAction()
				}
			})
		})
	})
}

// popupView shows a file over the window, when files open there.
func (a *App) popupView(c *ui.Context) {
	if a.popup == nil {
		return
	}
	if !a.popupOpen {
		// Escape or a click beside it closed it.
		a.closePopup()
		if a.popup == nil {
			return
		}
	}
	ui.DialogBase(c.Key("file-popup"), &a.popupOpen, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(1100).MaxWidthPercent(92).HeightPercent(86).Padding(cardInset + 1)
		a.documentView(c, a.popup)
	})
}
