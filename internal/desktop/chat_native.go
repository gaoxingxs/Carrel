package desktop

import (
	"context"
	"path/filepath"

	"carrel/internal/agents"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (v *chatView) closeNativeChat() {
	v.nativeOpen = false
	if child := v.childView; child != nil {
		child.closeNativeChat()
		if child.cancel != nil {
			child.cancel()
		}
		v.childView = nil
	}
}

func (a *App) nativeChatCurrent(id string, want *chatView) bool {
	for v, depth := a.chats[id], 0; v != nil && depth < 32; v, depth = v.childView, depth+1 {
		if v == want {
			return true
		}
	}
	return false
}

func nativeStateLabel(state string) string {
	switch state {
	case "running":
		return T("Running")
	case "completed":
		return T("Completed")
	case "failed":
		return T("Failed")
	case "stopped":
		return T("Stopped")
	default:
		return T("Status unknown")
	}
}

func nativeLabel(child agents.Subagent) string {
	if name := child.Label(); name != "" {
		return name
	}
	return T("Subagent")
}

func (a *App) nativeChatEntry(v *chatView) {
	modelShow(func() bool { return len(v.native) > 0 }, func() {
		ui.Row().Key("native-agents-entry").Style(s.Width(s.Fill), s.Padding(4, 20)).Children(func() {
			button("native-agents", modelValue(func() string { return Tf("Subagents (%d)", len(v.native)) })).Style(s.Height(heightSmall)).OnClick(modelAction(func() { v.nativeOpen = true }))
		})
	})
}

func (a *App) openNativeChat(id string, parent *chatView, child agents.Subagent) {
	for ancestor, depth := a.chats[id], 0; ancestor != nil; ancestor, depth = ancestor.childView, depth+1 {
		if depth >= 16 || ancestor.child != nil && ancestor.child.Key() == child.Key() {
			return
		}
		if ancestor == parent {
			break
		}
	}
	if old := parent.childView; old != nil {
		if old.child != nil && *old.child == child {
			return
		}
		old.closeNativeChat()
		if old.cancel != nil {
			old.cancel()
		}
	}
	root := parent.rootPath
	if root == "" {
		root = parent.path
	}
	v := &chatView{agent: parent.agent, cwd: parent.cwd, session: child.Key(), rootPath: root, child: &child,
		active: true, loading: true, ids: map[string]int{}, results: map[string]agents.ChatRef{}, calls: map[string]bool{},
		open: map[string]bool{}, bodies: map[string]chatBody{}, pending: map[string]bool{}, reads: make(chan chatRead, 64), activity: make(chan bool, 1)}
	if child.Embedded {
		v.path = child.Path
	}
	v.list.Key, v.list.FollowEnd = v.rowKey, true
	v.owner = id
	v.md.OnLink = func(url string) {
		a.followLink(&document{Path: filepath.Join(v.cwd, "conversation.md"), md: &v.md}, url)
	}
	v.md.LoadImage = markdown.FileImages(v.cwd)
	ctx, cancel := context.WithCancel(a.ctx)
	v.cancel = cancel
	parent.childView = v
	v.activity <- true
	go a.readChat(ctx, id, v, []string{v.cwd})
}

func (a *App) nativeChatDialog(id string, v *chatView) {
	opened := bindField(&v.nativeOpen)
	ui.Watch(opened.Get, func(open, old bool) {
		if old && !open {
			v.closeNativeChat()
		}
	})
	ui.OnCleanup(v.closeNativeChat)
	ui.DialogBase(opened, func(backdrop, panel ui.Element) {
		panel.Key(struct {
			kind string
			view *chatView
		}{"native-subagents", v})
		dialogLook(backdrop, panel)
		panel.Style(s.Width(1040), s.MaxWidth(s.Percent(94)), s.Height(700), s.MaxHeight(s.Percent(90)), s.Overflow(s.Clip))
		ui.Row().Style(s.Width(s.Fill), s.Height(42), s.Padding(0, 16)).Children(func() {
			ui.Text(modelValue(func() string { return Tf("Subagents (%d)", len(v.native)) })).Style(themeStyle(func() s.Attr { return s.FontSize(textTitle) }), s.Grow(1))
			iconButton("close-native-agents", "close", T("Close subagents")).OnClick(modelAction(v.closeNativeChat))
		})
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			model := currentModel()
			ui.List(func() []agents.Subagent { model.version.Get(); return v.native }, func(child agents.Subagent) string { return child.Key() }, func(child agents.Subagent, _ ui.ListRow) {
				ui.ButtonBase().Key(child.Key()).Label(Tf("View subagent %s", nativeLabel(child))).Style(s.Width(s.Fill), s.Padding(10), s.Radius(radiusControl), themeStyle(func() s.Attr { return s.Hover(s.Background(fillHover)) }), s.Background(modelValue(func() s.Color {
					if v.childView != nil && v.childView.child.Key() == child.Key() {
						return fillHover
					}
					return s.Transparent
				}))).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
						ui.Text(nativeLabel(child)).Style(themeStyle(func() s.Attr { return s.FontSize(textBody) }), s.SingleLine(true), s.Width(s.Fill))
						ui.Row().Style(s.Gap(6)).Children(func() {
							if child.State == "running" {
								spinner(12)
							}
							ui.Text(nativeStateLabel(child.State)).Style(themeStyle(func() s.Attr { return s.Of(s.FontSize(textSmall), s.TextColor(muted)) }))
						})
					})
				}).OnClick(modelAction(func() { a.openNativeChat(id, v, child) }))
			}).Key("native-list").Style(s.Width(245), s.Height(s.Fill), s.MinHeight(0), s.Padding(8))
			ui.Column().Key("native-body").Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
				modelDynamic(func() *chatView { return v.childView }, func(child *chatView) {
					if child == nil {
						ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Text(T("Choose a subagent")).Style(themeStyle(func() s.Attr { return s.TextColor(muted) })) })
						return
					}
					info := modelValue(func() agents.Subagent {
						for _, candidate := range v.native {
							if candidate.Key() == child.child.Key() {
								return candidate
							}
						}
						return *child.child
					})
					ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16)).Children(func() {
						ui.Text(func() string { return nativeLabel(info.Get()) }).Style(themeStyle(func() s.Attr { return s.FontSize(textTitle) }), s.Grow(1), s.SingleLine(true))
						ui.Text(T("Read only")).Style(themeStyle(func() s.Attr { return s.Of(s.FontSize(textSmall), s.TextColor(faint)) }))
					})
					modelShow(func() bool { return len(child.rows) == 0 && info.Get().Task != "" }, func() {
						ui.Text(func() string { return info.Get().Task }).Style(s.Width(s.Fill), s.Padding(0, 16), themeStyle(func() s.Attr { return s.Of(s.FontSize(textSmall), s.TextColor(muted)) }))
					})
					modelShow(func() bool { return child.err != "" }, func() {
						ui.Text(modelValue(func() string { return child.err })).Style(s.Width(s.Fill), s.Padding(8, 16), themeStyle(func() s.Attr { return s.Of(s.FontSize(textSmall), s.TextColor(muted)) }))
					})
					a.nativeChatEntry(child)
					modelShow(func() bool { return len(child.rows) == 0 || child.loading && !child.listShown }, func() {
						ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(modelValue(func() string {
								if child.loading {
									return T("Loading conversation…")
								}
								return T("The agent has not saved a child conversation yet")
							})).Style(themeStyle(func() s.Attr { return s.Of(s.FontSize(textBody), s.TextColor(muted)) }))
						})
					}, func() {
						child.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55, CodeFont: a.monoFont()}
						child.listShown = true
						indexedList(&child.list, func() int { return len(child.rows) }, func(i int) { a.chatRow(child, i) }).Key("native-messages").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(16))
					})
					a.chatDetail(child)
					a.nativeChatDialog(id, child)
				})
			})
		})
	})
}

