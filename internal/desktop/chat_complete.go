package desktop

import (
	"bufio"
	"context"

	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"carrel/internal/agentregistry"
	"carrel/internal/gitrepo"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The composer completes as the CLI's own input does: @ a file of the
// conversation's folder, / a command at the start of the message, and, in
// Codex, $ a skill. What is chosen is written into the message, which the
// CLI then reads as it would have read it typed.

// chatSuggestion is one completion: what it writes, and how it shows.
type chatSuggestion struct {
	insert, label, detail, icon string
}

// chatComplete is the completion of the word at the caret.
type chatComplete struct {
	sigil      rune
	start, end int // runes of the word, its sigil first
	query      string
	items      []chatSuggestion
	hi, top    int
	moved      bool
	// dismissed is the word Escape closed, by where it starts plus one,
	// until the caret leaves it; 0 is none.
	dismissed int
	// accept is set by Enter, Tab or a click, between frames, and applied
	// as the composer is built.
	accept bool
	submit bool // Enter executes a slash selection; Tab only completes it.
}

// chatIndex is what a sigil completes from, read off the window's thread
// and kept a little while.
type chatIndex struct {
	items   []chatSuggestion
	at      time.Time
	loading bool
}

const chatIndexFresh = 30 * time.Second

// chatCompletion finds the word at the caret of input and what completes
// it, and writes the one chosen.
func (a *App) chatCompletion(id string, v *chatView, input *ui.TextAreaElement) {
	cp := &v.complete
	start, end := input.TextSelection()
	if cp.accept {
		cp.accept = false
		if cp.hi >= 0 && cp.hi < len(cp.items) && cp.sigil != 0 {
			s := cp.items[cp.hi].insert
			submit := cp.submit && cp.sigil == '/'
			cp.submit = false
			if !strings.HasSuffix(s, "/") {
				s += " "
			}
			text := []rune(v.draft)
			v.draft = string(text[:cp.start]) + s + string(text[cp.end:])
			input.ReplaceText(cp.start, cp.end, s)
			input.Focus()
			cp.sigil, cp.items = 0, nil
			if submit {
				length := len([]rune(v.draft))
				if a.sendChat(id, v, v.draft) {
					input.ReplaceText(0, length, "")
					v.draft = ""
				}
			}
			return
		}
	}
	runes := []rune(v.draft)
	if start != end || end > len(runes) || !input.Focused() {
		cp.sigil, cp.items = 0, nil
		return
	}
	from := end
	for from > 0 && !unicode.IsSpace(runes[from-1]) {
		from--
	}
	if from == end {
		cp.sigil, cp.items, cp.dismissed = 0, nil, 0
		return
	}
	sigil, query := runes[from], string(runes[from+1:end])
	switch {
	case sigil == '/' && strings.TrimSpace(string(runes[:from])) == "" && !strings.Contains(query, "/"):
	case sigil == '@':
	case sigil == '$' && hasChatSkills(v.agent):
	default:
		cp.sigil, cp.items = 0, nil
		return
	}
	if cp.dismissed == from+1 {
		cp.sigil, cp.items = 0, nil
		return
	}
	cp.dismissed = 0
	if cp.sigil != sigil || cp.start != from || cp.query != query {
		cp.hi, cp.moved = 0, true
	}
	cp.sigil, cp.start, cp.end, cp.query = sigil, from, end, query
	cp.items = matchSuggestions(a.chatIndexFor(v, sigil), query, sigil == '@')
	if cp.hi >= len(cp.items) {
		cp.hi = max(0, len(cp.items)-1)
	}
}

// chatCompleteKey takes the keys a shown completion answers: Up and Down
// move in it, Enter and Tab choose, Escape closes it.
func (v *chatView) chatCompleteKey(k ui.TextKey) bool {
	cp := &v.complete
	if cp.sigil == 0 || len(cp.items) == 0 || k.Mods != 0 {
		return false
	}
	switch k.Key {
	case ui.KeyDown:
		cp.hi, cp.moved = (cp.hi+1)%len(cp.items), true
	case ui.KeyUp:
		cp.hi, cp.moved = (cp.hi-1+len(cp.items))%len(cp.items), true
	case ui.KeyEnter, ui.KeyTab:
		cp.accept = true
		cp.submit = k.Key == ui.KeyEnter
	case ui.KeyEscape:
		cp.dismissed, cp.sigil, cp.items = cp.start+1, 0, nil
	default:
		return false
	}
	return true
}

// chatSuggestions shows the completion above the composer's card.
func (a *App) chatSuggestions(v *chatView, card ui.Element) {
	cp := &v.complete
	if cp.sigil == 0 || len(cp.items) == 0 {
		return
	}
	// Eight rows show, the window of them following the highlight.
	const rows = 8
	if cp.hi < cp.top {
		cp.top = cp.hi
	} else if cp.hi >= cp.top+rows {
		cp.top = cp.hi - rows + 1
	}
	cp.top = max(0, min(cp.top, len(cp.items)-rows))
	shown := cp.items[cp.top:min(len(cp.items), cp.top+rows)]
	ui.AttachTo(card, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 6, MatchWidth: true}, func(panel ui.Element) {
		panel.Key("chat-complete").Style(style.Direction(style.Vertical), style.MinWidth(280))
		popoverLook(panel).Children(func() {
			for k, s := range shown {
				i := cp.top + k
				row := ui.ButtonBase().Key(s.insert).Label(s.label).Style(style.Width(style.Fill), style.Height(30), style.Padding(0, 8), style.Gap(8), style.Radius(radiusControl))
				if i == cp.hi {
					row.Style(themeStyle(func() style.Attr {
						return style.Background(fillHover)
					}))
				} else {
					row.Style(themeStyle(func() style.
						Attr {
						return style.Hover(

							style.Background(fillHover.Alpha(.5)))
					}))
				}

				row.Children(func() {
					icon(s.icon).Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
					a.matchText(s.label, cp.query).Style(style.NoShrink(true), style.MaxWidth(style.Percent(60)))
					ui.Text(s.detail).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(faint)
					}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				}).OnClick(modelAction(func() { cp.hi, cp.accept = i, true }))
			}
			if len(cp.items) > rows {
				ui.Textf("%d / %d", cp.hi+1, len(cp.items)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.Padding(2, 8))
			}
		})
	})
	cp.moved = false
}

