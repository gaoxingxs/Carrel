package desktop

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// A call's input, and an output that is JSON, read as what it says: each
// field by its name in words with its value, objects and lists folding
// under a line that previews them, or as the JSON itself, colored. Both are
// made off the window's thread when the body is read.

type jsonKind uint8

const (
	jsonObject jsonKind = iota
	jsonArray
	jsonString
	jsonNumber
	jsonBool
	jsonNull
)

// jsonNode is a JSON value, an object's keys in the order written.
type jsonNode struct {
	key  string
	kind jsonKind
	text string // a scalar: a string unquoted, the others as written
	kids []jsonNode
}

// chatJSON is a body that is JSON: its tree, and its text indented and cut
// into tokens to color.
type chatJSON struct {
	root   jsonNode
	pretty string
	toks   []jsonTok
	lines  int
	size   int
}

type jsonTok struct {
	text string
	kind editor.TokenKind
}

// jsonLimits keep a large body to its text: a file written whole is no
// tree to fold.
const jsonLimit, jsonNodeLimit = 256 << 10, 4000

// parseChatJSON reads text as a JSON object or array, or returns nil.
func parseChatJSON(text string) *chatJSON {
	s := strings.TrimSpace(text)
	if len(s) < 2 || len(s) > jsonLimit || s[0] != '{' && s[0] != '[' {
		return nil
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	n := 0
	root, ok := decodeJSON(d, &n)
	if !ok || d.More() || root.kind != jsonObject && root.kind != jsonArray {
		return nil
	}
	var out bytes.Buffer
	if json.Indent(&out, []byte(s), "", "  ") != nil {
		return nil
	}
	pretty := out.String()
	j := &chatJSON{root: root, pretty: pretty, toks: jsonTokens(pretty), lines: strings.Count(pretty, "\n") + 1}
	j.size = len(pretty)*2 + n*48
	return j
}

func decodeJSON(d *json.Decoder, n *int) (jsonNode, bool) {
	if *n++; *n > jsonNodeLimit {
		return jsonNode{}, false
	}
	t, err := d.Token()
	if err != nil {
		return jsonNode{}, false
	}
	switch v := t.(type) {
	case json.Delim:
		node := jsonNode{kind: jsonObject}
		if v == '[' {
			node.kind = jsonArray
		}
		for d.More() {
			key := ""
			if node.kind == jsonObject {
				k, err := d.Token()
				s, ok := k.(string)
				if err != nil || !ok {
					return jsonNode{}, false
				}
				key = s
			}
			kid, ok := decodeJSON(d, n)
			if !ok {
				return jsonNode{}, false
			}
			kid.key = key
			node.kids = append(node.kids, kid)
		}
		if _, err := d.Token(); err != nil {
			return jsonNode{}, false
		}
		return node, true
	case string:
		return jsonNode{kind: jsonString, text: v}, true
	case json.Number:
		return jsonNode{kind: jsonNumber, text: v.String()}, true
	case bool:
		return jsonNode{kind: jsonBool, text: strconv.FormatBool(v)}, true
	case nil:
		return jsonNode{kind: jsonNull, text: "null"}, true
	}
	return jsonNode{}, false
}

// jsonTokens cuts indented JSON into runs to color: keys, strings,
// numbers, the constants and the punctuation between them.
func jsonTokens(s string) []jsonTok {
	var toks []jsonTok
	add := func(text string, k editor.TokenKind) {
		if n := len(toks); n > 0 && toks[n-1].kind == k {
			toks[n-1].text += text
			return
		}
		toks = append(toks, jsonTok{text, k})
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"':
			j := i + 1
			for j < len(s) && s[j] != '"' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(s))
			k := editor.TokenString
			if rest := strings.TrimLeft(s[j:], " "); strings.HasPrefix(rest, ":") {
				k = editor.TokenProperty
			}
			add(s[i:j], k)
			i = j
		case c == '-' || c >= '0' && c <= '9':
			j := i + 1
			for j < len(s) && strings.IndexByte("0123456789.eE+-", s[j]) >= 0 {
				j++
			}
			add(s[i:j], editor.TokenNumber)
			i = j
		case c == 't' || c == 'f' || c == 'n':
			j := i
			for j < len(s) && s[j] >= 'a' && s[j] <= 'z' {
				j++
			}
			add(s[i:j], editor.TokenConstant)
			i = j
		case c == ' ' || c == '\n':
			j := i
			for j < len(s) && (s[j] == ' ' || s[j] == '\n') {
				j++
			}
			add(s[i:j], editor.TokenText)
			i = j
		default:
			add(s[i:i+1], editor.TokenPunctuation)
			i++
		}
	}
	return toks
}

