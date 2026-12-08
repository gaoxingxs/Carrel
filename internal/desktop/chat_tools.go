package desktop

import (
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carrel/internal/agents"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A turn's tool calls read as a run: one quiet line that says what the
// agent did ("Read 3 files, ran 2 commands"), which opens into a line per
// call, each opening into its input and output. A run of one call is that
// call's line. The words are the agent's work, not its tools' names.

// toolKind is what a call does, whatever the agent calls its tool.
type toolKind int

const (
	kindRead toolKind = iota
	kindSearch
	kindList
	kindCommand
	kindEdit
	kindWeb
	kindAgent
	kindPlan
	kindMCP
	kindOther
)

// toolKinds are the tools of Claude Code, Codex, Pi and CodeBuddy by what
// they do, in lower case.
var toolKinds = map[string]toolKind{
	"read": kindRead, "read_file": kindRead, "readfile": kindRead, "view": kindRead, "view_image": kindRead, "notebookread": kindRead,
	"grep": kindSearch, "glob": kindSearch, "search": kindSearch, "find": kindSearch, "codebase_search": kindSearch, "rg": kindSearch, "toolsearch": kindSearch,
	"ls": kindList, "list": kindList, "list_dir": kindList, "listdir": kindList, "list_files": kindList,
	"bash": kindCommand, "shell": kindCommand, "exec_command": kindCommand, "local_shell": kindCommand, "shell_command": kindCommand,
	"powershell": kindCommand, "write_stdin": kindCommand, "bashoutput": kindCommand, "killshell": kindCommand, "run_terminal_cmd": kindCommand,
	"edit": kindEdit, "multiedit": kindEdit, "write": kindEdit, "apply_patch": kindEdit, "notebookedit": kindEdit, "str_replace": kindEdit,
	"str_replace_editor": kindEdit, "str_replace_based_edit_tool": kindEdit, "create": kindEdit, "write_file": kindEdit, "edit_file": kindEdit, "replace": kindEdit,
	"webfetch": kindWeb, "websearch": kindWeb, "web_search": kindWeb, "web_fetch": kindWeb, "fetch": kindWeb,
	"task": kindAgent, "agent": kindAgent, "subagent": kindAgent, "spawn_agent": kindAgent,
	"todowrite": kindPlan, "update_plan": kindPlan, "todo": kindPlan, "todo_write": kindPlan,
}

func toolKindOf(name string) toolKind {
	if agents.NativeAgentTool(name) {
		return kindAgent
	}
	n := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(n, "mcp__") {
		return kindMCP
	}
	if k, ok := toolKinds[n]; ok {
		return k
	}
	return kindOther
}

func (k toolKind) icon() string {
	return [...]string{"eye", "search", "folder", "terminal", "edit", "globe", "bot", "todo", "plug", "wrench"}[k]
}

// count chooses the words for one or for n.
func count(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// clause says what n calls of a kind did, or do while live.
func (k toolKind) clause(n int, live bool) string {
	if live {
		switch k {
		case kindRead:
			return count(n, T("Reading a file"), Tf("Reading %d files", n))
		case kindSearch:
			return count(n, T("Searching"), Tf("Searching %d times", n))
		case kindList:
			return count(n, T("Listing a folder"), Tf("Listing %d folders", n))
		case kindCommand:
			return count(n, T("Running a command"), Tf("Running %d commands", n))
		case kindEdit:
			return count(n, T("Editing a file"), Tf("Editing %d files", n))
		case kindWeb:
			return count(n, T("Browsing the web"), Tf("Browsing the web %d times", n))
		case kindAgent:
			return count(n, T("Running an agent"), Tf("Running %d agents", n))
		case kindPlan:
			return T("Updating the plan")
		case kindMCP:
			return count(n, T("Using an integration"), Tf("Using %d integrations", n))
		}
		return count(n, T("Using a tool"), Tf("Using %d tools", n))
	}
	switch k {
	case kindRead:
		return count(n, T("Read a file"), Tf("Read %d files", n))
	case kindSearch:
		return count(n, T("Searched once"), Tf("Searched %d times", n))
	case kindList:
		return count(n, T("Listed a folder"), Tf("Listed %d folders", n))
	case kindCommand:
		return count(n, T("Ran a command"), Tf("Ran %d commands", n))
	case kindEdit:
		return count(n, T("Edited a file"), Tf("Edited %d files", n))
	case kindWeb:
		return count(n, T("Browsed the web"), Tf("Browsed the web %d times", n))
	case kindAgent:
		return count(n, T("Ran an agent"), Tf("Ran %d agents", n))
	case kindPlan:
		return count(n, T("Updated the plan"), Tf("Updated the plan %d times", n))
	case kindMCP:
		return count(n, T("Used an integration"), Tf("Used %d integrations", n))
	}
	return count(n, T("Used a tool"), Tf("Used %d tools", n))
}

// toolVerb is a call's line before its target: what it did.
func toolVerb(r agents.ChatRef) string {
	switch toolKindOf(r.Tool) {
	case kindRead:
		return T("Read")
	case kindSearch:
		return T("Searched")
	case kindList:
		return T("Listed")
	case kindCommand:
		return T("Ran")
	case kindEdit:
		return T("Edited")
	case kindWeb:
		if strings.Contains(strings.ToLower(r.Tool), "search") {
			return T("Searched the web")
		}
		return T("Fetched")
	case kindAgent:
		return T("Agent")
	case kindPlan:
		return T("Updated the plan")
	case kindMCP:
		server, tool := mcpName(r.Tool)
		return server + " · " + tool
	}
	if r.Tool == "" {
		return T("Tool output")
	}
	return r.Tool
}

// mcpName splits mcp__server__tool.
func mcpName(name string) (server, tool string) {
	rest := name[len("mcp__"):]
	if i := strings.Index(rest, "__"); i >= 0 {
		return rest[:i], rest[i+2:]
	}
	return rest, ""
}

// toolLabel is a call's line in words: what it did to what.
func toolLabel(r agents.ChatRef) string { return strings.TrimSpace(toolVerb(r) + " " + toolShown(r)) }

// toolShown is the target as a line shows it: a file by its name, the rest
// as written.
func toolShown(r agents.ChatRef) string {
	t := r.Target
	if t == "" {
		return ""
	}
	switch toolKindOf(r.Tool) {
	case kindRead, kindEdit, kindList:
		if plus := strings.LastIndex(t, " +"); plus > 0 {
			return filepath.Base(strings.TrimSpace(t[:plus])) + t[plus:]
		}
		return filepath.Base(t)
	}
	return t
}

// toolFile is the file a call reads or edits, which its line opens.
func toolFile(r agents.ChatRef) string {
	switch toolKindOf(r.Tool) {
	case kindRead, kindEdit:
		t := r.Target
		if plus := strings.LastIndex(t, " +"); plus > 0 {
			t = t[:plus]
		}
		if t != "" && !strings.ContainsAny(t, "\n*?") {
			return t
		}
	}
	return ""
}

// runSentence says what a run's calls did, kinds in the order they came.
func runSentence(refs []agents.ChatRef, live bool) string {
	var order []toolKind
	counts := map[toolKind]int{}
	for _, r := range refs {
		k := toolKindOf(r.Tool)
		if counts[k] == 0 {
			order = append(order, k)
		}
		counts[k]++
	}
	parts := make([]string, len(order))
	for i, k := range order {
		parts[i] = k.clause(counts[k], live)
		if i > 0 {
			parts[i] = lowerFirst(parts[i])
		}
	}
	return strings.Join(parts, ", ")
}

// lowerFirst lowers a clause that follows another; Chinese has no case.
func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r < utf8.RuneSelf && unicode.IsUpper(r) {
		return string(unicode.ToLower(r)) + s[n:]
	}
	return s
}

// answered: the call has its output, or is one.
func (v *chatView) answered(r agents.ChatRef) bool {
	_, ok := v.results[r.CallID]
	return ok || r.Kind == "result"
}

// chatRun is a row of tool calls, refs first to last of the transcript.
func (a *App) chatRun(v *chatView, row int, span chatSpan) {
	modelSection(func() bool { return v.open["run:"+v.refs[span.first].ID] }, func() {
		refs := v.refs[span.first : span.last+1]
		live := v.working && row == len(v.rows)-1
		if len(refs) == 1 {
			ui.Box().Key("hang").Style(style.Width(style.Fill), style.Margin(0, 0, 0, -8)).Children(func() { a.chatToolLine(v, refs[0], live) })
			return
		}
		failed, done := 0, 0
		for _, r := range refs {
			if v.answered(r) {
				done++
				if res, ok := v.results[r.CallID]; ok && res.Error || r.Kind == "result" && r.Error {
					failed++
				}
			}
		}
		live = live && done < len(refs)
		key := "run:" + refs[0].ID
		open := v.open[key]
		// Its marks hang in the margin, so that its words line up with the prose.
		ui.Column().Key("run").Style(style.Width(style.Fill), style.Margin(0, 0, 0, -8)).Children(func() {
			head := ui.ButtonBase().Key("run-toggle").Label(runSentence(refs, live)).Style(style.Width(style.Fill), style.MinHeight(28), style.Padding(4, 8), style.Gap(8), style.Radius(radiusControl))
			head.Group().Style(themeStyle(func() style.Attr {
				return style.Hover(style.Background(fillHover))
			}))
			if open {
				head.Style(themeStyle(func() style.Attr {
					return style.Background(fg.Alpha(.03))
				}))
			}
			head.Style(fade).Children(func() {
				if live {
					spinner(13)
				} else {
					icon(toolKindOf(refs[len(refs)-1].Tool).icon()).Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				}
				tone := faint
				if live {
					tone = muted
				}
				ui.Text(runSentence(refs, live)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.TextColor(tone), themeStyle(func() style.Attr {
					return style.GroupHover(style.TextColor(muted))
				}), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(style.Percent(70)))
				if failed > 0 {
					ui.Text(Tf("%d failed", failed)).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(red)
					}), style.NoShrink(true))
				} else if !live && done == len(refs) {
					icon("check").Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				}
				if !open {
					last := refs[len(refs)-1]
					ui.Text(toolLabel(last)).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				} else {
					ui.Box().Style(style.Grow(1))
				}
				ic := "chevron"
				if open {
					ic = "down"
				}
				icon(ic).Style(style.Width(12), style.Height(12), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}))
			}).OnClick(modelAction(func() { v.list.HoldPlace(); v.open[key] = !v.open[key] }))
			if open {
				rail := edge
				if live {
					rail = accent.Alpha(.45)
				}
				ui.Column().Key("run-calls").Style(style.Width(style.Fill), style.Padding(4, 0, 4, 14), style.BorderColor(rail), style.Margin(2, 0, 2, 14), style.BorderWidth(0, 0, 0, 1.5)).Children(func() {
					for i, r := range refs {
						a.chatToolLine(v, r, live && i == len(refs)-1)
					}
				})
			}
		})
	})
}