// matchText is a suggestion's name, what was typed in it stressed.
func (a *App) matchText(label, query string) ui.Element {
	i := -1
	if lower := strings.ToLower(label); query != "" && len(lower) == len(label) {
		i = strings.Index(lower, strings.ToLower(query))
	}
	font := a.monoFont()
	if i < 0 {
		return ui.Text(label).Style(style.Font(font), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}), style.SingleLine(true))
	}
	j := i + len(query)
	return ui.RichText(func() {
		ui.Text(label[:i]).Style(themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
		ui.Text(label[i:j]).Style(themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}), style.FontWeight(600))
		ui.Text(label[j:]).Style(themeStyle(func() style.Attr {
			return style.TextColor(muted)
		}))
	}).
		Style(style.Font(font), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.SingleLine(true))
}

// matchSuggestions are those of items that query names, the closest first:
// a name that starts with it, then one with a word that does, then any
// that holds it. Files are matched by their name before their folder.
func matchSuggestions(items []chatSuggestion, query string, files bool) []chatSuggestion {
	const most = 60
	q := strings.ToLower(query)
	type scored struct {
		s     chatSuggestion
		score int
	}
	var found []scored
	for _, s := range items {
		name := strings.ToLower(s.label)
		base := name
		if files {
			base = strings.ToLower(filepath.Base(strings.TrimSuffix(s.label, "/")))
		}
		score := -1
		switch {
		case q == "":
			score = 3
		case strings.HasPrefix(base, q):
			score = 0
		case strings.HasPrefix(name, q):
			score = 1
		case strings.Contains(base, q):
			score = 2
		case strings.Contains(name, q):
			score = 3
		case !files && strings.Contains(strings.ToLower(s.detail), q):
			score = 4
		}
		if score >= 0 {
			found = append(found, scored{s, score})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score < found[j].score
		}
		return files && len(found[i].s.label) < len(found[j].s.label)
	})
	out := make([]chatSuggestion, 0, min(most, len(found)))
	for _, f := range found[:min(most, len(found))] {
		out = append(out, f.s)
	}
	return out
}

