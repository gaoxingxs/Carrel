package desktop

import (
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"carrel/internal/agents"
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
func (a *App) chatRun(c *ui.Context, v *chatView, row int, span chatSpan) {
	refs := v.refs[span.first : span.last+1]
	live := v.working && row == len(v.rows)-1
	if len(refs) == 1 {
		ui.Box(c.Key("hang")).FillWidth().Margin(0, 0, 0, -8).Children(func() { a.chatToolLine(c, v, refs[0], live) })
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
	ui.Column(c.Key("run")).FillWidth().Margin(0, 0, 0, -8).Children(func() {
		head := ui.ButtonBase(c.Key("run-toggle")).Label(runSentence(refs, live)).FillWidth().MinHeight(28).Padding(4, 8).Gap(8).Radius(radiusControl)
		if head.Hovered() {
			head.Background(fillHover)
		} else if open {
			head.Background(fg.Alpha(.03))
		}
		head.Transition(fade).Children(func() {
			if live {
				spinner(c, 13)
			} else {
				icon(c, toolKindOf(refs[len(refs)-1].Tool).icon()).Size(14, 14).TextColor(faint)
			}
			tone := faint
			if live || head.Hovered() {
				tone = muted
			}
			ui.Text(c, runSentence(refs, live)).FontSize(textBody).TextColor(tone).SingleLine().Shrink(0).MaxWidthPercent(70)
			if failed > 0 {
				ui.Text(c, Tf("%d failed", failed)).FontSize(textSmall).TextColor(red).Shrink(0)
			} else if !live && done == len(refs) {
				icon(c, "check").Size(12, 12).TextColor(faint)
			}
			if !open {
				last := refs[len(refs)-1]
				ui.Text(c, toolLabel(last)).FontSize(textSmall).TextColor(faint).SingleLine().Grow(1).MinWidth(0)
			} else {
				ui.Box(c).Grow(1)
			}
			ic := "chevron"
			if open {
				ic = "down"
			}
			icon(c, ic).Size(12, 12).TextColor(faint)
		}).OnClick(func() { v.list.HoldPlace(); v.open[key] = !open })
		if open {
			rail := edge
			if live {
				rail = accent.Alpha(.45)
			}
			ui.Column(c.Key("run-calls")).FillWidth().Padding(4, 0, 4, 14).BorderWidth(0, 0, 0, 1.5).BorderColor(rail).Margin(2, 0, 2, 14).Children(func() {
				for i, r := range refs {
					a.chatToolLine(c, v, r, live && i == len(refs)-1)
				}
			})
		}
	})
}

// chatToolLine is one call: what it did to what, opening into its input
// and its output.
func (a *App) chatToolLine(c *ui.Context, v *chatView, r agents.ChatRef, live bool) {
	result, hasResult := v.results[r.CallID]
	if r.Kind == "result" {
		result, hasResult = r, true
	}
	failed := hasResult && result.Error
	open := v.open[r.ID]
	file := toolFile(r)
	verb, shown := toolVerb(r), toolShown(r)
	ui.Column(c.Key("tool:" + r.ID)).FillWidth().Children(func() {
		line := ui.Row(c.Key("tool-line")).FillWidth().MinHeight(28).Radius(radiusControl)
		hot := line.Hovered()
		if hot {
			line.Background(fillHover)
		}
		line.Transition(fade).Children(func() {
			ui.ButtonBase(c.Key("tool-toggle")).Label(toolLabel(r)).Grow(1).MinWidth(0).MinHeight(28).Padding(4, 8).Gap(8).Children(func() {
				switch {
				case live && !hasResult:
					spinner(c, 13)
				case failed:
					icon(c, "alert").Size(14, 14).TextColor(red)
				default:
					icon(c, toolKindOf(r.Tool).icon()).Size(14, 14).TextColor(faint)
				}
				tone, targetTone := faint, muted
				if hot || open {
					tone, targetTone = muted, fg
				}
				ui.Text(c, verb).FontSize(textBody).TextColor(tone).SingleLine().Shrink(0)
				if shown != "" {
					t := ui.Text(c, shown).FontSize(textBody).TextColor(targetTone).SingleLine().MinWidth(0).Shrink(1)
					if toolKindOf(r.Tool) == kindCommand || toolKindOf(r.Tool) == kindSearch {
						t.Font(a.monoFont()).FontSize(textSmall)
					}
					if r.Target != shown {
						t.Tooltip(r.Target)
					}
				}
				ui.Box(c).Grow(1)
			}).OnClick(func() { v.list.HoldPlace(); v.open[r.ID] = !open })
			if file != "" && hot {
				iconButton(c, "open-file", "file", T("Open file")).Size(24, 24).Margin(0, 4, 0, 0).OnClick(func() { a.openChatFile(v, file) })
			}
		})
		a.nativeChatCards(c, v, r.CallID)
		// The detail grows open under the line; the output stays folded
		// under its own line, read only once opened.
		p := line.AnimateTo("open", openness(open), ui.Snappy)
		revealPanel(c, "tool-detail", p, func() {
			ui.Column(c.Key("tool-detail")).FillWidth().Padding(2, 8, 10, 30).Gap(6).Children(func() {
				if r.Kind == "result" {
					a.chatOutputBody(c, v, r)
					return
				}
				text, ready := v.body(r)
				switch j := v.bodies[r.ID].json; {
				case a.chatSearchText(c, v, r, text, ready):
				case ready && a.chatToolDiff(c, v, r.ID, text):
				case ready && j != nil:
					a.jsonView(c, v, r.ID, j, toolKindOf(r.Tool) == kindCommand)
				default:
					a.chatCode(c, v, text, ready)
				}
				if hasResult {
					a.chatToolOutput(c, v, r, result, failed)
				}
			})
		})
	})
}

// chatToolOutput is a call's output, folded under a line that says how it
// went and starts it.
func (a *App) chatToolOutput(c *ui.Context, v *chatView, call, result agents.ChatRef, failed bool) {
	key := "out:" + call.ID
	open := v.open[key]
	empty := strings.TrimSpace(result.Preview) == "" && !failed
	ui.Column(c.Key("output")).FillWidth().Children(func() {
		label := T("Output")
		if failed {
			label = T("Error")
		}
		head := ui.ButtonBase(c.Key("output-toggle")).Label(label).FillWidth().MinHeight(26).Padding(3, 6).Gap(6).Radius(radiusControl).Disabled(empty)
		if head.Hovered() && !empty {
			head.Background(fillHover)
		}
		p := head.AnimateTo("open", openness(open), ui.Snappy)
		head.Transition(fade).Children(func() {
			chev := icon(c, "chevron").Size(11, 11).TextColor(faint)
			chev.Rotate(90 * p)
			tone := muted
			if failed {
				tone = red
			}
			ui.Text(c, label).FontSize(textSmall).FontWeight(500).TextColor(tone).SingleLine().Shrink(0)
			preview := result.Preview
			if empty {
				preview = T("No output")
			}
			ui.Text(c, preview).FontSize(textSmall).TextColor(faint).SingleLine().Grow(1).MinWidth(0).Opacity(1 - p)
		}).OnClick(func() { v.list.HoldPlace(); v.open[key] = !open })
		revealPanel(c, "output-body", p, func() {
			ui.Column(c).FillWidth().Padding(4, 0, 0, 0).Children(func() { a.chatOutputBody(c, v, result) })
		})
	})
}

// chatOutputBody is an output: fields when it is JSON, text otherwise.
func (a *App) chatOutputBody(c *ui.Context, v *chatView, result agents.ChatRef) {
	text, ready := v.body(result)
	if a.chatSearchText(c, v, result, text, ready) {
		return
	}
	if j := v.bodies[result.ID].json; ready && j != nil {
		a.jsonView(c, v, result.ID, j, false)
		return
	}
	a.chatCode(c, v, text, ready, result)
}

// chatCode is a call's input or output: monospace on a block, its end
// behind Read full message when long.
func (a *App) chatCode(c *ui.Context, v *chatView, text string, ready bool, result ...agents.ChatRef) {
	if text == "" && !ready {
		ui.Text(c, T("Loading…")).FontSize(textBody).TextColor(faint)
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
	ui.Box(c.Key("code")).FillWidth().Padding(8, 10).Radius(radiusControl).Background(fg.Alpha(.035)).Border(1, edge).Children(func() {
		ui.Text(c.Key("text"), strings.TrimRight(shown, "\n")).Font(a.monoFont()).FontSize(textSmall).TextColor(fg).Selectable().FillWidth()
	})
	if long {
		button(c, "full-message", T("Read full message")).Height(heightSmall).FontSize(textSmall).OnClick(func() {
			if len(result) > 0 {
				a.openChatRefDetail(v, result[0], text)
			} else {
				a.openChatSource(v, text)
			}
		})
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
func (a *App) chatWorking(c *ui.Context, v *chatView) {
	ui.Row(c.Key("working")).FillWidth().Justify(ui.Center).Padding(2, 0, 12, 0).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(820).MinWidth(0).Height(24).Padding(0, 8).Gap(8).Children(func() {
			// A call at work turns already; then the line only counts.
			if last := v.rows[len(v.rows)-1]; chatCall(v.refs[last.last]) && !v.answered(v.refs[last.last]) {
				ui.Box(c).Size(13, 13)
			} else {
				spinner(c, 13)
			}
			label := T("Working")
			if !v.workingSince.IsZero() {
				d := c.Now().Sub(v.workingSince).Round(time.Second)
				label += " · " + shortDuration(d)
				c.After(time.Second)
			}
			ui.Text(c, label).FontSize(textBody).TextColor(muted).ContentTransition(ui.ContentTransition{Numeric: true})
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
