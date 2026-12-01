package desktop

import (
	"context"
	"path/filepath"

	"carrel/internal/agents"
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

func (a *App) nativeChatEntry(c *ui.Context, v *chatView) {
	if len(v.native) == 0 {
		return
	}
	ui.Row(c.Key("native-agents-entry")).FillWidth().Padding(4, 20).Children(func() {
		button(c, "native-agents", Tf("Subagents (%d)", len(v.native))).Height(heightSmall).OnClick(func() { v.nativeOpen = true })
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

func (a *App) nativeChatDialog(c *ui.Context, id string, v *chatView) {
	if !v.nativeOpen {
		v.closeNativeChat()
		return
	}
	ui.DialogBase(c.Key(struct {
		kind string
		view *chatView
	}{"native-subagents", v}), &v.nativeOpen, func(backdrop, panel ui.Element) {
		dialogLook(c, backdrop, panel)
		panel.Width(1040).MaxWidthPercent(94).Height(700).MaxHeightPercent(90).Clip()
		ui.Row(c).FillWidth().Height(42).PaddingX(16).Children(func() {
			ui.Text(c, Tf("Subagents (%d)", len(v.native))).FontSize(textTitle).Grow(1)
			iconButton(c, "close-native-agents", "close", T("Close subagents")).OnClick(func() { v.closeNativeChat() })
		})
		ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.List(c.Key("native-list"), &v.nativeList, len(v.native), func(i int) {
				child := v.native[i]
				selected := v.childView != nil && v.childView.child.Key() == child.Key()
				b := ui.ButtonBase(c.Key(child.Key())).Label(Tf("View subagent %s", nativeLabel(child))).FillWidth().Padding(10).Radius(radiusControl)
				if selected {
					b.Background(fillHover)
				}
				b.Children(func() {
					ui.Column(c).FillWidth().Gap(5).Children(func() {
						ui.Text(c, nativeLabel(child)).FontSize(textBody).SingleLine().FillWidth()
						ui.Row(c).Gap(6).Children(func() {
							if child.State == "running" {
								spinner(c, 12)
							}
							ui.Text(c, nativeStateLabel(child.State)).FontSize(textSmall).TextColor(muted)
						})
					})
				}).OnClick(func() { a.openNativeChat(id, v, child) })
			}).Width(245).FillHeight().MinHeight(0).Padding(8)
			ui.Column(c.Key("native-body")).Grow(1).FillHeight().MinWidth(0).Children(func() {
				child := v.childView
				if child == nil {
					ui.Box(c).Fill().Center().Children(func() { ui.Text(c, T("Choose a subagent")).TextColor(muted) })
					return
				}
				info := *child.child
				for _, candidate := range v.native {
					if candidate.Key() == info.Key() {
						info = candidate
						break
					}
				}
				ui.Row(c).FillWidth().Padding(12, 16).Children(func() {
					ui.Text(c, nativeLabel(info)).FontSize(textTitle).Grow(1).SingleLine()
					ui.Text(c, T("Read only")).FontSize(textSmall).TextColor(faint)
				})
				if len(child.rows) == 0 && info.Task != "" {
					ui.Text(c, info.Task).FillWidth().PaddingX(16).FontSize(textSmall).TextColor(muted)
				}
				if child.err != "" {
					ui.Text(c, child.err).FillWidth().Padding(8, 16).FontSize(textSmall).TextColor(muted)
				}
				a.nativeChatEntry(c, child)
				if len(child.rows) == 0 || child.loading && !child.listShown {
					label := T("The agent has not saved a child conversation yet")
					if child.loading {
						label = T("Loading conversation…")
					}
					ui.Box(c).Grow(1).FillWidth().Center().Children(func() { ui.Text(c, label).FontSize(textBody).TextColor(muted) })
				} else {
					if child.md.Theme == nil {
						child.md.Theme = &markdown.Theme{FontSize: textTitle, LineHeight: 1.55}
					}
					child.md.Theme.CodeFont = a.monoFont()
					child.listShown = true
					ui.List(c.Key("native-messages"), &child.list, len(child.rows), func(i int) { a.chatRow(c, child, i) }).Grow(1).FillWidth().MinHeight(0).Padding(16)
				}
				a.chatDetail(c, child)
				a.nativeChatDialog(c, id, child)
			})
		})
	})
	if !v.nativeOpen {
		v.closeNativeChat()
	}
}

func (a *App) nativeChatCards(c *ui.Context, v *chatView, callID string) {
	if callID == "" {
		return
	}
	for _, child := range v.nativeByCall[callID] {
		ui.ButtonBase(c.Key("native-card:"+child.Key())).Label(Tf("View subagent %s", nativeLabel(child))).FillWidth().MinHeight(34).Padding(6, 12).Gap(8).Radius(radiusControl).Border(1, border).Children(func() {
			icon(c, "bot").Size(14, 14).TextColor(muted)
			ui.Text(c, nativeLabel(child)).FontSize(textBody).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, nativeStateLabel(child.State)).FontSize(textSmall).TextColor(muted)
			icon(c, "chevron").Size(12, 12).TextColor(faint)
		}).OnClick(func() { v.nativeOpen = true; a.openNativeChat(v.owner, v, child) })
	}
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