// chatIndexFor is what sigil completes from in v's folder, read again in
// the background once it is old.
func (a *App) chatIndexFor(v *chatView, sigil rune) []chatSuggestion {
	key := string(sigil) + "\x00" + v.agent + "\x00" + v.cwd
	if sigil == '@' {
		key = "@\x00" + v.cwd
	}
	if a.chatIndexes == nil {
		a.chatIndexes = map[string]*chatIndex{}
	}
	ix := a.chatIndexes[key]
	if ix == nil {
		ix = &chatIndex{}
		a.chatIndexes[key] = ix
	}
	if !ix.loading && time.Since(ix.at) > chatIndexFresh {
		ix.loading = true
		agent, cwd := v.agent, v.cwd
		go func() {
			var items []chatSuggestion
			switch sigil {
			case '@':
				items = chatFileSuggestions(a.ctx, cwd)
			case '/':
				items = chatCommandSuggestions(agent, cwd)
			case '$':
				items = chatSkillSuggestions(agent, cwd, "$")
			}
			a.post(func() { ix.items, ix.at, ix.loading = items, time.Now(), false })
		}()
	}
	return ix.items
}

// chatFileSuggestions are the files of dir that git does not ignore, or,
// outside a repository, those a short walk finds.
func chatFileSuggestions(ctx context.Context, dir string) []chatSuggestion {
	const most = 50000
	var paths []string
	if out, err := gitrepo.Run(ctx, dir, "ls-files", "-co", "--exclude-standard", "-z", "--", "."); err == nil {
		for _, p := range strings.Split(out, "\x00") {
			if p != "" {
				paths = append(paths, p)
			}
			if len(paths) == most {
				break
			}
		}
	} else {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || len(paths) >= 20000 {
				return filepath.SkipDir
			}
			name := d.Name()
			if d.IsDir() {
				if path != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "dist" || name == "target") {
					return filepath.SkipDir
				}
				return nil
			}
			if rel, err := filepath.Rel(dir, path); err == nil {
				paths = append(paths, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	// The folders the files are in, once each, complete too.
	seen := map[string]bool{}
	items := make([]chatSuggestion, 0, len(paths)+len(paths)/8)
	for _, p := range paths {
		for d := filepath.ToSlash(filepath.Dir(p)); d != "." && d != "/" && !seen[d]; d = filepath.ToSlash(filepath.Dir(d)) {
			seen[d] = true
			items = append(items, chatSuggestion{insert: "@" + d + "/", label: d + "/", icon: "folder"})
		}
		items = append(items, chatSuggestion{insert: "@" + p, label: p, icon: "file"})
	}
	return items
}

// chatBuiltins are the commands each CLI has of its own.
func chatBuiltins(agent string) [][2]string {
	var out [][2]string
	if a := agentregistry.Get(agent); a != nil && a.Commands != nil {
		for _, c := range a.Commands.Builtins {
			out = append(out, [2]string{c.Name, T(c.Description)})
		}
	}
	return out
}

// chatCommandSuggestions are an agent's commands: its own, then those of
// the person and the project, prompts and skills.
func chatCommandSuggestions(agent, cwd string) []chatSuggestion {
	var items []chatSuggestion
	for _, b := range chatBuiltins(agent) {
		items = append(items, chatSuggestion{insert: "/" + b[0], label: "/" + b[0], detail: b[1], icon: "terminal"})
	}
	home, _ := os.UserHomeDir()
	add := func(name, detail, icon string) {
		if name == "" || slices.ContainsFunc(items, func(s chatSuggestion) bool { return s.label == "/"+name }) {
			return
		}
		items = append(items, chatSuggestion{insert: "/" + name, label: "/" + name, detail: detail, icon: icon})
	}
	if a := agentregistry.Get(agent); a != nil && a.Commands != nil && a.Commands.Sources != nil {
		for _, src := range a.Commands.Sources(home, cwd) {
			if src.Skills {
				for _, s := range skillsIn(src.Path) {
					add(src.Prefix+s[0], s[1], "spark")
				}
			} else {
				for _, c := range markdownCommands(src.Path, src.Separator) {
					add(src.Prefix+c[0], c[1], "edit")
				}
			}
		}
	}
	return items
}

// chatSkillSuggestions are the skills Codex mentions with $.
func chatSkillSuggestions(agent, cwd, sigil string) []chatSuggestion {
	a := agentregistry.Get(agent)
	if a == nil || a.Commands == nil || a.Commands.SkillSources == nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	var items []chatSuggestion
	seen := map[string]bool{}
	for _, root := range a.Commands.SkillSources(home, cwd) {
		for _, s := range skillsIn(root) {
			if !seen[s[0]] {
				seen[s[0]] = true
				items = append(items, chatSuggestion{insert: sigil + s[0], label: sigil + s[0], detail: s[1], icon: "spark"})
			}
		}
	}
	return items
}

func codexHome(home string) string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	return filepath.Join(home, ".codex")
}

// markdownCommands are the commands of the Markdown files under dir, by
// name, those in folders joined by sep (none when sep is ""), each with
// its description.
func markdownCommands(dir, sep string) [][2]string {
	var out [][2]string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && sep == "" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".md") || len(out) > 400 {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		name := strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
		if sep != "" {
			name = strings.ReplaceAll(name, "/", sep)
		}
		_, desc := frontMatter(path)
		out = append(out, [2]string{name, desc})
		return nil
	})
	return out
}