// jsonKey is a field's name in words: file_path and filePath are "File
// path"; an acronym keeps its capitals.
func jsonKey(k string) string {
	var words []string
	word := []rune{}
	flush := func() {
		if len(word) > 0 {
			words = append(words, string(word))
			word = word[:0]
		}
	}
	var prev rune
	for _, r := range k {
		switch {
		case r == '_' || r == '-' || r == ' ' || r == '.':
			flush()
		case unicode.IsUpper(r) && (unicode.IsLower(prev) || unicode.IsDigit(prev)):
			flush()
			word = append(word, r)
		default:
			word = append(word, r)
		}
		prev = r
	}
	flush()
	for i, w := range words {
		if !(len(w) > 1 && strings.ToUpper(w) == w) {
			w = strings.ToLower(w)
		}
		if i == 0 {
			r, n := utf8.DecodeRuneInString(w)
			w = string(unicode.ToUpper(r)) + w[n:]
		}
		words[i] = w
	}
	return strings.Join(words, " ")
}

// preview is a folded object or list in a line: its first fields, or how
// many items it holds.
func (n *jsonNode) preview() string {
	if n.kind == jsonArray {
		return count(len(n.kids), T("1 item"), Tf("%d items", len(n.kids)))
	}
	if id := n.identity(); id != "" {
		return id
	}
	var b strings.Builder
	for i, k := range n.kids {
		if i == 2 {
			b.WriteString(", …")
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(k.key + ": ")
		switch k.kind {
		case jsonObject:
			b.WriteString("{…}")
		case jsonArray:
			b.WriteString("[…]")
		case jsonString:
			b.WriteString(strconv.Quote(cutRunes(firstLine(k.text), 40)))
		default:
			b.WriteString(k.text)
		}
	}
	return cutRunes(b.String(), 96)
}

// identity is what names an object: its title, name or content.
func (n *jsonNode) identity() string {
	for _, key := range []string{"title", "name", "content", "subject", "id"} {
		for _, k := range n.kids {
			if k.key == key && k.kind == jsonString && strings.TrimSpace(k.text) != "" {
				return cutRunes(firstLine(k.text), 96)
			}
		}
	}
	return ""
}

func (n *jsonNode) field(key string) *jsonNode {
	for i := range n.kids {
		if n.kids[i].key == key {
			return &n.kids[i]
		}
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i]) + " …"
	}
	return s
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// jsonView is a JSON body in the conversation: as fields, or with raw as
// its colored text. Folds are keyed under key in v.open.
func (a *App) jsonView(v *chatView, key string, j *chatJSON, command bool) {
	modelDynamic(func() bool { return v.open["raw:"+key] }, func(raw bool) {
		c := ui.Current()
		ui.Column().Key("json").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			box := ui.Column().Key("json-box").Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(2), style.Radius(radiusControl), themeStyle(func() style.Attr {
				return style.Background(fg.Alpha(.035))
			}), style.BorderWidth(1), themeStyle(func() style.Attr {
				return style.BorderColor(edge)
			}))
			box.Group()
			box.Children(func() {
				// Fields or JSON, and copy, over the box's top corner.
				tools := ui.Row().Key("json-tools").Style(style.Position(style.Absolute), style.ZIndex(1), style.Top(4), style.Right(4), style.Gap(2), style.Padding(2), style.Radius(radiusControl), themeStyle(func() style.Attr {
					return style.Background(bgCenter)
				}))
				tools.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.FocusWithin(style.Opacity(1)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Opacity: true})).Children(func() {
					for _, m := range [...]struct {
						icon, label string
						on          bool
					}{{"list", T("Show fields"), !raw}, {"braces", T("Show JSON"), raw}} {
						b := iconButton(m.icon, m.icon, m.label).Style(style.Width(22), style.Height(22), style.Radius(radiusSmall))
						if m.on {
							b.Style(themeStyle(func() style.Attr {
								return style.Background(fillSelected)
							})).Style(themeStyle(func() style.Attr {
								return style.TextColor(fg)
							}))
						}
						b.OnClick(modelAction(func() { v.list.HoldPlace(); v.open["raw:"+key] = m.icon == "braces" }))
					}
					iconButton("copy-json", "copy", T("Copy")).Style(style.Width(22), style.Height(22), style.Radius(radiusSmall)).OnClick(modelAction(func() { c.WriteClipboard(j.pretty) }))
				})
				if raw {
					a.jsonText(v, j)
					return
				}
				root := &j.root
				if command {
					if cmd := commandText(root); cmd != "" {
						a.jsonCommand(cmd)
						for i := range root.kids {
							if k := &root.kids[i]; k.key != "command" && k.key != "cmd" {
								a.jsonField(v, key+"/"+k.key, k, 0)
							}
						}
						return
					}
				}
				if root.kind == jsonArray || len(root.kids) == 0 {
					a.jsonField(v, key, root, 0)
					return
				}
				for i := range root.kids {
					a.jsonField(v, key+"/"+root.kids[i].key, &root.kids[i], 0)
				}
			})
		})
	})
}