// chatToolLine is one call: what it did to what, opening into its input
// and its output.
func (a *App) chatToolLine(v *chatView, r agents.ChatRef, live bool) {
	result, hasResult := v.results[r.CallID]
	if r.Kind == "result" {
		result, hasResult = r, true
	}
	failed := hasResult && result.Error
	open := v.open[r.ID]
	file := toolFile(r)
	verb, shown := toolVerb(r), toolShown(r)
	ui.Column().Key("tool:" + r.ID).Style(style.Width(style.Fill)).Children(func() {
		line := ui.Row().Key("tool-line").Style(style.Width(style.Fill), style.MinHeight(28), style.Radius(radiusControl))
		line.Group().Style(themeStyle(func() style.Attr {
			return style.Hover(style.Background(fillHover))
		}))
		line.Style(fade).Children(func() {
			ui.ButtonBase().Key("tool-toggle").Label(toolLabel(r)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(28), style.Padding(4, 8), style.Gap(8)).Children(func() {
				switch {
				case live && !hasResult:
					spinner(13)
				case failed:
					icon("alert").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
						return style.TextColor(red)
					}))
				default:
					icon(toolKindOf(r.Tool).icon()).Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}))
				}
				tone, targetTone := faint, muted
				if open {
					tone, targetTone = muted, fg
				}
				ui.Text(verb).Style(themeStyle(func() style.Attr {
					return style.FontSize(textBody)
				}), style.TextColor(tone), themeStyle(func() style.Attr {
					return style.GroupHover(style.TextColor(muted))
				}), style.SingleLine(true), style.NoShrink(true))
				if shown != "" {
					t := ui.Text(shown).Style(themeStyle(func() style.Attr {
						return style.FontSize(textBody)
					}), style.TextColor(targetTone), themeStyle(func() style.Attr {
						return style.GroupHover(style.TextColor(fg))
					}), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
					if toolKindOf(r.Tool) == kindCommand || toolKindOf(r.Tool) == kindSearch {
						t.Style(style.Font(modelValue(a.monoFont))).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}))
					}
					if r.Target != shown {
						t.Tooltip(r.Target)
					}
				}
				ui.Box().Style(style.Grow(1))
			}).OnClick(modelAction(func() { v.list.HoldPlace(); v.open[r.ID] = !v.open[r.ID] }))
			if file != "" {
				iconButton("open-file", "file", T("Open file")).Style(style.Width(24), style.Height(24), style.Margin(0, 4, 0, 0), style.Opacity(0), style.GroupHover(style.Opacity(1)), style.Focused(style.Opacity(1))).OnClick(modelAction(func() { a.openChatFile(v, file) }))
			}
		})
		a.nativeChatCards(v, r.CallID)
		// The detail grows open under the line; the output stays folded
		// under its own line, read only once opened.
		p := foldProgress(func() bool { return v.open[r.ID] })
		revealPanel("tool-detail", p, func() {
			ui.Column().Key("tool-detail").Style(style.Width(style.Fill), style.Padding(2, 8, 10, 30), style.Gap(6)).Children(func() {
				if r.Kind == "result" {
					a.chatOutputBody(v, r)
					return
				}
				modelSection(func() messageText { text, ready := v.body(r); return messageText{text, ready} }, func() {
					text, ready := v.body(r)
					switch j := v.bodies[r.ID].json; {
					case a.chatSearchText(v, r, text, ready):
					case ready && a.chatToolDiff(v, r.ID, text):
					case ready && j != nil:
						a.jsonView(v, r.ID, j, toolKindOf(r.Tool) == kindCommand)
					default:
						a.chatCode(v, text, ready)
					}
				})
				if hasResult {
					a.chatToolOutput(v, r, result, failed)
				}
			})
		})
	})
}