func (a *App) nativeChatCards(v *chatView, callID string) {
	if callID == "" {
		return
	}
	modelItems(func() []agents.Subagent { return v.nativeByCall[callID] }, func(child agents.Subagent) string { return child.Key() }, func(child agents.Subagent) {
		ui.ButtonBase().Key("native-card:"+child.Key()).Label(Tf("View subagent %s", nativeLabel(child))).Style(s.Width(s.Fill), s.MinHeight(34), s.Padding(6, 12), s.Gap(8), s.Radius(radiusControl), s.BorderWidth(1), themeStyle(func() s.Attr { return s.BorderColor(border) })).Children(func() {
			icon("bot").Style(s.Width(14), s.Height(14), themeStyle(func() s.Attr { return s.TextColor(muted) }))
			ui.Text(nativeLabel(child)).Style(themeStyle(func() s.Attr { return s.FontSize(textBody) }), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			ui.Text(nativeStateLabel(child.State)).Style(themeStyle(func() s.Attr { return s.Of(s.FontSize(textSmall), s.TextColor(muted)) }))
			icon("chevron").Style(s.Width(12), s.Height(12), themeStyle(func() s.Attr { return s.TextColor(faint) }))
		}).OnClick(modelAction(func() { v.nativeOpen = true; a.openNativeChat(v.owner, v, child) }))
	})
}

func (v *chatView) setNativeChildren(children []agents.Subagent) {
	v.native = children
	v.nativeByCall = make(map[string][]agents.Subagent)
	for _, child := range children {
		if child.CallID != "" {
			v.nativeByCall[child.CallID] = append(v.nativeByCall[child.CallID], child)
		}
	}
	if v.nativeList.Key == nil {
		v.nativeList.Key = func(i int) any { return v.native[i].Key() }
	}
}