// commandText is a shell call's command: a string, or an argv's script.
func commandText(n *jsonNode) string {
	for _, k := range []string{"command", "cmd"} {
		f := n.field(k)
		if f == nil {
			continue
		}
		switch f.kind {
		case jsonString:
			return f.text
		case jsonArray:
			parts := make([]string, 0, len(f.kids))
			for _, p := range f.kids {
				parts = append(parts, p.text)
			}
			// ["bash", "-lc", "go test ./..."] runs its last.
			if len(parts) >= 3 && strings.HasPrefix(parts[len(parts)-2], "-") {
				return parts[len(parts)-1]
			}
			return strings.Join(parts, " ")
		}
	}
	return ""
}

func (a *App) jsonCommand(cmd string) {
	shown, _ := foldText(cmd, 4000, 20)
	ui.RichText(func() {
		ui.Text("$ ").Style(themeStyle(func() style.Attr {
			return style.TextColor(faint)
		}))
		ui.Text(shown).Style(themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}))
	}).Key("command").
		Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.Width(style.Fill), style.Padding(2, 64, 6, 0)).Selectable()
}

// jsonField is one field: its name and its value on a line, a long text
// under its name, an object or list folding open under a line that
// previews it.
func (a *App) jsonField(v *chatView, path string, n *jsonNode, depth int) {
	name := jsonKey(n.key)
	if n.key == "" && depth > 0 {
		name = ""
	}
	if n.kind == jsonObject || n.kind == jsonArray {
		if len(n.kids) == 0 {
			a.jsonScalar(name, map[jsonKind]string{jsonObject: "{}", jsonArray: "[]"}[n.kind], jsonNull)
			return
		}
		if depth == 0 && n.key == "" {
			for i := range n.kids {
				a.jsonField(v, path+"/"+strconv.Itoa(i), &n.kids[i], depth+1)
			}
			return
		}
		// Open to the second level at first, as the reader starts there.
		fold := "jfold:" + path
		ui.Column().Key(path).Style(style.Width(style.Fill)).Children(func() {
			head := ui.ButtonBase().Key("fold").Label(strings.TrimSpace(name+" "+n.preview())).Style(style.Width(style.Fill), style.MinHeight(24), style.Padding(2, 4), style.Gap(6), style.Radius(radiusSmall))
			head.Style(themeStyle(func() style.
				Attr {
				return style.Hover(

					style.Background(fillHover))
			}))

			p := foldProgress(func() bool { return v.open[fold] != (depth < 2) })
			head.Style(fade).Children(func() {
				chev := icon("chevron").Style(style.Width(11), style.Height(11), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}))
				chev.Style(style.Rotate(func() float32 { return 90 * p.Get() }))
				if name != "" {
					ui.Text(name).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), style.FontWeight(500), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}), style.SingleLine(true), style.NoShrink(true))
				}
				label := modelValue(func() string {
					open := v.open[fold] != (depth < 2)
					label := n.preview()
					if open && n.kind == jsonObject {
						label = ""
					}
					if id := n.identity(); open && id != "" {
						label = id
					}
					return label
				})
				ui.Text(label).Style(themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			}).OnClick(modelAction(func() { v.list.HoldPlace(); v.open[fold] = !v.open[fold] }))
			revealPanel("kids", p, func() {
				ui.Column().Style(style.Width(style.Fill), style.Margin(0, 0, 0, 9), style.Padding(0, 0, 2, 10), themeStyle(func() style.Attr {
					return style.BorderColor(border)
				}), style.BorderWidth(0, 0, 0, 1)).Children(func() {
					for i := range n.kids {
						k := &n.kids[i]
						if n.kind == jsonArray {
							a.jsonItem(v, path+"/"+strconv.Itoa(i), i, k, depth+1)
							continue
						}
						a.jsonField(v, path+"/"+k.key, k, depth+1)
					}
				})
			})
		})
		return
	}
	a.jsonScalar(name, n.text, n.kind)
}