// chatToolOutput is a call's output, folded under a line that says how it
// went and starts it.
func (a *App) chatToolOutput(v *chatView, call, result agents.ChatRef, failed bool) {
	key := "out:" + call.ID
	empty := strings.TrimSpace(result.Preview) == "" && !failed
	ui.Column().Key("output").Style(style.Width(style.Fill)).Children(func() {
		label := T("Output")
		if failed {
			label = T("Error")
		}
		head := ui.ButtonBase().Key("output-toggle").Label(label).Style(style.Width(style.Fill), style.MinHeight(26), style.Padding(3, 6), style.Gap(6), style.Radius(radiusControl)).Disabled(empty)
		if !empty {
			head.Style(themeStyle(func() style.Attr {
				return style.Hover(style.Background(fillHover))
			}))
		}
		p := foldProgress(func() bool { return v.open[key] })
		head.Style(fade).Children(func() {
			chev := icon("chevron").Style(style.Width(11), style.Height(11), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}))
			chev.Style(style.Rotate(func() float32 { return 90 * p.Get() }))
			tone := muted
			if failed {
				tone = red
			}
			ui.Text(label).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), style.FontWeight(500), style.TextColor(tone), themeStyle(func() style.Attr {
				return style.GroupHover(style.TextColor(muted))
			}), style.SingleLine(true), style.NoShrink(true))
			preview := result.Preview
			if empty {
				preview = T("No output")
			}
			ui.Text(preview).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(faint)
			}), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.Opacity(func() float32 { return 1 - p.Get() }))
		}).OnClick(modelAction(func() { v.list.HoldPlace(); v.open[key] = !v.open[key] }))
		revealPanel("output-body", p, func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(4, 0, 0, 0)).Children(func() { a.chatOutputBody(v, result) })
		})
	})
}

