package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func modal(c *ui.Context, key string, open *bool, width float32, fn func()) {
	ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(width).MaxWidthPercent(90).Padding(24).Gap(14)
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
	modal(c, "project-dialog", &a.projectForm.Open, 590, func() {
		f := &a.projectForm
		title := "添加项目"
		if f.ID != "" {
			title = "编辑项目"
		}
		dialogTitle(c, title)
		field(c, "项目名称", func() {
			ui.TextInput(c.Key("project-name"), &f.Name).Label("项目名称").Placeholder("默认使用文件夹名称").Height(34).AutoFocus()
		})
		field(c, "主目录", func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("project-root"), &f.Root).Label("主目录").Placeholder("选择项目的工作目录").Height(34).Grow(1)
				button(c, "choose-main", "选择…").OnClick(func() { a.pickDirectory(false) })
			})
		})
		field(c, "附加目录", func() {
			ui.TextArea(c.Key("extra-roots"), &f.Extra).Label("附加目录").Placeholder("每行一个目录，可添加父目录或其他项目").Height(96).FontSize(12)
			button(c, "choose-extra", "添加目录…").OnClick(func() { a.pickDirectory(true) })
		})
		if f.Error != "" {
			ui.Text(c, f.Error).TextColor(red).FontSize(12)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", "取消").Disabled(f.Saving).OnClick(func() { f.Open = false })
			label := "保存项目"
			if f.Saving {
				label = "保存中…"
			}
			ui.PrimaryButton(c.Key("save-project"), label).Height(32).Disabled(f.Saving).OnClick(a.saveProject)
		})
	})
	modal(c, "session-dialog", &a.sessionForm.Open, 550, func() {
		f := &a.sessionForm
		dialogTitle(c, "新建会话")
		field(c, "Agent", func() {
			ui.Row(c).Gap(10).Children(func() {
				ui.Select(c.Key("agent-select"), &f.Agent, agentNames).Label("Agent 类型").Height(34).Grow(1)
				if found, known := a.agentsFound[f.Agent]; known && !found {
					ui.Text(c, "未安装").FontSize(12).TextColor(yellow)
				}
			})
		})
		field(c, "会话名称", func() {
			ui.TextInput(c.Key("session-name"), &f.Name).Label("会话名称").Placeholder("例如：重构登录流程").Height(34).AutoFocus()
		})
		if f.Agent == "自定义" {
			field(c, "可执行文件", func() {
				ui.TextInput(c.Key("program"), &f.Program).Label("可执行文件").Placeholder("程序名称或完整路径").Height(34)
			})
		}
		if f.Agent != "Shell" {
			field(c, "启动参数（每行一个）", func() {
				ui.TextArea(c.Key("args"), &f.Args).Label("启动参数").Placeholder("可选，例如 CLI 的 resume 子命令或模型参数").Height(70)
			})
		}
		if f.Error != "" {
			ui.Text(c, f.Error).FontSize(12).TextColor(red)
		}
		ui.Row(c).Gap(10).Justify(ui.End).Margin(8, 0, 0, 0).Children(func() {
			button(c, "cancel", "取消").OnClick(func() { f.Open = false })
			ui.PrimaryButton(c.Key("start-session"), "启动会话").Height(32).OnClick(a.createSession)
		})
	})
	modal(c, "rename-dialog", &a.renameOpen, 430, func() {
		dialogTitle(c, "重命名会话")
		ui.TextInput(c.Key("rename-input"), &a.renameText).Label("新名称").Height(34).AutoFocus()
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "cancel", "取消").OnClick(func() { a.renameOpen = false })
			ui.PrimaryButton(c.Key("rename-save"), "保存名称").Disabled(strings.TrimSpace(a.renameText) == "").OnClick(func() {
				if s := a.state.Session(a.renameID); s != nil {
					s.Name = strings.TrimSpace(a.renameText)
					s.CustomName = true
					a.save()
				}
				a.renameOpen = false
			})
		})
	})
	a.settingsDialog(c)
	a.paletteView(c)
	modal(c, "confirm-dialog", &a.confirmOpen, 450, func() {
		ui.Text(c, a.confirmText).FontSize(14).FontWeight(600).Margin(0, 0, 8, 0)
		ui.Row(c).Justify(ui.End).Gap(10).Children(func() {
			button(c, "cancel", "取消").OnClick(func() { a.confirmOpen = false })
			ui.PrimaryButton(c.Key("confirm"), "确认").OnClick(func() {
				a.confirmOpen = false
				if a.confirmAction != nil {
					a.confirmAction()
				}
			})
		})
	})
}
