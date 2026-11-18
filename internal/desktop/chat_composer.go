package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (a *App) pasteChat(id string, v *chatView, d transfer.Data) bool {
	if text, err := d.Read(transfer.Text); err == nil && len(text) > 0 {
		return false
	}
	if v.sending {
		return true
	}
	if files, err := d.Files(); err == nil && len(files) > 0 {
		v.attachFiles(files)
		return true
	}
	data, err := d.Read(transfer.PNG)
	if err != nil || len(data) == 0 {
		return false
	}
	v.pasting++
	go func() {
		path, err := savePaste(pasteDir(), data, time.Now())
		a.post(func() {
			// chatFor carries the count over when it rebuilds the view.
			cur := a.chats[id]
			if cur == nil {
				return
			}
			cur.pasting--
			if err != nil {
				cur.inputErr = Tf("Couldn't paste the image: %s", err.Error())
				return
			}
			cur.attachFiles([]string{path})
		})
	}()
	return true
}

func (v *chatView) attachFiles(paths []string) {
	for _, path := range paths {
		if !slices.Contains(v.attachments, path) {
			v.attachments = append(v.attachments, path)
		}
	}
}

func (a *App) pickChatFiles(id string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: T("Attach files"), Multiple: true})
		if err == nil {
			a.post(func() {
				if v := a.chats[id]; v != nil && !v.sending {
					v.attachFiles(paths)
				}
			})
		}
	}()
}

func (v *chatView) contextLabel() (string, string) {
	s := v.status
	if !s.HasUsage {
		return "—", T("Context usage is not reported by this CLI")
	}
	if s.Capacity <= 0 {
		return tokenNumber(s.Used), Tf("Context: %s tokens · capacity not reported", tokenNumber(s.Used))
	}
	return fmt.Sprintf("%.0f%%", float64(s.Used)*100/float64(s.Capacity)), Tf("Context: %s / %s tokens", tokenNumber(s.Used), tokenNumber(s.Capacity))
}

func (a *App) chatLocation(id string, v *chatView) (name, branch, path string) {
	s := a.chatSource(id)
	if s == nil {
		return
	}
	p := a.state.Project(s.ProjectID)
	if p == nil {
		return
	}
	name, path, branch = p.Name, v.cwd, a.mainBranches[p.ID]
	if w := a.state.Worktree(p.ID, a.state.WorktreeFor(p.ID, v.cwd)); w != nil {
		branch = w.Branch
	}
	return
}

func (a *App) chatComposer(c *ui.Context, id string, v *chatView, focus bool) {
	svc := c.Services()
	ui.Row(c.Key("chat-composer-wrap")).FillWidth().Justify(ui.Center).Padding(8, 20, 10, 20).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(820).MinWidth(0).Gap(6).Children(func() {
			if v.inputErr != "" {
				ui.Text(c, v.inputErr).FontSize(textSmall).TextColor(yellow).FillWidth()
			}
			ui.Column(c.Key("chat-composer")).FillWidth().Padding(10).Gap(8).Radius(radiusSurface).Background(bgSide).Border(1, border).Children(func() {
				input := ui.TextArea(c.Key("chat-input"), &v.draft).Label(T("Message")).Placeholder(Tf("Message %s…", v.agent)).FillWidth().MinWidth(0).
					Lines(2, 6).MinHeight(60).FontSize(textLabel).ReadOnly(v.sending).Background(ui.Transparent).Border(0, ui.Transparent).
					OnPaste(func(text string) bool {
						if text != "" {
							return false
						}
						return a.pasteChat(id, v, svc.ReadClipboardData())
					}).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key != ui.KeyEnter || k.Mods != 0 {
							return false
						}
						v.draft = k.Text()
						a.sendChat(id, v, v.draft)
						return true
					})
				if focus {
					input.AutoFocus()
				}
				for _, path := range v.attachments {
					ui.Row(c.Key(path)).FillWidth().Height(28).Gap(6).Children(func() {
						icon(c, "file").Size(14, 14).TextColor(muted)
						ui.Text(c, filepath.Base(path)).FontSize(textSmall).TextColor(muted).SingleLine().Grow(1).MinWidth(0).Tooltip(path)
						iconButton(c, "remove-attachment", "close", Tf("Remove attachment %s", filepath.Base(path))).Size(22, 22).Disabled(v.sending).OnClick(func() { v.attachments = slices.DeleteFunc(v.attachments, func(p string) bool { return p == path }) })
					})
				}
				ui.Row(c.Key("chat-composer-tools")).FillWidth().Height(30).Gap(8).Children(func() {
					iconButton(c, "attach-files", "plus", T("Attach files")).Size(28, 28).Disabled(v.sending || v.pasting > 0).OnClick(func() { a.pickChatFiles(id) })
					model := v.status.Model
					if model == "" {
						model = v.agent
					}
					effort := v.status.Effort
					if effort == "" {
						effort = "—"
					}
					label := model + " · " + Tf("Thinking: %s", effort)
					ui.Row(c.Key("chat-model")).Grow(1).MinWidth(0).Height(25).Gap(6).Children(func() {
						agentIcon(c, v.agent, 15)
						ui.Text(c, label).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Grow(1).Tooltip(strings.TrimSpace(label + " · " + v.status.Provider))
					})
					usage, tip := v.contextLabel()
					ui.Text(c, usage).Label(T("Context usage")).FontSize(textSmall).TextColor(muted).Tooltip(tip).Shrink(0)
					can := a.canChatSend(id, v)
					iconButton(c, "chat-send", "arrow", T("Send message")).Size(30, 30).Radius(15).Background(accent).TextColor(onAccent).
						Disabled(!can || strings.TrimSpace(v.draft) == "" && len(v.attachments) == 0).Tooltip(T("Enter to send · Shift+Enter for a new line")).OnClick(func() { a.sendChat(id, v, v.draft) })
					if !can && !v.sending && v.question == nil {
						iconButton(c, "chat-input-terminal", "terminal", T("Open terminal")).Size(28, 28).OnClick(func() { v.terminal, v.inputPending = true, false })
					}
				})
			})
			name, branch, path := a.chatLocation(id, v)
			ui.Row(c.Key("chat-location")).FillWidth().Height(20).Gap(8).PaddingX(4).Children(func() {
				icon(c, "folder").Size(12, 12).TextColor(faint)
				ui.Text(c, name).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Shrink(1).Tooltip(path)
				if branch != "" {
					icon(c, "branch").Size(12, 12).TextColor(faint)
					ui.Text(c, branch).FontSize(textSmall).TextColor(muted).SingleLine().MinWidth(0).Shrink(1).Tooltip(branch)
				}
			})
		})
	})
}