// chatOutputBody is an output: fields when it is JSON, text otherwise.
func (a *App) chatOutputBody(v *chatView, result agents.ChatRef) {
	modelSection(func() messageText { text, ready := v.body(result); return messageText{text, ready} }, func() {
		text, ready := v.body(result)
		if a.chatSearchText(v, result, text, ready) {
			return
		}
		if j := v.bodies[result.ID].json; ready && j != nil {
			a.jsonView(v, result.ID, j, false)
			return
		}
		a.chatCode(v, text, ready, result)
	})
}

// chatCode is a call's input or output: monospace on a block, its end
// behind Read full message when long.
func (a *App) chatCode(v *chatView, text string, ready bool, result ...agents.ChatRef) {
	if text == "" && !ready {
		ui.Text(T("Loading…")).Style(themeStyle(func() style.Attr {
			return style.FontSize(textBody)
		}), themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
		return
	}
	if text == "" {
		return
	}
	shown, long := chatExcerpt(text)
	if lines := strings.Count(shown, "\n"); lines > 40 {
		n := 0
		for i := 0; i < 40; i++ {
			n += strings.IndexByte(shown[n:], '\n') + 1
		}
		shown, long = shown[:n], true
	}
	ui.Box().Key("code").Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(radiusControl), themeStyle(func() style.Attr {
		return style.Background(fg.Alpha(.035))
	}), style.BorderWidth(1), themeStyle(func() style.Attr {
		return style.BorderColor(edge)
	})).Children(func() {
		ui.Text(strings.TrimRight(shown, "\n")).Key("text").Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}), style.Width(style.Fill)).Selectable()
	})
	if long {
		button("full-message", T("Read full message")).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		})).OnClick(modelAction(func() {
			if len(result) > 0 {
				a.openChatRefDetail(v, result[0], text)
			} else {
				a.openChatSource(v, text)
			}
		}))
	}
}