// skillsIn are the skills of dir: each folder holding a SKILL.md, by its
// name, with its description.
func skillsIn(dir string) [][2]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out [][2]string
	for _, e := range entries {
		if !e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
			continue
		}
		file := filepath.Join(dir, e.Name(), "SKILL.md")
		if _, err := os.Stat(file); err != nil {
			continue
		}
		name, desc := frontMatter(file)
		if name == "" {
			name = e.Name()
		}
		out = append(out, [2]string{name, desc})
	}
	return out
}

// frontMatter is a Markdown file's name and description, from its front
// matter, or its first line of text for the description.
func frontMatter(path string) (name, desc string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 16<<10))
	sc.Buffer(make([]byte, 0, 4096), 16<<10)
	inFront, first := false, true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			first = false
			if line == "---" {
				inFront = true
				continue
			}
		}
		if inFront {
			if line == "---" {
				inFront = false
				if desc != "" {
					break
				}
				continue
			}
			if k, val, ok := strings.Cut(line, ":"); ok {
				val = strings.Trim(strings.TrimSpace(val), `"'`)
				switch strings.TrimSpace(k) {
				case "name":
					name = val
				case "description":
					desc = val
				}
			}
			continue
		}
		if line != "" && !strings.HasPrefix(line, "#") {
			desc = line
			break
		}
		if strings.HasPrefix(line, "#") && desc == "" {
			desc = strings.TrimSpace(strings.TrimLeft(line, "#"))
			break
		}
	}
	return name, cutRunes(desc, 120)
}

func hasChatSkills(agent string) bool {
	a := agentregistry.Get(agent)
	return a != nil && a.Commands != nil && a.Commands.SkillSources != nil
}