// jsonItem is an item of a list: a value by its number, an object by what
// names it.
func (a *App) jsonItem(v *chatView, path string, i int, n *jsonNode, depth int) {
	if n.kind == jsonObject || n.kind == jsonArray {
		item := *n
		item.key = strconv.Itoa(i + 1)
		a.jsonField(v, path, &item, depth)
		return
	}
	a.jsonScalar(strconv.Itoa(i+1), n.text, n.kind)
}

// jsonScalar is a name and its value: beside it on a line, or under it
// when it runs to several.
func (a *App) jsonScalar(name, text string, kind jsonKind) {
	color := themeStyle(func() style.Attr {
		color := fg
		switch kind {
		case jsonNumber:
			color = a.codeTheme().Tokens[editor.TokenNumber].Color
		case jsonBool, jsonNull:
			color = a.codeTheme().Tokens[editor.TokenConstant].Color
		}
		if kind == jsonString && text == "" {
			color = faint
		}
		return style.TextColor(color)
	})
	long := kind == jsonString && (strings.Contains(text, "\n") || utf8.RuneCountInString(text) > 160)
	ui.Row().Key(name).Style(style.Width(style.Fill), style.MinHeight(24), style.Gap(10), style.Padding(2, 4), style.Align(style.Start), style.Wrap(true)).Children(func() {
		if name != "" {
			ui.Text(name).Style(themeStyle(func() style.Attr {
				return style.FontSize(textSmall)
			}), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}), style.SingleLine(true), style.Width(112), style.NoShrink(true), style.Margin(1, 0, 0, 0)).Tooltip(name)
		}
		if long {
			shown, cut := foldText(text, 6000, 30)
			ui.Box().Key("long").Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(radiusSmall), themeStyle(func() style.Attr {
				return style.Background(fg.Alpha(.03))
			})).Children(func() {
				ui.Text(shown).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
					return style.FontSize(textSmall)
				}), themeStyle(func() style.Attr {
					return style.TextColor(fg)
				}), style.Width(style.Fill)).Selectable()
			})
			if cut {
				ui.Text(Tf("%d lines", strings.Count(text, "\n")+1)).Style(themeStyle(func() style.Attr {
					return style.FontSize(textMicro)
				}), themeStyle(func() style.Attr {
					return style.TextColor(faint)
				}))
			}
			return
		}
		value := text
		if kind == jsonString && value == "" {
			value = `""`
		}
		ui.Text(value).Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), color, style.Grow(1), style.Basis(0), style.MinWidth(120)).Selectable()
	})
}

// jsonText is the JSON itself, colored, its first lines while long.
func (a *App) jsonText(v *chatView, j *chatJSON) {
	const lines = 60
	m := currentModel()
	spans := func() []ui.Span {
		m.appearance.Get()
		theme := a.codeTheme()
		spans := make([]ui.Span, 0, len(j.toks))
		n := 0
		for _, t := range j.toks {
			text := t.text
			if k := strings.Count(text, "\n"); n+k >= lines {
				cut := 0
				for left := lines - n; left > 0; left-- {
					cut += strings.IndexByte(text[cut:], '\n') + 1
				}
				spans = append(spans, ui.Span{Text: strings.TrimRight(text[:cut], "\n"), Style: style.TextColor(jsonColor(theme, t.kind))})
				n = lines
				break
			} else {
				n += k
			}
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(jsonColor(theme, t.kind))})
		}
		return spans
	}
	ui.Spans(spans).Key("json-text").Style(style.Font(modelValue(a.monoFont)), themeStyle(func() style.Attr {
		return style.FontSize(textSmall)
	}), style.Width(style.Fill), style.Padding(0, 72, 0, 0)).Selectable()
	if j.lines > lines {
		button("full-json", T("Read full message")).Style(style.Height(heightSmall), themeStyle(func() style.Attr {
			return style.FontSize(textSmall)
		}), style.Margin(6, 0, 0, 0)).OnClick(modelAction(func() { a.openChatSource(v, j.pretty) }))
	}
}

func jsonColor(t *editor.Theme, k editor.TokenKind) style.Color {
	switch k {
	case editor.TokenPunctuation:
		return faint
	case editor.TokenText:
		return fg
	}
	if c := t.Tokens[k].Color; c.A > 0 {
		return c
	}
	return fg
}