// openChatFile opens a file a call named, found from the conversation's
// folder, off the window's thread.
func (a *App) openChatFile(v *chatView, name string) {
	raw, frag, _ := strings.Cut(name, "#")
	if parsed, ok := linkName(raw); ok {
		raw = parsed
	}
	clean, line, col := splitPlace(raw)
	if line == 0 && frag != "" {
		line, col = parseFragmentPlace(frag)
	}
	bases := []string{v.cwd}
	if p := a.state.Project(a.state.ActiveProject); p != nil {
		bases = append(bases, p.Root)
		bases = append(bases, p.Extra...)
	}
	go func() {
		path := resolveLink(clean, bases, nil)
		if path == "" {
			a.post(func() { a.notify(Tf("Couldn't find %s", clean)) })
			return
		}
		t := targetOf(path, line, col)
		a.post(func() { a.openTarget(t) })
	}()
}

// chatWorking is the transcript's last line while the agent works: how
// long it has, counted each second.
func (a *App) chatWorking(v *chatView) {
	c := ui.Current()
	ui.Row().Key("working").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(2, 0, 12, 0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MaxWidth(820), style.MinWidth(0), style.Height(24), style.Padding(0, 8), style.Gap(8)).Children(func() {
			// A call at work turns already; then the line only counts.
			if last := v.rows[len(v.rows)-1]; chatCall(v.refs[last.last]) && !v.answered(v.refs[last.last]) {
				ui.Box().Style(style.Width(13), style.Height(13))
			} else {
				spinner(13)
			}
			now := ui.NewSignal(c.Now())
			repeatEvery(time.Second, func() { now.Set(c.Now()) })
			ui.Text(func() string {
				label := T("Working")
				if !v.workingSince.IsZero() {
					label += " · " + shortDuration(now.Get().Sub(v.workingSince).Round(time.Second))
				}
				return label
			}).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			})).ContentTransition(ui.ContentTransition{Numeric: true})

		})
	})
}

// shortDuration is 12s, 3m 05s or 1h 02m.
func shortDuration(d time.Duration) string {
	s := int(d / time.Second)
	switch {
	case s < 60:
		return Tf("%ds", s)
	case s < 3600:
		return Tf("%dm %02ds", s/60, s%60)
	}
	return Tf("%dh %02dm", s/3600, s/60%60)
}

// The tools' marks that the window had no use for before.
func init() {
	icons["globe"] = svg(`<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20M2 12h20"/>`)
	icons["bot"] = svg(`<path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2M20 14h2M15 13v2M9 13v2"/>`)
	icons["plug"] = svg(`<path d="M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>`)
	icons["braces"] = svg(`<path d="M8 3H7a2 2 0 0 0-2 2v5a2 2 0 0 1-2 2 2 2 0 0 1 2 2v5c0 1.1.9 2 2 2h1M16 21h1a2 2 0 0 0 2-2v-5c0-1.1.9-2 2-2a2 2 0 0 1-2-2V5a2 2 0 0 0-2-2h-1"/>`)
	icons["brain"] = svg(`<path d="M12 5a3 3 0 1 0-5.997.125 4 4 0 0 0-2.526 5.77 4 4 0 0 0 .556 6.588A4 4 0 1 0 12 18Z"/><path d="M12 5a3 3 0 1 1 5.997.125 4 4 0 0 1 2.526 5.77 4 4 0 0 1-.556 6.588A4 4 0 1 1 12 18Z"/><path d="M15 13a4.5 4.5 0 0 1-3-4 4.5 4.5 0 0 1-3 4M17.6 6.5a3 3 0 0 0 .4-1.5M6 5a3 3 0 0 0 .4 1.5"/>`)
	icons["wrench"] = svg(`<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/>`)
}
